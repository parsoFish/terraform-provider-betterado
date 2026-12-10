package notification

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	// notificationSubscriptionsIDPrefix prefixes the id of the data source, which is a hash of its inputs.
	notificationSubscriptionsIDPrefix = "notification-subscriptions-"

	// notificationSubscriptionsDefaultFilterType is the filter type sent with a condition that names an
	// event type and no filter type: the query endpoint refuses an event type without one
	// ("Unable to find FilterMatcher for matcher ...UnsupportedFilter").
	notificationSubscriptionsDefaultFilterType = "Expression"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                   = &notificationSubscriptionsDataSource{}
	_ datasource.DataSourceWithConfigure      = &notificationSubscriptionsDataSource{}
	_ datasource.DataSourceWithValidateConfig = &notificationSubscriptionsDataSource{}
)

// notificationSubscriptionsDataSource implements the betterado_notification_subscriptions data source.
type notificationSubscriptionsDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriptionsDataSource returns the framework data source for
// betterado_notification_subscriptions.
func NewNotificationSubscriptionsDataSource() datasource.DataSource {
	return &notificationSubscriptionsDataSource{}
}

// Metadata sets the data source type name.
func (d *notificationSubscriptionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscriptions"
}

// Schema defines the data source schema.
func (d *notificationSubscriptionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = notificationSubscriptionsSchema()
}

// Configure injects the provider client.
func (d *notificationSubscriptionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

// ValidateConfig rejects a `condition` block combined with `target_id` or `ids`: the service has two
// endpoints, the list (by subscriber and ids) and the query (by conditions), and a request uses one.
// It is checked here rather than by a conflict validator because an absent block is an empty list, not null.
func (d *notificationSubscriptionsDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var model notificationSubscriptionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() || len(model.Condition) == 0 {
		return
	}
	if !model.TargetID.IsNull() || !model.IDs.IsNull() {
		resp.Diagnostics.AddError(
			"Conflicting arguments",
			"`condition` cannot be combined with `target_id` or `ids`: put the subscriber in `condition.subscriber_id` and the subscription in `condition.subscription_id`.",
		)
	}
}

// Read lists the subscriptions: through the query endpoint when conditions are given, through the
// list endpoint otherwise. A failed read is always an error: a data source cannot be satisfied by an
// answer the service did not give.
func (d *notificationSubscriptionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is not configured")
		return
	}

	var model notificationSubscriptionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, err := d.fetch(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification subscriptions", err.Error())
		return
	}

	model.ID = types.StringValue(notificationSubscriptionsQueryID(model))
	model.Subscriptions = make([]notificationSubscriptionsItemModel, 0, len(found))
	for _, sub := range found {
		item, err := notificationSubscriptionsFlatten(sub)
		if err != nil {
			resp.Diagnostics.AddError("Error reading notification subscriptions", err.Error())
			return
		}
		model.Subscriptions = append(model.Subscriptions, item)
	}
	sort.SliceStable(model.Subscriptions, func(i, j int) bool {
		return model.Subscriptions[i].ID.ValueString() < model.Subscriptions[j].ID.ValueString()
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// fetch calls the endpoint that fits the inputs and returns the subscriptions it answered with.
func (d *notificationSubscriptionsDataSource) fetch(ctx context.Context, model notificationSubscriptionsModel) ([]notificationapi.NotificationSubscription, error) {
	var (
		found *[]notificationapi.NotificationSubscription
		err   error
	)
	if len(model.Condition) > 0 {
		query, buildErr := notificationSubscriptionsQuery(model)
		if buildErr != nil {
			return nil, buildErr
		}
		found, err = d.client.NotificationClient.QuerySubscriptions(ctx, notificationapi.QuerySubscriptionsArgs{SubscriptionQuery: query})
	} else {
		args, buildErr := notificationSubscriptionsListArgs(model)
		if buildErr != nil {
			return nil, buildErr
		}
		found, err = d.client.NotificationClient.ListSubscriptions(ctx, args)
	}
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, fmt.Errorf("the service returned no body")
	}
	return *found, nil
}

// notificationSubscriptionsFlagWords normalises a comma-separated flag string: words trimmed, rejoined with a comma.
func notificationSubscriptionsFlagWords(raw string) string {
	words := strings.Split(raw, ",")
	for i := range words {
		words[i] = strings.TrimSpace(words[i])
	}
	return strings.Join(words, ",")
}

func notificationSubscriptionsOptionalString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func notificationSubscriptionsOptionalUUID(v types.String, attribute string) (*uuid.UUID, error) {
	raw := notificationSubscriptionsOptionalString(v)
	if raw == nil {
		return nil, nil
	}
	parsed, err := uuid.Parse(*raw)
	if err != nil {
		return nil, fmt.Errorf("%s %q is not a UUID: %w", attribute, *raw, err)
	}
	return &parsed, nil
}

func notificationSubscriptionsQueryFlagsOf(v types.String) *notificationapi.SubscriptionQueryFlags {
	raw := notificationSubscriptionsOptionalString(v)
	if raw == nil {
		return nil
	}
	flags := notificationapi.SubscriptionQueryFlags(notificationSubscriptionsFlagWords(*raw))
	return &flags
}

// notificationSubscriptionsListArgs builds the arguments of the list endpoint.
func notificationSubscriptionsListArgs(model notificationSubscriptionsModel) (notificationapi.ListSubscriptionsArgs, error) {
	var args notificationapi.ListSubscriptionsArgs
	target, err := notificationSubscriptionsOptionalUUID(model.TargetID, "target_id")
	if err != nil {
		return args, err
	}
	args.TargetId = target
	if !model.IDs.IsNull() && !model.IDs.IsUnknown() {
		ids := make([]string, 0, len(model.IDs.Elements()))
		for _, element := range model.IDs.Elements() {
			s, ok := element.(types.String)
			if !ok {
				return args, fmt.Errorf("ids holds %T, expected strings", element)
			}
			ids = append(ids, s.ValueString())
		}
		sort.Strings(ids)
		args.Ids = &ids
	}
	args.QueryFlags = notificationSubscriptionsQueryFlagsOf(model.QueryFlags)
	return args, nil
}

// notificationSubscriptionsQuery builds the body of the query endpoint: one entry per condition block.
func notificationSubscriptionsQuery(model notificationSubscriptionsModel) (*notificationapi.SubscriptionQuery, error) {
	conditions := make([]notificationapi.SubscriptionQueryCondition, 0, len(model.Condition))
	for i, c := range model.Condition {
		var condition notificationapi.SubscriptionQueryCondition

		eventType := notificationSubscriptionsOptionalString(c.FilterEventType)
		filterType := notificationSubscriptionsOptionalString(c.FilterType)
		if eventType != nil && filterType == nil {
			defaultType := notificationSubscriptionsDefaultFilterType
			filterType = &defaultType
		}
		if eventType != nil || filterType != nil {
			condition.Filter = &notificationapi.ISubscriptionFilter{EventType: eventType, Type: filterType}
		}
		if raw := notificationSubscriptionsOptionalString(c.Flags); raw != nil {
			flags := notificationapi.SubscriptionFlags(notificationSubscriptionsFlagWords(*raw))
			condition.Flags = &flags
		}
		condition.Scope = notificationSubscriptionsOptionalString(c.Scope)
		subscriber, err := notificationSubscriptionsOptionalUUID(c.SubscriberID, fmt.Sprintf("condition[%d].subscriber_id", i))
		if err != nil {
			return nil, err
		}
		condition.SubscriberId = subscriber
		condition.SubscriptionId = notificationSubscriptionsOptionalString(c.SubscriptionID)
		conditions = append(conditions, condition)
	}
	return &notificationapi.SubscriptionQuery{
		Conditions: &conditions,
		QueryFlags: notificationSubscriptionsQueryFlagsOf(model.QueryFlags),
	}, nil
}

func notificationSubscriptionsOrEmpty(s *string) types.String {
	if s == nil {
		return types.StringValue("")
	}
	return types.StringValue(*s)
}

// notificationSubscriptionsFlatten maps one API subscription to its list entry. Every attribute is a
// known value (empty when the service sent none) so the data source never stores an unknown.
func notificationSubscriptionsFlatten(sub notificationapi.NotificationSubscription) (notificationSubscriptionsItemModel, error) {
	item := notificationSubscriptionsItemModel{
		ID:               notificationSubscriptionsOrEmpty(sub.Id),
		ProjectID:        types.StringValue(""),
		SubscriptionType: types.StringValue(""),
		SubscriberID:     types.StringValue(""),
		ChannelType:      types.StringValue(""),
		ChannelAddress:   types.StringValue(""),
		FilterType:       types.StringValue(""),
		FilterCriteria:   types.StringValue(""),
		Status:           types.StringValue(""),
		Description:      notificationSubscriptionsOrEmpty(sub.Description),
		StatusMessage:    notificationSubscriptionsOrEmpty(sub.StatusMessage),
	}
	if sub.Scope != nil && sub.Scope.Id != nil {
		item.ProjectID = types.StringValue(sub.Scope.Id.String())
	}
	if sub.Filter != nil {
		item.SubscriptionType = notificationSubscriptionsOrEmpty(sub.Filter.EventType)
		item.FilterType = notificationSubscriptionsOrEmpty(sub.Filter.Type)
		if sub.Filter.Criteria != nil {
			criteria, err := json.Marshal(sub.Filter.Criteria)
			if err != nil {
				return item, fmt.Errorf("encoding the filter criteria of subscription %q: %w", item.ID.ValueString(), err)
			}
			item.FilterCriteria = types.StringValue(string(criteria))
		}
	}
	if sub.Channel != nil {
		item.ChannelType = notificationSubscriptionsOrEmpty(sub.Channel.Type)
		item.ChannelAddress = notificationSubscriptionsOrEmpty(sub.Channel.Address)
	}
	item.SubscriberID = notificationSubscriptionsIdentityID(sub.Subscriber)
	if sub.Status != nil {
		item.Status = types.StringValue(string(*sub.Status))
	}
	return item, nil
}

func notificationSubscriptionsIdentityID(ref *webapi.IdentityRef) types.String {
	if ref == nil {
		return types.StringValue("")
	}
	return notificationSubscriptionsOrEmpty(ref.Id)
}

// notificationSubscriptionsQueryID derives the data source id from its inputs, so the same query
// always has the same id.
func notificationSubscriptionsQueryID(model notificationSubscriptionsModel) string {
	ids := []string{}
	for _, element := range model.IDs.Elements() {
		if s, ok := element.(types.String); ok {
			ids = append(ids, s.ValueString())
		}
	}
	sort.Strings(ids)

	parts := []string{
		"target=" + model.TargetID.ValueString(),
		"ids=" + strings.Join(ids, ","),
		"flags=" + model.QueryFlags.ValueString(),
	}
	for _, c := range model.Condition {
		parts = append(parts, "condition="+strings.Join([]string{
			c.FilterEventType.ValueString(), c.FilterType.ValueString(), c.Flags.ValueString(),
			c.Scope.ValueString(), c.SubscriberID.ValueString(), c.SubscriptionID.ValueString(),
		}, "|"))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return notificationSubscriptionsIDPrefix + hex.EncodeToString(sum[:8])
}
