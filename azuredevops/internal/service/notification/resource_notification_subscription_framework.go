package notification

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// ── Plan modifier helpers ─────────────────────────────────────────────────────

type notifRequiresReplaceModifier struct{}

func notifRequiresReplace() planmodifier.String { return notifRequiresReplaceModifier{} }

func (m notifRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m notifRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m notifRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type notifUseStateForUnknownModifier struct{}

func notifUseStateForUnknown() planmodifier.String { return notifUseStateForUnknownModifier{} }

func (m notifUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m notifUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m notifUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── Compile-time interface checks ─────────────────────────────────────────────

var (
	_ resource.Resource              = &notificationSubscriptionResource{}
	_ resource.ResourceWithConfigure = &notificationSubscriptionResource{}

	_ resource.ResourceWithModifyPlan     = &notificationSubscriptionResource{}
	_ resource.ResourceWithValidateConfig = &notificationSubscriptionResource{}
)

// notifSubUUIDPattern matches the canonical textual form of a UUID.
var notifSubUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// notificationSubscriptionResource is the terraform-plugin-framework implementation of
// betterado_notification_subscription.
type notificationSubscriptionResource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriptionResource returns a new framework resource for betterado_notification_subscription.
func NewNotificationSubscriptionResource() resource.Resource {
	return &notificationSubscriptionResource{}
}

// ── State model ───────────────────────────────────────────────────────────────

// notificationSubscriptionModel is the Terraform state model.
type notificationSubscriptionModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	SubscriptionType types.String `tfsdk:"subscription_type"`
	SubscriberID     types.String `tfsdk:"subscriber_id"`
	ChannelType      types.String `tfsdk:"channel_type"`
	ChannelAddress   types.String `tfsdk:"channel_address"`
	FilterType       types.String `tfsdk:"filter_type"`
	FilterCriteria   types.String `tfsdk:"filter_criteria"`
	Status           types.String `tfsdk:"status"`

	FilterClause        types.List   `tfsdk:"filter_clause"`
	FilterGroup         types.List   `tfsdk:"filter_group"`
	FilterMaxGroupLevel types.Int64  `tfsdk:"filter_max_group_level"`
	FilterInclusions    types.Set    `tfsdk:"filter_inclusions"`
	FilterExclusions    types.Set    `tfsdk:"filter_exclusions"`
	FilterArtifactID    types.String `tfsdk:"filter_artifact_id"`
	FilterArtifactType  types.String `tfsdk:"filter_artifact_type"`
	FilterArtifactURI   types.String `tfsdk:"filter_artifact_uri"`

	Description             types.String `tfsdk:"description"`
	ChannelUseCustomAddress types.Bool   `tfsdk:"channel_use_custom_address"`
	AdminSettings           types.Object `tfsdk:"admin_settings"`
	Diagnostics             types.Object `tfsdk:"diagnostics"`

	StatusMessage                   types.String `tfsdk:"status_message"`
	Flags                           types.String `tfsdk:"flags"`
	Permissions                     types.String `tfsdk:"permissions"`
	ModifiedDate                    types.String `tfsdk:"modified_date"`
	ScopeName                       types.String `tfsdk:"scope_name"`
	ExtendedProperties              types.Map    `tfsdk:"extended_properties"`
	SubscriberDescriptor            types.String `tfsdk:"subscriber_descriptor"`
	SubscriberDisplayName           types.String `tfsdk:"subscriber_display_name"`
	LastModifiedByID                types.String `tfsdk:"last_modified_by_id"`
	LastModifiedByDisplayName       types.String `tfsdk:"last_modified_by_display_name"`
	LastModifiedByDescriptor        types.String `tfsdk:"last_modified_by_descriptor"`
	LastModifiedByIsDeletedInOrigin types.Bool   `tfsdk:"last_modified_by_is_deleted_in_origin"`
	SubscriberIsDeletedInOrigin     types.Bool   `tfsdk:"subscriber_is_deleted_in_origin"`
	UserSettings                    types.Object `tfsdk:"user_settings"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *notificationSubscriptionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscription"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *notificationSubscriptionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps notification subscription.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the notification subscription.",
				PlanModifiers: []planmodifier.String{
					notifUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Optional: true,
				Description: "The ID (UUID) of the Azure DevOps project that scopes this subscription. Omit it for a " +
					"subscription scoped to the whole organization. Changing it forces a new subscription.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(notifSubUUIDPattern, "must be a valid UUID"),
				},
				PlanModifiers: []planmodifier.String{
					notifSubScopeRequiresReplace(),
				},
			},
			"subscription_type": schema.StringAttribute{
				Required: true,
				Description: "The event type ID (e.g. `ms.vss-work.workitem-changed-event`); an empty string for a subscription of " +
					"`filter_type` `Artifact`, which follows an artifact and has no event type. Changing it forces a new subscription.",
				PlanModifiers: []planmodifier.String{
					notifRequiresReplace(),
				},
			},
			"subscriber_id": schema.StringAttribute{
				Required: true,
				Description: "The identity ID (UUID, not the descriptor) of the user, group or team that receives the notifications. " +
					"The service cannot change the subscriber of a subscription, so changing it forces a new subscription.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(notifSubUUIDPattern, "must be a valid UUID"),
				},
				PlanModifiers: []planmodifier.String{
					notifRequiresReplace(),
				},
			},
			"channel_type": schema.StringAttribute{
				Required: true,
				Description: "Delivery channel type. One of `EmailHtml`, `EmailPlaintext`, `User` or `Group`; " +
					"the service rejects every other channel type on a user-created subscription " +
					"(`Block`, `MessageQueue`, `ServiceBus`, `ServiceHooks`, `Unsupported`, `UserSystem`).",
				Validators: []validator.String{
					stringvalidator.OneOf(notifSubCreatableChannelTypes...),
				},
			},
			"channel_address": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Custom delivery address of the channel. It must be the e-mail address of a member of " +
					"the organization. Setting it turns `channel_use_custom_address` on; the service ignores an address " +
					"while that is off.",
			},
			"channel_use_custom_address": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether `channel_address` overrides the subscriber's default address. Defaults to true " +
					"when `channel_address` is set and to false otherwise.",
			},
			"description": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Description of the subscription. The service cannot clear a description once set: " +
					"removing it from the configuration keeps the current value.",
				PlanModifiers: []planmodifier.String{
					notifUseStateForUnknown(),
				},
			},
			"admin_settings": notifSubAdminSettingsSchema(),
			"diagnostics":    notifSubDiagnosticsSchema(),
			"filter_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Filter type: `Expression` (the default; conditions in `filter_criteria` or `filter_clause`), " +
					"`Actor` (roles in `filter_inclusions` and `filter_exclusions`) or `Artifact` (follow the artifact in " +
					"`filter_artifact_id` and `filter_artifact_type`, or `filter_artifact_uri`). The service rejects every " +
					"other filter type. Changing to or from `Artifact` forces a new subscription.",
				Validators: []validator.String{notifSubFilterTypeValidator()},
				PlanModifiers: []planmodifier.String{
					notifUseStateForUnknown(),
					notifSubFilterTypeRequiresReplace(),
				},
			},
			"filter_criteria": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Expression filter criteria as a JSON object with `clauses`, `groups` and `maxGroupLevel`. " +
					"Key order, whitespace and the service's defaulted fields (clause `index`, an empty " +
					"`logicalOperator`, operator `=`) do not matter. When unset, the service's default is read back.",
				Validators: []validator.String{notifSubCriteriaValidator()},
				PlanModifiers: []planmodifier.String{
					notifUseStateForUnknown(),
				},
			},
			"status": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Subscription status: `enabled` or `disabled`. The service can also report a status of its own " +
					"(for example `disabledByAdmin` or `jailedByNotificationsVolume`), which is read back as is.",
				Validators: []validator.String{stringvalidator.OneOf(notifSubSettableStatuses...)},
				PlanModifiers: []planmodifier.String{
					notifUseStateForUnknown(),
				},
			},
			"status_message": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Message that explains the status. Removing it from the configuration keeps the current value; " +
					"set it to an empty string to clear it.",
				PlanModifiers: []planmodifier.String{
					notifUseStateForUnknown(),
				},
			},
		},
	}
	for name, attribute := range notifSubReadOnlySchemaAttributes() {
		resp.Schema.Attributes[name] = attribute
	}
	for name, attribute := range notifSubFilterSchemaAttributes() {
		resp.Schema.Attributes[name] = attribute
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *notificationSubscriptionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = agg
}

// notifSubCreatableChannelTypes are the channel types the service accepts on a user-created
// subscription. Every other wire discriminator is refused with
// NotificationSubscriptionChannelNotAllowedException (verified against the live service).
var notifSubCreatableChannelTypes = []string{"EmailHtml", "EmailPlaintext", "Group", "User"}

// ── CRUD ──────────────────────────────────────────────────────────────────────

const notifSubNilClientSummary = "Provider not configured"

func notifSubNilClientDetail(op string) string {
	return "The notification client is not configured, so the subscription cannot be " + op + "."
}

func (r *notificationSubscriptionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError(notifSubNilClientSummary, notifSubNilClientDetail("created"))
		return
	}

	var model notificationSubscriptionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := notifSubCheckProjectID(&model); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("project_id"), "Invalid project_id", err.Error())
		return
	}

	desiredBlock, hasDesiredBlock := notifSubAdminDesired(model.AdminSettings)

	// The state is built from the write's own response: the service is eventually consistent and
	// a read issued straight after the write can still return the previous state.
	created, err := r.client.NotificationClient.CreateSubscription(r.client.Ctx, notificationapi.CreateSubscriptionArgs{
		CreateParameters: expandNotificationSubscription(&model),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating notification subscription", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating notification subscription", "the service returned no subscription id")
		return
	}

	// The create call carries no admin settings, status or status message; apply them with a
	// follow-up update when asked.
	if followUp := notifSubCreateFollowUp(created, &model); followUp != nil {
		updated, updErr := r.client.NotificationClient.UpdateSubscription(r.client.Ctx, notificationapi.UpdateSubscriptionArgs{
			UpdateParameters: followUp,
			SubscriptionId:   created.Id,
		})
		if updErr != nil {
			// The subscription exists; keep it in state so a retry updates it instead of duplicating it.
			flattenNotificationSubscription(created, &model)
			resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
			resp.Diagnostics.AddError("Error applying admin_settings, status or status_message to the new notification subscription", updErr.Error())
			return
		}
		if updated != nil {
			created = updated
		}
	}

	flattenNotificationSubscription(created, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	resp.Diagnostics.Append(notifSubCheckAdminHonoured(created, hasDesiredBlock, desiredBlock)...)
}

func (r *notificationSubscriptionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError(notifSubNilClientSummary, notifSubNilClientDetail("read"))
		return
	}

	var model notificationSubscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := model.ID.ValueString()
	sub, err := r.client.NotificationClient.GetSubscription(r.client.Ctx, notificationapi.GetSubscriptionArgs{
		SubscriptionId: &id,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading notification subscription", err.Error())
		return
	}

	// ADO soft-deletes notification subscriptions: after a DELETE call the
	// subscription transitions to "pendingDeletion" status before the record is
	// physically removed. Treat that as gone so Terraform removes it from state.
	if sub != nil && sub.Status != nil && *sub.Status == notificationapi.SubscriptionStatusValues.PendingDeletion {
		resp.State.RemoveResource(ctx)
		return
	}

	flattenNotificationSubscription(sub, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *notificationSubscriptionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError(notifSubNilClientSummary, notifSubNilClientDetail("updated"))
		return
	}

	var model notificationSubscriptionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var stateModel notificationSubscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &stateModel)...)
	if resp.Diagnostics.HasError() {
		return
	}

	desiredBlock, hasDesiredBlock := notifSubAdminDesired(model.AdminSettings)

	id := stateModel.ID.ValueString()
	updateParams := expandNotificationSubscriptionUpdate(&model)
	updated, err := r.client.NotificationClient.UpdateSubscription(r.client.Ctx, notificationapi.UpdateSubscriptionArgs{
		UpdateParameters: updateParams,
		SubscriptionId:   &id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating notification subscription", err.Error())
		return
	}
	if updated == nil {
		resp.Diagnostics.AddError("Error updating notification subscription", "the service returned no subscription")
		return
	}

	// State comes from the update's own response, not from a follow-up read.
	flattenNotificationSubscription(updated, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	resp.Diagnostics.Append(notifSubCheckAdminHonoured(updated, hasDesiredBlock, desiredBlock)...)
}

func (r *notificationSubscriptionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError(notifSubNilClientSummary, notifSubNilClientDetail("deleted"))
		return
	}

	var model notificationSubscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := model.ID.ValueString()
	err := r.client.NotificationClient.DeleteSubscription(r.client.Ctx, notificationapi.DeleteSubscriptionArgs{
		SubscriptionId: &id,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting notification subscription", err.Error())
		return
	}
}

// ── admin settings helpers ────────────────────────────────────────────────────

// notifSubAdminDiffers reports whether the subscription's admin settings are missing or differ
// from the wanted value, so a follow-up update is needed.
func notifSubAdminDiffers(sub *notificationapi.NotificationSubscription, want bool) bool {
	if sub == nil || sub.AdminSettings == nil || sub.AdminSettings.BlockUserOptOut == nil {
		return true
	}
	return *sub.AdminSettings.BlockUserOptOut != want
}

// notifSubCheckAdminHonoured fails when admin_settings were configured and the service did not
// apply them (it ignores them for a subscription whose subscriber is not a group).
func notifSubCheckAdminHonoured(sub *notificationapi.NotificationSubscription, configured, want bool) diag.Diagnostics {
	var diags diag.Diagnostics
	if configured && notifSubAdminDiffers(sub, want) {
		diags.AddAttributeError(path.Root("admin_settings"), "admin_settings was not applied",
			"The service did not apply admin_settings. They only take effect when subscriber_id is a group or team.")
	}
	return diags
}

// ── project id ────────────────────────────────────────────────────────────────

// notifSubCheckProjectID validates a configured project_id; an omitted one scopes the subscription
// to the organization.
func notifSubCheckProjectID(model *notificationSubscriptionModel) error {
	if model.ProjectID.IsNull() || model.ProjectID.IsUnknown() {
		return nil
	}
	if _, err := uuid.Parse(model.ProjectID.ValueString()); err != nil {
		return fmt.Errorf("project_id %q is not a valid UUID: %w", model.ProjectID.ValueString(), err)
	}
	return nil
}

// ── expand / flatten ──────────────────────────────────────────────────────────

// notifSubExpandFilter builds the wire filter. Criteria are sent only when they are known and carry
// a real condition; an unset (computed) value, including the service's own empty default clause
// read back into state, leaves the service's criteria in place.
func notifSubExpandFilter(model *notificationSubscriptionModel) *notificationapi.ISubscriptionFilter {
	eventType := model.SubscriptionType.ValueString()
	filterType := model.FilterType.ValueString()
	if filterType == "" {
		filterType = "Expression"
	}
	filter := &notificationapi.ISubscriptionFilter{
		EventType: &eventType,
		Type:      &filterType,
	}
	if eventType == "" {
		filter.EventType = nil // an Artifact (follow) subscription has no event type
	}
	if !model.FilterCriteria.IsNull() && !model.FilterCriteria.IsUnknown() && model.FilterCriteria.ValueString() != "" {
		// The attribute validator rejects invalid JSON at plan time; a value that still fails to
		// parse here is left unsent rather than sent half-formed.
		if criteria, err := notifSubCriteriaParse(model.FilterCriteria.ValueString()); err == nil && !notifSubCriteriaIsPlaceholder(criteria) {
			filter.Criteria = notifSubCriteriaToWire(criteria)
		}
	}
	notifSubExpandFilterDetails(filter, model)
	return filter
}

// notifSubExpandUpdateFilter builds the filter of an update call. The service refuses an update that
// carries the filter of a follow (Artifact) subscription ("Field 'Filter' ... cannot be updated"), so
// none is sent for one; the artifact attributes force a new subscription instead.
func notifSubExpandUpdateFilter(model *notificationSubscriptionModel) *notificationapi.ISubscriptionFilter {
	if !model.FilterType.IsNull() && !model.FilterType.IsUnknown() && model.FilterType.ValueString() == notifSubFilterTypeArtifact {
		return nil
	}
	return notifSubExpandFilter(model)
}

// notifSubExpandChannel builds the wire channel. The address travels only together with
// useCustomAddress = true: the service discards an address otherwise.
func notifSubExpandChannel(model *notificationSubscriptionModel) *notificationapi.ISubscriptionChannel {
	channelType := model.ChannelType.ValueString()
	channel := &notificationapi.ISubscriptionChannel{Type: &channelType}
	useCustom := !model.ChannelUseCustomAddress.IsNull() && !model.ChannelUseCustomAddress.IsUnknown() &&
		model.ChannelUseCustomAddress.ValueBool()
	channel.UseCustomAddress = &useCustom
	if useCustom && !model.ChannelAddress.IsNull() && !model.ChannelAddress.IsUnknown() {
		address := model.ChannelAddress.ValueString()
		channel.Address = &address
	}
	return channel
}

func notifSubKnownString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// notifSubExpandScope builds the scope: the project when project_id is set, the organization
// otherwise. The service reports the type as "none" either way and tells the two apart by id. An
// unparseable project_id leaves the scope id unset rather than substituting the nil UUID (Create
// validates project_id before expanding).
func notifSubExpandScope(model *notificationSubscriptionModel) *notificationapi.SubscriptionScope {
	if model.ProjectID.IsNull() || model.ProjectID.IsUnknown() {
		scopeType := notifSubScopeTypeCollection
		return &notificationapi.SubscriptionScope{Type: &scopeType}
	}
	scopeType := notifSubScopeTypeProject
	scope := &notificationapi.SubscriptionScope{Type: &scopeType}
	if projectID, err := uuid.Parse(model.ProjectID.ValueString()); err == nil {
		scope.Id = &projectID
	}
	return scope
}

// expandNotificationSubscription converts Terraform state to API create parameters. Create
// validates project_id before calling it.
func expandNotificationSubscription(model *notificationSubscriptionModel) *notificationapi.NotificationSubscriptionCreateParameters {
	scope := notifSubExpandScope(model)

	subscriberIDStr := model.SubscriberID.ValueString()
	subscriber := &webapi.IdentityRef{
		Id: &subscriberIDStr,
	}

	return &notificationapi.NotificationSubscriptionCreateParameters{
		Description: notifSubKnownString(model.Description),
		Filter:      notifSubExpandFilter(model),
		Channel:     notifSubExpandChannel(model),
		Scope:       scope,
		Subscriber:  subscriber,
	}
}

// expandNotificationSubscriptionUpdate converts Terraform plan to API update parameters.
func expandNotificationSubscriptionUpdate(model *notificationSubscriptionModel) *notificationapi.NotificationSubscriptionUpdateParameters {
	params := &notificationapi.NotificationSubscriptionUpdateParameters{
		Description: notifSubKnownString(model.Description),
		Filter:      notifSubExpandUpdateFilter(model),
		Channel:     notifSubExpandChannel(model),
		// The service answers an update that carries filter criteria without a scope with a
		// NullReferenceException (TF400898); the scope is the subscription's own project.
		Scope: notifSubExpandScope(model),
	}
	if block, ok := notifSubAdminDesired(model.AdminSettings); ok {
		params.AdminSettings = &notificationapi.SubscriptionAdminSettings{BlockUserOptOut: &block}
	}
	params.Status = notifSubSettableStatus(model.Status)
	params.StatusMessage = notifSubKnownString(model.StatusMessage)
	return params
}

// notifSubFlattenChannel maps the channel's address and custom-address flag. The service returns
// the address only while useCustomAddress is true.
func notifSubFlattenChannel(channel *notificationapi.ISubscriptionChannel, model *notificationSubscriptionModel) {
	if channel == nil {
		if model.ChannelAddress.IsUnknown() {
			model.ChannelAddress = types.StringNull()
		}
		if model.ChannelUseCustomAddress.IsUnknown() {
			model.ChannelUseCustomAddress = types.BoolNull()
		}
		return
	}
	if channel.Type != nil {
		model.ChannelType = types.StringValue(*channel.Type)
	}
	model.ChannelUseCustomAddress = types.BoolValue(channel.UseCustomAddress != nil && *channel.UseCustomAddress)
	switch {
	case channel.Address == nil:
		model.ChannelAddress = types.StringNull()
	case !model.ChannelAddress.IsNull() && !model.ChannelAddress.IsUnknown() &&
		strings.EqualFold(model.ChannelAddress.ValueString(), *channel.Address):
		// Mail addresses compare case-insensitively; keep the configured spelling.
	default:
		model.ChannelAddress = types.StringValue(*channel.Address)
	}
}

// notifSubFlattenCriteria reads the service's criteria back into filter_criteria. A configured
// value that describes the same criteria is kept as written so formatting never shows as drift.
func notifSubFlattenCriteria(filter *notificationapi.ISubscriptionFilter, model *notificationSubscriptionModel) {
	if filter == nil || filter.Criteria == nil {
		model.FilterCriteria = types.StringNull()
		return
	}
	if !model.FilterCriteria.IsNull() && !model.FilterCriteria.IsUnknown() &&
		notifSubCriteriaSemanticallyEqual(model.FilterCriteria.ValueString(), filter.Criteria) {
		return
	}
	canonical, err := notifSubCriteriaCanonicalJSON(filter.Criteria)
	if err != nil {
		model.FilterCriteria = types.StringNull()
		return
	}
	model.FilterCriteria = types.StringValue(canonical)
}

// flattenNotificationSubscription maps the API response struct to the Terraform state model.
//
// IMPORTANT: every Computed (or Optional+Computed) field MUST be set to a known
// value here, even if the API does not return it. Leaving a field as types.Unknown
// after Create/Read causes Terraform to error with "provider still indicated an
// unknown value … after apply".
func flattenNotificationSubscription(sub *notificationapi.NotificationSubscription, model *notificationSubscriptionModel) {
	if sub == nil {
		return
	}

	if sub.Id != nil {
		model.ID = types.StringValue(*sub.Id)
	}

	notifSubFlattenChannel(sub.Channel, model)

	// Filter fields
	if sub.Filter != nil {
		if sub.Filter.Type != nil {
			model.FilterType = types.StringValue(*sub.Filter.Type)
		} else if model.FilterType.IsUnknown() {
			model.FilterType = types.StringNull()
		}
		if sub.Filter.EventType != nil {
			model.SubscriptionType = types.StringValue(*sub.Filter.EventType)
		}
	} else if model.FilterType.IsUnknown() {
		model.FilterType = types.StringNull()
	}
	notifSubFlattenCriteria(sub.Filter, model)
	notifSubFlattenFilterDetails(sub.Filter, model)

	// Subscriber
	if sub.Subscriber != nil && sub.Subscriber.Id != nil {
		model.SubscriberID = types.StringValue(*sub.Subscriber.Id)
	}

	// Scope → project_id
	notifSubFlattenProjectID(sub.Scope, model)

	// Status
	if sub.Status != nil {
		model.Status = types.StringValue(string(*sub.Status))
	} else if model.Status.IsUnknown() {
		model.Status = types.StringNull()
	}

	model.Description = types.StringPointerValue(sub.Description)
	model.AdminSettings = notifSubAdminSettingsFlatten(sub.AdminSettings)
	model.Diagnostics = notifSubDiagnosticsFlatten(sub.Diagnostics)
	notifSubFlattenReadOnly(sub, model)
}
