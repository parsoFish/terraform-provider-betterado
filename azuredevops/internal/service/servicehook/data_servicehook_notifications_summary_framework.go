package servicehook

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookNotificationsSummaryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookNotificationsSummaryDataSource)(nil)
)

// NewServicehookNotificationsSummaryDataSource returns the framework data
// source for betterado_servicehook_notifications_summary.
func NewServicehookNotificationsSummaryDataSource() datasource.DataSource {
	return &servicehookNotificationsSummaryDataSource{}
}

// servicehookNotificationsSummaryDataSource runs the service's notifications
// query: the count of each result per subscription, and optionally the
// notifications behind it.
type servicehookNotificationsSummaryDataSource struct {
	client *client.AggregatedClient
}

type notificationResultCountModel struct {
	Result            types.String `tfsdk:"result"`
	NotificationCount types.Int64  `tfsdk:"notification_count"`
}

type notificationSubscriptionSummaryModel struct {
	SubscriptionID types.String                   `tfsdk:"subscription_id"`
	Results        []notificationResultCountModel `tfsdk:"results"`
}

// notificationsSummaryDataModel is the tfsdk model of
// betterado_servicehook_notifications_summary.
type notificationsSummaryDataModel struct {
	ID                        types.String                           `tfsdk:"id"`
	SubscriptionIDs           types.Set                              `tfsdk:"subscription_ids"`
	PublisherID               types.String                           `tfsdk:"publisher_id"`
	Status                    types.String                           `tfsdk:"status"`
	ResultType                types.String                           `tfsdk:"result_type"`
	MinCreatedDate            types.String                           `tfsdk:"min_created_date"`
	MaxCreatedDate            types.String                           `tfsdk:"max_created_date"`
	MaxResults                types.Int64                            `tfsdk:"max_results"`
	MaxResultsPerSubscription types.Int64                            `tfsdk:"max_results_per_subscription"`
	IncludeDetails            types.Bool                             `tfsdk:"include_details"`
	Summary                   []notificationSubscriptionSummaryModel `tfsdk:"summary"`
	Notifications             []notificationModel                    `tfsdk:"notifications"`
}

// rfc3339Validator rejects a string that is not an RFC 3339 timestamp.
type rfc3339Validator struct{}

func (rfc3339Validator) Description(context.Context) string { return "must be an RFC 3339 timestamp" }

func (v rfc3339Validator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (rfc3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp",
			fmt.Sprintf("%q must be an RFC 3339 timestamp such as 2026-01-02T15:04:05Z: %s", req.ConfigValue.ValueString(), err))
	}
}

func (d *servicehookNotificationsSummaryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_notifications_summary"
}

func (d *servicehookNotificationsSummaryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	atLeastOne := []validator.Int64{int64validator.AtLeast(1)}
	timestamp := []validator.String{rfc3339Validator{}}
	resp.Schema = schema.Schema{
		Description: "Queries the service hooks notifications of the organisation: the count of each result (succeeded, failed, ...) per subscription and the notifications behind them (without their details). Without `publisher_id` the organisation host and the release host are both asked and their answers combined.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A hash of the query."},
			"subscription_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Restrict the query to these subscriptions (UUIDs).",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(validate.UUIDStringCanonical()),
				},
			},
			"publisher_id": schema.StringAttribute{
				Optional:    true,
				Description: "Restrict the query to the subscriptions of this publisher, for example `tfs`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "Restrict the query to notifications with this status: " + notificationJoinQuoted(notificationStatuses) + ".",
				Validators:  []validator.String{stringvalidator.OneOf(notificationStatuses...)},
			},
			"result_type": schema.StringAttribute{
				Optional:    true,
				Description: "Restrict the query to notifications with this result: " + notificationJoinQuoted(notificationResults) + ".",
				Validators:  []validator.String{stringvalidator.OneOf(notificationResults...)},
			},
			"min_created_date": schema.StringAttribute{
				Optional:    true,
				Description: "Restrict the query to notifications created at or after this time (RFC 3339).",
				Validators:  timestamp,
			},
			"max_created_date": schema.StringAttribute{
				Optional:    true,
				Description: "Restrict the query to notifications created at or before this time (RFC 3339).",
				Validators:  timestamp,
			},
			"max_results": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of notifications to include overall.",
				Validators:  atLeastOne,
			},
			"max_results_per_subscription": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of notifications to include for each subscription. It takes effect only when `subscription_ids` is set.",
				Validators:  atLeastOne,
			},
			"include_details": schema.BoolAttribute{
				Optional:    true,
				Description: "Sent to the service as `includeDetails`. The service answers a query with the notifications it matched and their counts whether or not it is set, and does not put their `details` into the answer: read one notification with `betterado_servicehook_notification` for its request, response and error.",
			},
			"summary": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The count of each result, per subscription.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"subscription_id": notificationComputedString("The subscription ID."),
					"results": schema.ListNestedAttribute{
						Computed:    true,
						Description: "The notification count of each result.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"result":             notificationComputedString("The result of the notifications counted."),
							"notification_count": schema.Int64Attribute{Computed: true, Description: "The number of notifications with the result."},
						}},
					},
				}},
			},
			"notifications": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The notifications the query matched. The service leaves their `details` out of a query answer, so `details` is null.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: notificationAttributes(),
				},
			},
		},
	}
}

func (d *servicehookNotificationsSummaryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *servicehookNotificationsSummaryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_notifications_summary data source: provider client not configured")
		return
	}
	var model notificationsSummaryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	query, diags := expandNotificationsQuery(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	summary, results, err := queryNotifications(ctx, d.client, query, model.PublisherID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	model.ID = types.StringValue(notificationsQueryID(query))
	model.Summary = flattenNotificationSummaries(summary)
	model.Notifications, diags = flattenNotifications(ctx, results)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// expandNotificationsQuery builds the request body from the configuration.
// Filters left unset are omitted.
func expandNotificationsQuery(ctx context.Context, model notificationsSummaryDataModel) (servicehooks.NotificationsQuery, diag.Diagnostics) {
	var diags diag.Diagnostics
	var query servicehooks.NotificationsQuery

	if !model.SubscriptionIDs.IsNull() && !model.SubscriptionIDs.IsUnknown() {
		var raw []string
		diags.Append(model.SubscriptionIDs.ElementsAs(ctx, &raw, false)...)
		sort.Strings(raw)
		ids := make([]uuid.UUID, 0, len(raw))
		for _, s := range raw {
			id, err := uuid.Parse(s)
			if err != nil {
				diags.AddError("Invalid subscription id", fmt.Sprintf("parsing %q: %s", s, err))
				continue
			}
			ids = append(ids, id)
		}
		query.SubscriptionIds = &ids
	}
	if known(model.PublisherID) {
		query.PublisherId = converter.String(model.PublisherID.ValueString())
	}
	if known(model.Status) {
		status := servicehooks.NotificationStatus(model.Status.ValueString())
		query.Status = &status
	}
	if known(model.ResultType) {
		result := servicehooks.NotificationResult(model.ResultType.ValueString())
		query.ResultType = &result
	}
	for _, c := range []struct {
		value types.String
		set   func(*azuredevops.Time)
	}{
		{model.MinCreatedDate, func(t *azuredevops.Time) { query.MinCreatedDate = t }},
		{model.MaxCreatedDate, func(t *azuredevops.Time) { query.MaxCreatedDate = t }},
	} {
		if !known(c.value) {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, c.value.ValueString())
		if err != nil {
			diags.AddError("Invalid timestamp", fmt.Sprintf("parsing %q: %s", c.value.ValueString(), err))
			continue
		}
		c.set(&azuredevops.Time{Time: parsed.UTC()})
	}
	if !model.MaxResults.IsNull() && !model.MaxResults.IsUnknown() {
		n := int(model.MaxResults.ValueInt64())
		query.MaxResults = &n
	}
	if !model.MaxResultsPerSubscription.IsNull() && !model.MaxResultsPerSubscription.IsUnknown() {
		n := int(model.MaxResultsPerSubscription.ValueInt64())
		query.MaxResultsPerSubscription = &n
	}
	if !model.IncludeDetails.IsNull() && !model.IncludeDetails.IsUnknown() {
		include := model.IncludeDetails.ValueBool()
		query.IncludeDetails = &include
	}
	return query, diags
}

// queryNotifications runs the query on the host that serves the publisher, or
// on both hosts when no publisher is named, and combines the answers without repeating a subscription or a notification.
func queryNotifications(ctx context.Context, c *client.AggregatedClient, query servicehooks.NotificationsQuery, publisherID string) ([]servicehooks.NotificationSummary, []servicehooks.Notification, error) {
	if c.ServiceHooksClient == nil {
		return nil, nil, fmt.Errorf("provider has no service hooks client")
	}
	type host struct {
		name   string
		client servicehooks.Client
	}
	var hosts []host
	switch {
	case publisherID != "" && usesReleaseHost(publisherID):
		if c.ServiceHooksReleaseClient == nil {
			return nil, nil, fmt.Errorf("publisher %q is served by the release host but the provider has no service hooks client for it", publisherID)
		}
		hosts = []host{{"release", c.ServiceHooksReleaseClient}}
	case publisherID != "":
		hosts = []host{{"organisation", c.ServiceHooksClient}}
	default:
		hosts = []host{{"organisation", c.ServiceHooksClient}}
		if c.ServiceHooksReleaseClient != nil {
			hosts = append(hosts, host{"release", c.ServiceHooksReleaseClient})
		}
	}

	var summary []servicehooks.NotificationSummary
	var results []servicehooks.Notification
	for _, h := range hosts {
		request := query // each host gets its own copy of the request
		answer, err := h.client.QueryNotifications(ctx, servicehooks.QueryNotificationsArgs{Query: &request})
		if err != nil {
			return nil, nil, fmt.Errorf("querying the notifications of the %s host: %w", h.name, err)
		}
		if answer == nil {
			continue
		}
		if answer.Summary != nil {
			summary = mergeNotificationSummaries(summary, *answer.Summary)
		}
		if answer.Results != nil {
			results = mergeNotifications(results, *answer.Results)
		}
	}
	return summary, results, nil
}

// mergeNotificationSummaries adds the summaries of another host. Both hosts
// answer for the whole organisation, so a subscription can come back from each:
// it is kept once, with the answer that counts more notifications.
func mergeNotificationSummaries(have, more []servicehooks.NotificationSummary) []servicehooks.NotificationSummary {
	at := map[string]int{}
	for i, s := range have {
		at[notificationSummaryKey(s)] = i
	}
	for _, s := range more {
		i, seen := at[notificationSummaryKey(s)]
		switch {
		case !seen:
			at[notificationSummaryKey(s)] = len(have)
			have = append(have, s)
		case notificationSummaryTotal(s) > notificationSummaryTotal(have[i]):
			have[i] = s
		}
	}
	return have
}

func notificationSummaryKey(s servicehooks.NotificationSummary) string {
	if s.SubscriptionId == nil {
		return ""
	}
	return s.SubscriptionId.String()
}

func notificationSummaryTotal(s servicehooks.NotificationSummary) int {
	total := 0
	if s.Results != nil {
		for _, r := range *s.Results {
			if r.NotificationCount != nil {
				total += *r.NotificationCount
			}
		}
	}
	return total
}

// mergeNotifications adds the notifications of another host, keeping each
// (subscription, notification id) pair once.
func mergeNotifications(have, more []servicehooks.Notification) []servicehooks.Notification {
	type key struct {
		subscription string
		id           int
	}
	keyOf := func(n servicehooks.Notification) key {
		k := key{}
		if n.SubscriptionId != nil {
			k.subscription = n.SubscriptionId.String()
		}
		if n.Id != nil {
			k.id = *n.Id
		}
		return k
	}
	seen := map[key]struct{}{}
	for _, n := range have {
		seen[keyOf(n)] = struct{}{}
	}
	for _, n := range more {
		if _, dup := seen[keyOf(n)]; dup {
			continue
		}
		seen[keyOf(n)] = struct{}{}
		have = append(have, n)
	}
	return have
}

// notificationsQueryID is a stable id for a query: the same filters give the same id.
func notificationsQueryID(q servicehooks.NotificationsQuery) string {
	h := sha256.New()
	if q.SubscriptionIds != nil {
		ids := make([]string, 0, len(*q.SubscriptionIds))
		for _, id := range *q.SubscriptionIds {
			ids = append(ids, id.String())
		}
		sort.Strings(ids)
		fmt.Fprintf(h, "ids=%q", ids)
	}
	fmt.Fprintf(h, ";publisher=%q", consumerActionDeref(q.PublisherId))
	if q.Status != nil {
		fmt.Fprintf(h, ";status=%q", string(*q.Status))
	}
	if q.ResultType != nil {
		fmt.Fprintf(h, ";result=%q", string(*q.ResultType))
	}
	if q.MinCreatedDate != nil {
		fmt.Fprintf(h, ";min=%s", q.MinCreatedDate.Time.UTC().Format(time.RFC3339Nano))
	}
	if q.MaxCreatedDate != nil {
		fmt.Fprintf(h, ";max=%s", q.MaxCreatedDate.Time.UTC().Format(time.RFC3339Nano))
	}
	if q.MaxResults != nil {
		fmt.Fprintf(h, ";maxResults=%d", *q.MaxResults)
	}
	if q.MaxResultsPerSubscription != nil {
		fmt.Fprintf(h, ";perSubscription=%d", *q.MaxResultsPerSubscription)
	}
	if q.IncludeDetails != nil {
		fmt.Fprintf(h, ";details=%t", *q.IncludeDetails)
	}
	return fmt.Sprintf("servicehook-notifications-summary-%x", h.Sum(nil)[:10])
}

// flattenNotificationSummaries converts the per-subscription summaries. The
// result is never nil, so an empty answer is an empty list, not null.
func flattenNotificationSummaries(in []servicehooks.NotificationSummary) []notificationSubscriptionSummaryModel {
	out := make([]notificationSubscriptionSummaryModel, 0, len(in))
	for _, s := range in {
		counts := []notificationResultCountModel{}
		if s.Results != nil {
			for _, r := range *s.Results {
				count := notificationResultCountModel{Result: types.StringNull(), NotificationCount: types.Int64Null()}
				if r.Result != nil {
					count.Result = types.StringValue(string(*r.Result))
				}
				if r.NotificationCount != nil {
					count.NotificationCount = types.Int64Value(int64(*r.NotificationCount))
				}
				counts = append(counts, count)
			}
		}
		out = append(out, notificationSubscriptionSummaryModel{SubscriptionID: notificationUUID(s.SubscriptionId), Results: counts})
	}
	return out
}
