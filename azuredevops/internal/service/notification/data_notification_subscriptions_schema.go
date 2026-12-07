package notification

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

// notificationSubscriptionsUUIDPattern matches the canonical text form of a UUID.
var notificationSubscriptionsUUIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// notificationSubscriptionsQueryFlagValues are the values the service accepts in a query's flags.
var notificationSubscriptionsQueryFlagValues = []string{
	string(notificationapi.SubscriptionQueryFlagsValues.None),
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeInvalidSubscriptions),
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeDeletedSubscriptions),
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeFilterDetails),
	string(notificationapi.SubscriptionQueryFlagsValues.AlwaysReturnBasicInformation),
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeSystemSubscriptions),
}

// notificationSubscriptionsFlagValues are the values the service accepts in a subscription's flags.
var notificationSubscriptionsFlagValues = []string{
	string(notificationapi.SubscriptionFlagsValues.None),
	string(notificationapi.SubscriptionFlagsValues.GroupSubscription),
	string(notificationapi.SubscriptionFlagsValues.ContributedSubscription),
	string(notificationapi.SubscriptionFlagsValues.CanOptOut),
	string(notificationapi.SubscriptionFlagsValues.TeamSubscription),
	string(notificationapi.SubscriptionFlagsValues.OneActorMatches),
}

// notificationSubscriptionsModel is the Terraform model of the betterado_notification_subscriptions data source.
type notificationSubscriptionsModel struct {
	ID            types.String                              `tfsdk:"id"`
	TargetID      types.String                              `tfsdk:"target_id"`
	IDs           types.Set                                 `tfsdk:"ids"`
	QueryFlags    types.String                              `tfsdk:"query_flags"`
	Condition     []notificationSubscriptionsConditionModel `tfsdk:"condition"`
	Subscriptions []notificationSubscriptionsItemModel      `tfsdk:"subscriptions"`
}

// notificationSubscriptionsConditionModel is one `condition` block: a filter a subscription must match.
type notificationSubscriptionsConditionModel struct {
	FilterEventType types.String `tfsdk:"filter_event_type"`
	FilterType      types.String `tfsdk:"filter_type"`
	Flags           types.String `tfsdk:"flags"`
	Scope           types.String `tfsdk:"scope"`
	SubscriberID    types.String `tfsdk:"subscriber_id"`
	SubscriptionID  types.String `tfsdk:"subscription_id"`
}

// notificationSubscriptionsItemModel is one entry of `subscriptions`: every attribute of the
// singular betterado_notification_subscription data source, plus the description and status message.
type notificationSubscriptionsItemModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	SubscriptionType types.String `tfsdk:"subscription_type"`
	SubscriberID     types.String `tfsdk:"subscriber_id"`
	ChannelType      types.String `tfsdk:"channel_type"`
	ChannelAddress   types.String `tfsdk:"channel_address"`
	FilterType       types.String `tfsdk:"filter_type"`
	FilterCriteria   types.String `tfsdk:"filter_criteria"`
	Status           types.String `tfsdk:"status"`
	Description      types.String `tfsdk:"description"`
	StatusMessage    types.String `tfsdk:"status_message"`
}

func notificationSubscriptionsUUIDValidator() validator.String {
	return stringvalidator.RegexMatches(notificationSubscriptionsUUIDPattern, "value must be a UUID (xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx)")
}

func notificationSubscriptionsSchema() schema.Schema {
	return schema.Schema{
		Description: "Use this data source to list notification subscriptions, either by id and subscriber (`target_id`, `ids`) or by one or more `condition` blocks that select by event type, filter type, scope, subscriber or flags. " +
			"A subscription is returned when it matches any `condition`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A hash of the query that produced the list.",
			},
			"target_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of a user or group: list the subscriptions of that subscriber. Cannot be combined with `condition`.",
				Validators:  []validator.String{notificationSubscriptionsUUIDValidator()},
			},
			"ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Subscription IDs to list. Cannot be combined with `condition`.",
			},
			"query_flags": schema.StringAttribute{
				Optional: true,
				Description: "Comma-separated flags that refine which subscriptions are returned. One or more of: " +
					strings.Join(notificationSubscriptionsQueryFlagValues, ", ") + ".",
				Validators: []validator.String{notificationSubscriptionsQueryFlagsValidator()},
			},
			"subscriptions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The matching subscriptions, ordered by id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                schema.StringAttribute{Computed: true, Description: "The subscription ID."},
						"project_id":        schema.StringAttribute{Computed: true, Description: "The ID of the project that scopes the subscription."},
						"subscription_type": schema.StringAttribute{Computed: true, Description: "The event type ID (for example `ms.vss-work.workitem-changed-event`)."},
						"subscriber_id":     schema.StringAttribute{Computed: true, Description: "The ID of the user or group that receives the notifications."},
						"channel_type":      schema.StringAttribute{Computed: true, Description: "The delivery channel type (for example `EmailHtml`)."},
						"channel_address":   schema.StringAttribute{Computed: true, Description: "The delivery address of the channel, when it has one."},
						"filter_type":       schema.StringAttribute{Computed: true, Description: "The filter type (for example `Expression`)."},
						"filter_criteria":   schema.StringAttribute{Computed: true, Description: "The expression criteria of the filter as a JSON string, empty when the service returned none. Set `query_flags` to `includeFilterDetails` to have the service return them."},
						"status":            schema.StringAttribute{Computed: true, Description: "The subscription status the service reports."},
						"description":       schema.StringAttribute{Computed: true, Description: "The subscription description."},
						"status_message":    schema.StringAttribute{Computed: true, Description: "A message with more detail about the status."},
					},
				},
			},
		},
		Blocks: map[string]schema.Block{
			"condition": schema.ListNestedBlock{
				Description: "A condition a subscription must match to be returned; a subscription matching any condition is returned. Cannot be combined with `target_id` or `ids`.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"filter_event_type": schema.StringAttribute{Optional: true, Description: "Match subscriptions for this event type ID (for example `ms.vss-work.workitem-changed-event`)."},
						"filter_type":       schema.StringAttribute{Optional: true, Description: "Match subscriptions whose filter has this type. Defaults to `Expression` when `filter_event_type` is set, because the service refuses an event type without a filter type."},
						"flags": schema.StringAttribute{
							Optional: true,
							Description: "Comma-separated subscription flags to match. One or more of: " +
								strings.Join(notificationSubscriptionsFlagValues, ", ") + ".",
							Validators: []validator.String{notificationSubscriptionsFlagsValidator()},
						},
						"scope": schema.StringAttribute{Optional: true, Description: "Match subscriptions scoped to this container, typically a project ID."},
						"subscriber_id": schema.StringAttribute{
							Optional:    true,
							Description: "Match subscriptions whose subscriber is this user or group ID.",
							Validators:  []validator.String{notificationSubscriptionsUUIDValidator()},
						},
						"subscription_id": schema.StringAttribute{Optional: true, Description: "Match the subscription with this ID."},
					},
				},
			},
		},
	}
}

// notificationSubscriptionsFlagListValidator accepts a comma-separated list of the allowed words.
type notificationSubscriptionsFlagListValidator struct {
	attribute string
	allowed   []string
}

func (v notificationSubscriptionsFlagListValidator) Description(_ context.Context) string {
	return fmt.Sprintf("%s must be a comma-separated list of: %s", v.attribute, strings.Join(v.allowed, ", "))
}

func (v notificationSubscriptionsFlagListValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v notificationSubscriptionsFlagListValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, word := range strings.Split(req.ConfigValue.ValueString(), ",") {
		word = strings.TrimSpace(word)
		if !notificationSubscriptionsContains(v.allowed, word) {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid "+v.attribute,
				fmt.Sprintf("%q is not a valid value; use a comma-separated list of: %s", word, strings.Join(v.allowed, ", ")))
			return
		}
	}
}

func notificationSubscriptionsContains(list []string, word string) bool {
	for _, item := range list {
		if item == word {
			return true
		}
	}
	return false
}

func notificationSubscriptionsQueryFlagsValidator() validator.String {
	return notificationSubscriptionsFlagListValidator{attribute: "query_flags", allowed: notificationSubscriptionsQueryFlagValues}
}

func notificationSubscriptionsFlagsValidator() validator.String {
	return notificationSubscriptionsFlagListValidator{attribute: "flags", allowed: notificationSubscriptionsFlagValues}
}
