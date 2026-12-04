//go:build all || resource_notification_subscription

package notification

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
)

func notifSubRoTestEmptyCreateResponse(t *testing.T) resource.CreateResponse {
	t.Helper()
	sch := notifSubTestSchema(t)
	return resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
}

// ── notification-010: import ──────────────────────────────────────────────────

func TestNotifSubReadOnly_ImportStatePassesTheIDThrough(t *testing.T) {
	ctx := context.Background()
	sch := notifSubTestSchema(t)
	r := notifSubTestResource(t, nil)

	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: " 891919 "}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id types.String
	require.False(t, resp.State.GetAttribute(ctx, path.Root("id"), &id).HasError())
	assert.Equal(t, "891919", id.ValueString())

	empty := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "  "}, &empty)
	assert.True(t, empty.Diagnostics.HasError(), "an empty import ID must be refused")
}

// ── notification-005: filter_type ─────────────────────────────────────────────

func TestNotifSubReadOnly_FilterTypeValidator(t *testing.T) {
	// Actor (with inclusion roles) and Artifact (with an artifact) are accepted by the live service;
	// every other type is answered with "Unable to find FilterMatcher", and a lower-case spelling is
	// accepted but read back as Expression.
	for _, good := range []string{"Expression", "Actor", "Artifact"} {
		assert.True(t, notifSubTestValidates(t, "filter_type", good), "filter_type %q must be accepted", good)
	}
	for _, bad := range []string{"Role", "RoleBased", "Block", "Unsupported", "expression", "Bogus", ""} {
		assert.False(t, notifSubTestValidates(t, "filter_type", bad), "filter_type %q must be rejected", bad)
	}
}

// ── notification-018 / 019: status and status_message ─────────────────────────

func TestNotifSubReadOnly_StatusValidator(t *testing.T) {
	assert.True(t, notifSubTestValidates(t, "status", "enabled"))
	assert.True(t, notifSubTestValidates(t, "status", "disabled"))
	// The service ignores unknown statuses and deletes the subscription on pendingDeletion.
	for _, bad := range []string{"pendingDeletion", "disabledByAdmin", "jailedByNotificationsVolume", "Enabled", "bogus", ""} {
		assert.False(t, notifSubTestValidates(t, "status", bad), "status %q must be rejected", bad)
	}
}

func TestNotifSubReadOnly_StatusAndMessageAreWritable(t *testing.T) {
	sch := notifSubTestSchema(t)
	for _, name := range []string{"status", "status_message"} {
		attribute, ok := sch.Attributes[name].(schema.StringAttribute)
		require.True(t, ok)
		assert.True(t, attribute.Optional, "%s is configurable", name)
		assert.True(t, attribute.Computed, "%s is read back when unset", name)
	}
}

func TestNotifSubReadOnly_UpdateSendsStatusAndMessage(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.Status = types.StringValue("disabled")
	model.StatusMessage = types.StringValue("paused for the release")
	params := expandNotificationSubscriptionUpdate(&model)
	require.NotNil(t, params.Status)
	assert.Equal(t, notificationapi.SubscriptionStatusValues.Disabled, *params.Status)
	require.NotNil(t, params.StatusMessage)
	assert.Equal(t, "paused for the release", *params.StatusMessage)

	// A cleared message is sent as an empty string: that is how the service clears it.
	model.StatusMessage = types.StringValue("")
	require.NotNil(t, expandNotificationSubscriptionUpdate(&model).StatusMessage)
	assert.Equal(t, "", *expandNotificationSubscriptionUpdate(&model).StatusMessage)
}

func TestNotifSubReadOnly_UpdateNeverSendsAStatusTheServiceSetsItself(t *testing.T) {
	// The planned status of an unconfigured attribute is the one in state; it must not be sent back.
	for _, readBack := range []types.String{
		types.StringValue("disabledByAdmin"), types.StringValue("pendingDeletion"), types.StringNull(), types.StringUnknown(),
	} {
		model := notifSubTestPlannedModel()
		model.Status = readBack
		model.StatusMessage = types.StringNull()
		params := expandNotificationSubscriptionUpdate(&model)
		assert.Nil(t, params.Status, "status %v must not be sent", readBack)
		assert.Nil(t, params.StatusMessage)
	}
}

func TestNotifSubReadOnly_CreateAppliesStatusFromTheWriteResponses(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl) // no GetSubscription: a read after the write can be stale

	created := notifSubTestAPISubscription("400") // the service creates every subscription enabled
	disabled := notificationapi.SubscriptionStatusValues.Disabled
	message := "paused for the release"
	patched := notifSubTestAPISubscription("400")
	patched.Status = &disabled
	patched.StatusMessage = &message

	mock.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(created, nil).Times(1)
	mock.EXPECT().UpdateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.UpdateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			require.Equal(t, "400", *args.SubscriptionId)
			require.Equal(t, disabled, *args.UpdateParameters.Status)
			require.Equal(t, message, *args.UpdateParameters.StatusMessage)
			assert.Nil(t, args.UpdateParameters.AdminSettings, "only what the create call could not carry is sent")
			assert.Nil(t, args.UpdateParameters.Filter, "a follow-up must not resend the filter")
			return patched, nil
		},
	).Times(1)

	model := notifSubTestPlannedModel()
	model.Status = types.StringValue("disabled")
	model.StatusMessage = types.StringValue(message)
	sch := notifSubTestSchema(t)
	resp := notifSubRoTestEmptyCreateResponse(t)
	notifSubTestResource(t, mock).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "disabled", got.Status.ValueString())
	assert.Equal(t, message, got.StatusMessage.ValueString())
}

func TestNotifSubReadOnly_CreateWithTheDefaultStatusMakesNoFollowUp(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl) // no UpdateSubscription expectation
	mock.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(notifSubTestAPISubscription("401"), nil).Times(1)

	model := notifSubTestPlannedModel()
	model.Status = types.StringValue("enabled")
	sch := notifSubTestSchema(t)
	resp := notifSubRoTestEmptyCreateResponse(t)
	notifSubTestResource(t, mock).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestNotifSubReadOnly_UpdateStateCarriesTheStatusFromTheUpdateResponse(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	disabled := notificationapi.SubscriptionStatusValues.Disabled
	message := "off for now"
	updated := notifSubTestAPISubscription("402")
	updated.Status = &disabled
	updated.StatusMessage = &message
	mock.EXPECT().UpdateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.UpdateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			require.Equal(t, disabled, *args.UpdateParameters.Status)
			return updated, nil
		},
	).Times(1)

	prior := notifSubTestPlannedModel()
	prior.ID = types.StringValue("402")
	plan := prior
	plan.Status, plan.StatusMessage = types.StringValue("disabled"), types.StringValue(message)
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)
	plan.FilterType, plan.FilterCriteria = types.StringValue("Expression"), types.StringNull()
	plan.AdminSettings = types.ObjectNull(notifSubAdminSettingsAttrTypes())

	sch := notifSubTestSchema(t)
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch, Raw: notifSubTestRaw(t, prior)}}
	notifSubTestResource(t, mock).Update(ctx, resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, plan)},
		State: tfsdk.State{Schema: sch, Raw: notifSubTestRaw(t, prior)},
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "disabled", got.Status.ValueString())
	assert.Equal(t, message, got.StatusMessage.ValueString())
}

// ── notification-023: project_id is optional (organization scope) ─────────────

func TestNotifSubReadOnly_ProjectIDIsOptional(t *testing.T) {
	attribute, ok := notifSubTestSchema(t).Attributes["project_id"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, attribute.Optional)
	assert.False(t, attribute.Required)
	assert.False(t, attribute.Computed, "an omitted project_id stays null, it is not filled in by the service")
}

func TestNotifSubReadOnly_ExpandWithoutProjectScopesToTheOrganization(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.ProjectID = types.StringNull()
	for _, scope := range []*notificationapi.SubscriptionScope{
		expandNotificationSubscription(&model).Scope,
		// The service fails a criteria update that carries no scope with TF400898.
		expandNotificationSubscriptionUpdate(&model).Scope,
	} {
		require.NotNil(t, scope)
		assert.Equal(t, "collection", *scope.Type)
		assert.Nil(t, scope.Id)
	}
	require.NoError(t, notifSubCheckProjectID(&model))
}

func TestNotifSubReadOnly_CreateWithoutProjectCallsTheService(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	collection := notifSubTestAPISubscription("403")
	collection.Scope = &notificationapi.SubscriptionScope{Id: &notifSubCollectionScopeID}
	mock.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.CreateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			require.Equal(t, "collection", *args.CreateParameters.Scope.Type)
			require.Nil(t, args.CreateParameters.Scope.Id)
			return collection, nil
		},
	).Times(1)

	model := notifSubTestPlannedModel()
	model.ProjectID = types.StringNull()
	sch := notifSubTestSchema(t)
	resp := notifSubRoTestEmptyCreateResponse(t)
	notifSubTestResource(t, mock).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.True(t, got.ProjectID.IsNull(), "the organization scope id is not a project_id")
}

func TestNotifSubReadOnly_FlattenProjectID(t *testing.T) {
	project := uuid.MustParse(notifSubTestProjectID)
	cases := map[string]struct {
		scope *notificationapi.SubscriptionScope
		prior types.String
		want  types.String
	}{
		"project":                 {&notificationapi.SubscriptionScope{Id: &project}, types.StringUnknown(), types.StringValue(notifSubTestProjectID)},
		"organization marker":     {&notificationapi.SubscriptionScope{Id: &notifSubCollectionScopeID}, types.StringUnknown(), types.StringNull()},
		"nil UUID":                {&notificationapi.SubscriptionScope{Id: &uuid.Nil}, types.StringNull(), types.StringNull()},
		"no scope, unknown prior": {nil, types.StringUnknown(), types.StringNull()},
		"configured spelling kept": {
			&notificationapi.SubscriptionScope{Id: &project}, types.StringValue("00000000-0000-0000-0000-0000000000AA"),
			types.StringValue("00000000-0000-0000-0000-0000000000AA"),
		},
	}
	for name, c := range cases {
		model := notifSubTestPlannedModel()
		model.ProjectID = c.prior
		notifSubFlattenProjectID(c.scope, &model)
		assert.Equal(t, c.want, model.ProjectID, name)
	}
}

func TestNotifSubReadOnly_ProjectScopeChangeForcesReplacement(t *testing.T) {
	replaces := func(stateRaw tftypes.Value, state, plan types.String) bool {
		resp := &planmodifier.StringResponse{}
		notifSubScopeRequiresReplace().PlanModifyString(context.Background(), planmodifier.StringRequest{
			State: tfsdk.State{Raw: stateRaw}, StateValue: state, PlanValue: plan,
		}, resp)
		return resp.RequiresReplace
	}
	existing := tftypes.NewValue(tftypes.String, "x") // any non-null state: the resource exists
	none := tftypes.NewValue(tftypes.String, nil)     // no state: the resource is being created

	assert.True(t, replaces(existing, types.StringValue("a"), types.StringValue("b")), "project to another project")
	assert.True(t, replaces(existing, types.StringNull(), types.StringValue("b")), "organization to a project")
	assert.True(t, replaces(existing, types.StringValue("a"), types.StringNull()), "project to the organization")
	assert.False(t, replaces(existing, types.StringValue("a"), types.StringValue("a")))
	assert.False(t, replaces(existing, types.StringNull(), types.StringNull()))
	assert.False(t, replaces(none, types.StringNull(), types.StringValue("b")), "a create is not a replacement")
}

// ── notification-022: the scope type is not writable ──────────────────────────

func TestNotifSubReadOnly_ScopeTypeIsNotAnAttribute(t *testing.T) {
	// The service reports every scope type as "none" whatever is sent (project, collection or none)
	// and tells the scopes apart by id alone, so a scope_type attribute could never read back.
	_, ok := notifSubTestSchema(t).Attributes["scope_type"]
	assert.False(t, ok)
}

// ── read-only computed values ─────────────────────────────────────────────────

func TestNotifSubReadOnly_ReadOnlyAttributesAreComputedOnly(t *testing.T) {
	sch := notifSubTestSchema(t)
	for _, name := range []string{
		"flags", "permissions", "modified_date", "scope_name", "extended_properties",
		"subscriber_descriptor", "subscriber_display_name", "last_modified_by_id",
		"last_modified_by_display_name", "last_modified_by_descriptor", "last_modified_by_is_deleted_in_origin",
	} {
		attribute, ok := sch.Attributes[name]
		require.True(t, ok, "%s must be in the schema", name)
		assert.True(t, attribute.IsComputed(), "%s is computed", name)
		assert.False(t, attribute.IsOptional() || attribute.IsRequired(), "%s is read-only", name)
	}
}

func notifSubRoTestFullSubscription() *notificationapi.NotificationSubscription {
	sub := notifSubTestAPISubscription("500")
	flags := notificationapi.SubscriptionFlags("groupSubscription, canOptOut")
	permissions := notificationapi.SubscriptionPermissions("view, edit, delete")
	modified := azuredevops.Time{Time: time.Date(2026, 12, 4, 11, 37, 51, 610_000_000, time.UTC)}
	scopeName := "Fixture project"
	descriptor, display, id, deleted := "aad.QUJD", "Ada Lovelace", "49e26c2f-ec33-6e72-b494-dedb0aee09e1", true
	extended := map[string]string{"detailedDescription": "all work items"}
	status := "kept"
	sub.Flags, sub.Permissions, sub.ModifiedDate = &flags, &permissions, &modified
	sub.Scope.Name = &scopeName
	sub.ExtendedProperties = &extended
	sub.StatusMessage = &status
	sub.Subscriber = &webapi.IdentityRef{Id: sub.Subscriber.Id, Descriptor: &descriptor, DisplayName: &display}
	sub.LastModifiedBy = &webapi.IdentityRef{Id: &id, Descriptor: &descriptor, DisplayName: &display, IsDeletedInOrigin: &deleted}
	return sub
}

func TestNotifSubReadOnly_FlattenMapsEveryComputedValue(t *testing.T) {
	model := notifSubTestPlannedModel()
	flattenNotificationSubscription(notifSubRoTestFullSubscription(), &model)

	assert.Equal(t, "groupSubscription, canOptOut", model.Flags.ValueString())
	assert.Equal(t, "view, edit, delete", model.Permissions.ValueString())
	assert.Equal(t, "2026-12-04T11:37:51.61Z", model.ModifiedDate.ValueString(), "millisecond precision is kept")
	assert.Equal(t, "Fixture project", model.ScopeName.ValueString())
	assert.Equal(t, "kept", model.StatusMessage.ValueString())
	assert.Equal(t, "aad.QUJD", model.SubscriberDescriptor.ValueString())
	assert.Equal(t, "Ada Lovelace", model.SubscriberDisplayName.ValueString())
	assert.Equal(t, "49e26c2f-ec33-6e72-b494-dedb0aee09e1", model.LastModifiedByID.ValueString())
	assert.Equal(t, "Ada Lovelace", model.LastModifiedByDisplayName.ValueString())
	assert.Equal(t, "aad.QUJD", model.LastModifiedByDescriptor.ValueString())
	assert.True(t, model.LastModifiedByIsDeletedInOrigin.ValueBool())
	assert.Equal(t, map[string]string{"detailedDescription": "all work items"}, notifSubRoTestStringMap(t, model.ExtendedProperties))
}

func notifSubRoTestStringMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	for k, v := range m.Elements() {
		s, ok := v.(types.String)
		require.True(t, ok)
		out[k] = s.ValueString()
	}
	return out
}

func TestNotifSubReadOnly_FlattenAbsentValuesAreKnownNulls(t *testing.T) {
	model := notifSubTestPlannedModel()
	flattenNotificationSubscription(notifSubTestAPISubscription("501"), &model)

	for name, v := range map[string]interface{ IsUnknown() bool }{
		"flags": model.Flags, "permissions": model.Permissions, "modified_date": model.ModifiedDate,
		"scope_name": model.ScopeName, "extended_properties": model.ExtendedProperties,
		"subscriber_descriptor": model.SubscriberDescriptor, "subscriber_display_name": model.SubscriberDisplayName,
		"last_modified_by_id": model.LastModifiedByID, "last_modified_by_display_name": model.LastModifiedByDisplayName,
		"last_modified_by_descriptor": model.LastModifiedByDescriptor, "last_modified_by_is_deleted_in_origin": model.LastModifiedByIsDeletedInOrigin,
		"status_message": model.StatusMessage,
	} {
		assert.False(t, v.IsUnknown(), "%s must be known after the write", name)
	}
	assert.True(t, model.ExtendedProperties.IsNull())
	assert.True(t, model.LastModifiedByID.IsNull())
}

func TestNotifSubReadOnly_ReadRoundTripsEveryComputedValue(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	mock.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(notifSubRoTestFullSubscription(), nil).Times(1)

	prior := notifSubTestPlannedModel()
	prior.ID = types.StringValue("500")
	sch := notifSubTestSchema(t)
	resp := resource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: notifSubTestRaw(t, prior)}}
	notifSubTestResource(t, mock).Read(ctx, resource.ReadRequest{State: tfsdk.State{Schema: sch, Raw: notifSubTestRaw(t, prior)}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "groupSubscription, canOptOut", got.Flags.ValueString())
	assert.Equal(t, "Ada Lovelace", got.LastModifiedByDisplayName.ValueString())
}

// ── notification-182..185: evaluation tracing window and counters ─────────────

func TestNotifSubReadOnly_EvaluationTracingWindowAndCounters(t *testing.T) {
	enabled := true
	start := azuredevops.Time{Time: time.Date(2026, 12, 4, 7, 46, 41, 0, time.UTC)}
	end := azuredevops.Time{Time: time.Date(2026, 12, 5, 7, 46, 41, 0, time.UTC)}
	maxEntries, traced := 100, 12
	attrs := notifSubDiagnosticsFlatten(&notificationapi.SubscriptionDiagnostics{
		EvaluationTracing: &notificationapi.SubscriptionTracing{
			Enabled: &enabled, StartDate: &start, EndDate: &end, MaxTracedEntries: &maxEntries, TracedEntries: &traced,
		},
	}).Attributes()

	assert.Equal(t, types.BoolValue(true), attrs["evaluation_tracing_enabled"])
	assert.Equal(t, types.StringValue("2026-12-04T07:46:41Z"), attrs["evaluation_tracing_start_date"])
	assert.Equal(t, types.StringValue("2026-12-05T07:46:41Z"), attrs["evaluation_tracing_end_date"])
	assert.Equal(t, types.Int64Value(100), attrs["evaluation_tracing_max_traced_entries"])
	assert.Equal(t, types.Int64Value(12), attrs["evaluation_tracing_traced_entries"])
	// A tracing block the service never switched on keeps its flag false and the rest null.
	idle := notifSubDiagnosticsFlatten(nil).Attributes()
	assert.Equal(t, types.BoolValue(false), idle["evaluation_tracing_enabled"])
	assert.Equal(t, types.StringNull(), idle["evaluation_tracing_start_date"])
	assert.Equal(t, types.Int64Null(), idle["evaluation_tracing_traced_entries"])
}

// ── data source ───────────────────────────────────────────────────────────────

func TestNotifSubReadOnly_DataSourceFlattenMapsTheComputedValues(t *testing.T) {
	var model notificationSubscriptionDataModel
	flattenNotificationSubscriptionData(notifSubRoTestFullSubscription(), &model)
	assert.Equal(t, "groupSubscription, canOptOut", model.Flags.ValueString())
	assert.Equal(t, "view, edit, delete", model.Permissions.ValueString())
	assert.Equal(t, "2026-12-04T11:37:51.61Z", model.ModifiedDate.ValueString())
	assert.Equal(t, "kept", model.StatusMessage.ValueString())
	assert.Equal(t, "Ada Lovelace", model.SubscriberDisplayName.ValueString())
	assert.Equal(t, "49e26c2f-ec33-6e72-b494-dedb0aee09e1", model.LastModifiedByID.ValueString())
	assert.True(t, model.LastModifiedByIsDeletedInOrigin.ValueBool())
	assert.Equal(t, notifSubTestProjectID, model.ProjectID.ValueString())
	assert.Len(t, model.ExtendedProperties.Elements(), 1)
}

func TestNotifSubReadOnly_DataSourceOrganizationScopeHasNoProject(t *testing.T) {
	sub := notifSubTestAPISubscription("502")
	sub.Scope = &notificationapi.SubscriptionScope{Id: &notifSubCollectionScopeID}
	var model notificationSubscriptionDataModel
	flattenNotificationSubscriptionData(sub, &model)
	assert.True(t, model.ProjectID.IsNull())
}
