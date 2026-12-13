package notification

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// ── import ────────────────────────────────────────────────────────────────────

var _ resource.ResourceWithImportState = &notificationSubscriptionResource{}

// ImportState adopts an existing subscription by its id; Read fills in everything else.
func (r *notificationSubscriptionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		resp.Diagnostics.AddError("Invalid import ID", "the import ID is the notification subscription id and must not be empty")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// ── scope ─────────────────────────────────────────────────────────────────────

// notifSubCollectionScopeID is the scope id the service reports for a subscription that is scoped
// to the whole organization (it spells "collection" in the last ten bytes).
var notifSubCollectionScopeID = uuid.MustParse("00000000-0000-636f-6c6c-656374696f6e")

const (
	notifSubScopeTypeProject    = "project"
	notifSubScopeTypeCollection = "collection"
)

// notifSubScopeRequiresReplaceModifier forces a new subscription when project_id changes, including
// when it is added to or removed from a subscription scoped to the organization (null in state).
type notifSubScopeRequiresReplaceModifier struct{}

func notifSubScopeRequiresReplace() planmodifier.String {
	return notifSubScopeRequiresReplaceModifier{}
}

func (m notifSubScopeRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when the project scope changes"
}

func (m notifSubScopeRequiresReplaceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m notifSubScopeRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	exists := !req.StateValue.IsNull() || !req.State.Raw.IsNull()
	if exists && !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}

// notifSubFlattenProjectID maps the scope id to project_id. A subscription scoped to the
// organization has no project: the service reports the collection marker (or the nil UUID).
func notifSubFlattenProjectID(scope *notificationapi.SubscriptionScope, model *notificationSubscriptionModel) {
	if scope == nil || scope.Id == nil {
		if model.ProjectID.IsUnknown() {
			model.ProjectID = types.StringNull()
		}
		return
	}
	if *scope.Id == uuid.Nil || *scope.Id == notifSubCollectionScopeID {
		model.ProjectID = types.StringNull()
		return
	}
	if !model.ProjectID.IsNull() && !model.ProjectID.IsUnknown() && strings.EqualFold(model.ProjectID.ValueString(), scope.Id.String()) {
		return // UUIDs compare case-insensitively; keep the configured spelling
	}
	model.ProjectID = types.StringValue(scope.Id.String())
}

// ── status ────────────────────────────────────────────────────────────────────

// notifSubSettableStatuses are the only statuses an update may set. The service silently ignores any
// other value, except pendingDeletion, which deletes the subscription.
var notifSubSettableStatuses = []string{
	string(notificationapi.SubscriptionStatusValues.Enabled),
	string(notificationapi.SubscriptionStatusValues.Disabled),
}

// notifSubSettableStatus returns the status to send: only a known enabled or disabled value.
func notifSubSettableStatus(v types.String) *notificationapi.SubscriptionStatus {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	for _, s := range notifSubSettableStatuses {
		if v.ValueString() == s {
			status := notificationapi.SubscriptionStatus(s)
			return &status
		}
	}
	return nil
}

// notifSubCreateFollowUp builds the update that applies what the create call cannot carry: the
// admin settings, the status and the status message. It returns nil when the created
// subscription already matches the plan.
func notifSubCreateFollowUp(created *notificationapi.NotificationSubscription, model *notificationSubscriptionModel) *notificationapi.NotificationSubscriptionUpdateParameters {
	params := &notificationapi.NotificationSubscriptionUpdateParameters{}
	changed := false
	if block, ok := notifSubAdminDesired(model.AdminSettings); ok && notifSubAdminDiffers(created, block) {
		params.AdminSettings = &notificationapi.SubscriptionAdminSettings{BlockUserOptOut: &block}
		changed = true
	}
	if status := notifSubSettableStatus(model.Status); status != nil && (created.Status == nil || *created.Status != *status) {
		params.Status = status
		changed = true
	}
	if message := notifSubKnownString(model.StatusMessage); message != nil && (created.StatusMessage == nil || *created.StatusMessage != *message) {
		params.StatusMessage = message
		changed = true
	}
	if !changed {
		return nil
	}
	return params
}

// ── read-only values ──────────────────────────────────────────────────────────

// notifSubReadOnlyValues are the values the service computes for a subscription. The resource and
// the data source copy them into their own models.
type notifSubReadOnlyValues struct {
	Flags, Permissions, ModifiedDate, ScopeName types.String
	ExtendedProperties                          types.Map
	SubscriberDescriptor, SubscriberDisplayName types.String
	LastModifiedByID, LastModifiedByDisplayName types.String
	LastModifiedByDescriptor                    types.String
	LastModifiedByIsDeletedInOrigin             types.Bool
	SubscriberIsDeletedInOrigin                 types.Bool
	UserSettings                                types.Object
}

func notifSubReadOnlyOf(sub *notificationapi.NotificationSubscription) notifSubReadOnlyValues {
	v := notifSubReadOnlyValues{
		Flags:        types.StringNull(),
		Permissions:  types.StringNull(),
		ModifiedDate: types.StringNull(),
		ScopeName:    types.StringNull(),
	}
	if sub.Flags != nil {
		v.Flags = types.StringValue(string(*sub.Flags))
	}
	if sub.Permissions != nil {
		v.Permissions = types.StringValue(string(*sub.Permissions))
	}
	if sub.ModifiedDate != nil {
		v.ModifiedDate = types.StringValue(sub.ModifiedDate.Time.UTC().Format(time.RFC3339Nano))
	}
	if sub.Scope != nil {
		v.ScopeName = types.StringPointerValue(sub.Scope.Name)
	}
	v.ExtendedProperties = notifSubExtendedProperties(sub.ExtendedProperties)
	v.SubscriberDescriptor, v.SubscriberDisplayName = notifSubIdentityNames(sub.Subscriber)
	v.SubscriberIsDeletedInOrigin = types.BoolNull()
	if sub.Subscriber != nil {
		v.SubscriberIsDeletedInOrigin = types.BoolPointerValue(sub.Subscriber.IsDeletedInOrigin)
	}
	v.UserSettings = notifSubUserSettingsFlatten(sub.UserSettings)
	v.LastModifiedByDescriptor, v.LastModifiedByDisplayName = notifSubIdentityNames(sub.LastModifiedBy)
	v.LastModifiedByID = types.StringNull()
	v.LastModifiedByIsDeletedInOrigin = types.BoolNull()
	if sub.LastModifiedBy != nil {
		v.LastModifiedByID = types.StringPointerValue(sub.LastModifiedBy.Id)
		v.LastModifiedByIsDeletedInOrigin = types.BoolPointerValue(sub.LastModifiedBy.IsDeletedInOrigin)
	}
	return v
}

func notifSubIdentityNames(ref *webapi.IdentityRef) (descriptor, displayName types.String) {
	if ref == nil {
		return types.StringNull(), types.StringNull()
	}
	return types.StringPointerValue(ref.Descriptor), types.StringPointerValue(ref.DisplayName)
}

func notifSubExtendedProperties(props *map[string]string) types.Map {
	if props == nil {
		return types.MapNull(types.StringType)
	}
	elements := make(map[string]attr.Value, len(*props))
	for k, v := range *props {
		elements[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elements)
}

// notifSubFlattenReadOnly copies the computed values of the subscription into the resource model.
func notifSubFlattenReadOnly(sub *notificationapi.NotificationSubscription, model *notificationSubscriptionModel) {
	v := notifSubReadOnlyOf(sub)
	model.Flags = v.Flags
	model.Permissions = v.Permissions
	model.ModifiedDate = v.ModifiedDate
	model.ScopeName = v.ScopeName
	model.ExtendedProperties = v.ExtendedProperties
	model.SubscriberDescriptor = v.SubscriberDescriptor
	model.SubscriberDisplayName = v.SubscriberDisplayName
	model.LastModifiedByID = v.LastModifiedByID
	model.LastModifiedByDisplayName = v.LastModifiedByDisplayName
	model.LastModifiedByDescriptor = v.LastModifiedByDescriptor
	model.LastModifiedByIsDeletedInOrigin = v.LastModifiedByIsDeletedInOrigin
	model.SubscriberIsDeletedInOrigin = v.SubscriberIsDeletedInOrigin
	model.UserSettings = v.UserSettings
	model.StatusMessage = types.StringPointerValue(sub.StatusMessage)
}

// notifSubReadOnlySchemaAttributes are the computed attributes of the resource schema.
func notifSubReadOnlySchemaAttributes() map[string]schema.Attribute {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	keptString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Computed: true, Description: description,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	return map[string]schema.Attribute{
		"flags": computedString("Read-only flags the service reports for the subscription, comma separated " +
			"(for example `none` or `groupSubscription, canOptOut`)."),
		"permissions": computedString("What the calling identity may do with the subscription, comma separated " +
			"(`view`, `edit`, `delete`)."),
		"modified_date": computedString("RFC 3339 time the subscription was last modified (or created)."),
		"scope_name":    computedString("Display name of the scope of the subscription, when the service reports one."),
		"extended_properties": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "Extra properties the service attaches to the subscription.",
		},
		// The subscriber cannot be changed (a new one forces a new subscription), so an update
		// never changes what is known about it.
		"subscriber_descriptor": keptString("Descriptor of the subscriber identity."),
		"subscriber_is_deleted_in_origin": schema.BoolAttribute{
			Computed:      true,
			Description:   "Whether the subscriber identity was deleted in its origin directory.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"user_settings":           notifSubUserSettingsSchema(),
		"subscriber_display_name": keptString("Display name of the subscriber identity."),
		"last_modified_by_id":     computedString("Identity ID of the user that last modified (or created) the subscription."),
		"last_modified_by_display_name": computedString("Display name of the user that last modified (or created) " +
			"the subscription."),
		"last_modified_by_descriptor": computedString("Descriptor of the user that last modified (or created) " +
			"the subscription."),
		"last_modified_by_is_deleted_in_origin": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the identity that last modified the subscription was deleted in its origin directory.",
		},
	}
}
