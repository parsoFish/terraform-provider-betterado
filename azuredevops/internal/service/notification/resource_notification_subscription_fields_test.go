//go:build all || resource_notification_subscription

package notification

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	notifSubTestProjectID    = "00000000-0000-0000-0000-0000000000aa"
	notifSubTestEventType    = "ms.vss-work.workitem-changed-event"
	notifSubTestSubscriberID = "11111111-1111-1111-1111-111111111111"
)

func notifSubTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewNotificationSubscriptionResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func notifSubTestRaw(t *testing.T, model notificationSubscriptionModel) tftypes.Value {
	t.Helper()
	state := tfsdk.State{
		Schema: notifSubTestSchema(t),
		Raw:    tftypes.NewValue(notifSubTestSchema(t).Type().TerraformType(context.Background()), nil),
	}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state.Raw
}

// notifSubTestPlannedModel is a planned model for a create: computed values are unknown.
func notifSubTestPlannedModel() notificationSubscriptionModel {
	return notificationSubscriptionModel{
		ID:                      types.StringUnknown(),
		ProjectID:               types.StringValue(notifSubTestProjectID),
		SubscriptionType:        types.StringValue(notifSubTestEventType),
		SubscriberID:            types.StringValue(notifSubTestSubscriberID),
		ChannelType:             types.StringValue("EmailHtml"),
		ChannelAddress:          types.StringUnknown(),
		ChannelUseCustomAddress: types.BoolUnknown(),
		FilterType:              types.StringUnknown(),
		FilterCriteria:          types.StringUnknown(),
		Status:                  types.StringUnknown(),
		Description:             types.StringUnknown(),
		AdminSettings:           types.ObjectUnknown(notifSubAdminSettingsAttrTypes()),
		Diagnostics:             types.ObjectUnknown(notifSubDiagnosticsAttrTypes()),

		StatusMessage:                   types.StringUnknown(),
		Flags:                           types.StringUnknown(),
		Permissions:                     types.StringUnknown(),
		ModifiedDate:                    types.StringUnknown(),
		ScopeName:                       types.StringUnknown(),
		ExtendedProperties:              types.MapUnknown(types.StringType),
		SubscriberDescriptor:            types.StringUnknown(),
		SubscriberDisplayName:           types.StringUnknown(),
		LastModifiedByID:                types.StringUnknown(),
		LastModifiedByDisplayName:       types.StringUnknown(),
		LastModifiedByDescriptor:        types.StringUnknown(),
		LastModifiedByIsDeletedInOrigin: types.BoolUnknown(),
		SubscriberIsDeletedInOrigin:     types.BoolUnknown(),
		UserSettings:                    types.ObjectUnknown(notifSubUserSettingsAttrTypes()),

		FilterClause:        types.ListNull(types.ObjectType{AttrTypes: notifSubClauseAttrTypes()}),
		FilterGroup:         types.ListNull(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()}),
		FilterMaxGroupLevel: types.Int64Unknown(),
		FilterInclusions:    types.SetUnknown(types.StringType),
		FilterExclusions:    types.SetUnknown(types.StringType),
		FilterArtifactID:    types.StringUnknown(),
		FilterArtifactType:  types.StringUnknown(),
		FilterArtifactURI:   types.StringUnknown(),
	}
}

func notifSubTestAPISubscription(id string) *notificationapi.NotificationSubscription {
	projectID := uuid.MustParse(notifSubTestProjectID)
	eventType, filterType, channelType := notifSubTestEventType, "Expression", "EmailHtml"
	subscriber := notifSubTestSubscriberID
	status := notificationapi.SubscriptionStatus("enabled")
	scopeType := "none"
	useCustom := false
	return &notificationapi.NotificationSubscription{
		Id:         &id,
		Channel:    &notificationapi.ISubscriptionChannel{Type: &channelType, UseCustomAddress: &useCustom},
		Filter:     &notificationapi.ISubscriptionFilter{EventType: &eventType, Type: &filterType},
		Subscriber: &webapi.IdentityRef{Id: &subscriber},
		Scope:      &notificationapi.SubscriptionScope{Id: &projectID, Type: &scopeType},
		Status:     &status,
	}
}

func notifSubTestResource(t *testing.T, mock *azdosdkmocks.MockNotificationClient) *notificationSubscriptionResource {
	t.Helper()
	r := &notificationSubscriptionResource{}
	if mock != nil {
		r.client = &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}
	}
	return r
}

// ── notification-011: a nil client is an error, never a silent skip ───────────

func TestNotifSubFields_NilClientFailsEveryOperation(t *testing.T) {
	ctx := context.Background()
	r := notifSubTestResource(t, nil)
	sch := notifSubTestSchema(t)
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}

	var create resource.CreateResponse
	create.State = state
	r.Create(ctx, resource.CreateRequest{}, &create)
	assert.True(t, create.Diagnostics.HasError(), "Create must fail without a client")

	var read resource.ReadResponse
	read.State = state
	r.Read(ctx, resource.ReadRequest{}, &read)
	assert.True(t, read.Diagnostics.HasError(), "Read must fail without a client")

	var update resource.UpdateResponse
	update.State = state
	r.Update(ctx, resource.UpdateRequest{}, &update)
	assert.True(t, update.Diagnostics.HasError(), "Update must fail without a client")

	var del resource.DeleteResponse
	r.Delete(ctx, resource.DeleteRequest{}, &del)
	assert.True(t, del.Diagnostics.HasError(), "Delete must fail without a client")
}

// ── notification-008: project_id must be a UUID ───────────────────────────────

func notifSubTestStringValidators(t *testing.T, attrName string) []validator.String {
	t.Helper()
	attribute, ok := notifSubTestSchema(t).Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok, "%s must be a string attribute", attrName)
	return attribute.Validators
}

func notifSubTestValidates(t *testing.T, attrName, value string) bool {
	t.Helper()
	for _, v := range notifSubTestStringValidators(t, attrName) {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root(attrName), ConfigValue: types.StringValue(value),
		}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestNotifSubFields_ProjectIDValidator(t *testing.T) {
	assert.True(t, notifSubTestValidates(t, "project_id", notifSubTestProjectID))
	assert.True(t, notifSubTestValidates(t, "project_id", "6DDB680C-093D-4953-9561-2266EB7AF800"))
	for _, bad := range []string{"", "not-a-uuid", "6ddb680c093d495395612266eb7af800", "betterado-standing-demo"} {
		assert.False(t, notifSubTestValidates(t, "project_id", bad), "project_id %q must be rejected", bad)
	}
}

func TestNotifSubFields_CreateRejectsNonUUIDProjectWithoutCallingTheService(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl) // no EXPECT: any service call fails the test
	r := notifSubTestResource(t, mock)

	model := notifSubTestPlannedModel()
	model.ProjectID = types.StringValue("not-a-uuid")
	sch := notifSubTestSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "project_id")
}

func TestNotifSubFields_UpdateCarriesTheProjectScope(t *testing.T) {
	// The service fails an update that carries filter criteria but no scope with TF400898.
	model := notifSubTestPlannedModel()
	scope := expandNotificationSubscriptionUpdate(&model).Scope
	require.NotNil(t, scope)
	assert.Equal(t, notifSubTestProjectID, scope.Id.String())
	assert.Equal(t, "project", *scope.Type)
}

func TestNotifSubFields_ExpandNeverSubstitutesTheNilUUID(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.ProjectID = types.StringValue("not-a-uuid")
	params := expandNotificationSubscription(&model)
	assert.Nil(t, params.Scope.Id, "an unparseable project_id must not become the nil UUID")
}

// ── notification-009: subscriber_id / subscription_type force replacement ─────

func notifSubTestRequiresReplace(t *testing.T, attrName, from, to string) bool {
	t.Helper()
	attribute, ok := notifSubTestSchema(t).Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok)
	resp := &planmodifier.StringResponse{}
	for _, m := range attribute.PlanModifiers {
		m.PlanModifyString(context.Background(), planmodifier.StringRequest{
			Path: path.Root(attrName), StateValue: types.StringValue(from), PlanValue: types.StringValue(to),
		}, resp)
	}
	return resp.RequiresReplace
}

func TestNotifSubFields_ImmutableAttributesRequireReplace(t *testing.T) {
	for _, attrName := range []string{"subscriber_id", "subscription_type", "project_id"} {
		assert.True(t, notifSubTestRequiresReplace(t, attrName, "a", "b"), "%s change must force replacement", attrName)
		assert.False(t, notifSubTestRequiresReplace(t, attrName, "a", "a"), "%s unchanged must not replace", attrName)
	}
}

// ── notification-006: channel_type accepts what the service accepts ───────────

func TestNotifSubFields_ChannelTypeValidator(t *testing.T) {
	for _, ok := range []string{"EmailHtml", "EmailPlaintext", "User", "Group"} {
		assert.True(t, notifSubTestValidates(t, "channel_type", ok), "%s is creatable", ok)
	}
	// The service answers each of these with NotificationSubscriptionChannelNotAllowedException.
	for _, bad := range []string{"Block", "Unsupported", "UserSystem", "MessageQueue", "ServiceBus", "ServiceHooks", "emailhtml", ""} {
		assert.False(t, notifSubTestValidates(t, "channel_type", bad), "%s must be rejected", bad)
	}
}

// ── notification-004: filter_criteria ─────────────────────────────────────────

func TestNotifSubFields_CriteriaValidator(t *testing.T) {
	assert.True(t, notifSubTestValidates(t, "filter_criteria", `{"clauses":[{"fieldName":"System.TeamProject","operator":"=","value":"x"}]}`))
	assert.True(t, notifSubTestValidates(t, "filter_criteria", `{}`))
	for _, bad := range []string{`not json`, `[]`, `{"clauses":[{"fieldNam":"x"}]}`, `{"clauses":[]} trailing`, `{"clauses":"x"}`} {
		assert.False(t, notifSubTestValidates(t, "filter_criteria", bad), "%q must be rejected", bad)
	}
}

func TestNotifSubFields_ExpandSendsCriteriaAndFlattenReadsItBack(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.FilterCriteria = types.StringValue(`{"clauses":[{"fieldName":"System.TeamProject","operator":"=","value":"x"},{"logicalOperator":"And","fieldName":"System.State","operator":"=","value":"Active"}]}`)

	params := expandNotificationSubscription(&model)
	require.NotNil(t, params.Filter.Criteria, "configured criteria must be sent")
	require.Len(t, *params.Filter.Criteria.Clauses, 2)
	assert.Equal(t, "System.State", *(*params.Filter.Criteria.Clauses)[1].FieldName)
	// every defaulted field is sent: a multi-clause criteria without indexes is refused by the service
	first, second := (*params.Filter.Criteria.Clauses)[0], (*params.Filter.Criteria.Clauses)[1]
	assert.Equal(t, 1, *first.Index)
	assert.Equal(t, 2, *second.Index)
	assert.Equal(t, "", *first.LogicalOperator)
	assert.Equal(t, "And", *second.LogicalOperator)
	require.NotNil(t, params.Filter.Criteria.Groups)
	assert.Empty(t, *params.Filter.Criteria.Groups)
	assert.Equal(t, 0, *params.Filter.Criteria.MaxGroupLevel)
	assert.NotNil(t, expandNotificationSubscriptionUpdate(&model).Filter.Criteria, "update sends criteria too")

	// the service's empty default clause is read back into state but is refused when sent again
	placeholder := notifSubTestPlannedModel()
	placeholder.FilterCriteria = types.StringValue(`{"clauses":[{"logicalOperator":"","fieldName":"","operator":"=","value":"","index":1}],"groups":[],"maxGroupLevel":0}`)
	assert.Nil(t, expandNotificationSubscriptionUpdate(&placeholder).Filter.Criteria, "the placeholder clause is not sent")

	unset := notifSubTestPlannedModel()
	assert.Nil(t, expandNotificationSubscription(&unset).Filter.Criteria, "unset criteria leaves the service default")

	// The service returns every defaulted field; the configured spelling must survive.
	idx1, idx2, zero := 1, 2, 0
	field1, field2, op, v1, v2, and, empty := "System.TeamProject", "System.State", "=", "x", "Active", "And", ""
	sub := notifSubTestAPISubscription("1")
	sub.Filter.Criteria = &notificationapi.ExpressionFilterModel{
		Clauses: &[]notificationapi.ExpressionFilterClause{
			{LogicalOperator: &empty, FieldName: &field1, Operator: &op, Value: &v1, Index: &idx1},
			{LogicalOperator: &and, FieldName: &field2, Operator: &op, Value: &v2, Index: &idx2},
		},
		Groups:        &[]notificationapi.ExpressionFilterGroup{},
		MaxGroupLevel: &zero,
	}
	configured := model.FilterCriteria.ValueString()
	flattenNotificationSubscription(sub, &model)
	assert.Equal(t, configured, model.FilterCriteria.ValueString(), "equivalent criteria keep the configured text")
}

func TestNotifSubFields_FlattenSurfacesCriteriaDrift(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.FilterCriteria = types.StringValue(`{"clauses":[{"fieldName":"System.TeamProject","operator":"=","value":"x"}]}`)

	field, op, other := "System.TeamProject", "=", "changed-outside-terraform"
	sub := notifSubTestAPISubscription("1")
	sub.Filter.Criteria = &notificationapi.ExpressionFilterModel{
		Clauses: &[]notificationapi.ExpressionFilterClause{{FieldName: &field, Operator: &op, Value: &other}},
	}
	flattenNotificationSubscription(sub, &model)
	assert.JSONEq(t,
		`{"clauses":[{"logicalOperator":"","fieldName":"System.TeamProject","operator":"=","value":"changed-outside-terraform","index":1}],"groups":[],"maxGroupLevel":0}`,
		model.FilterCriteria.ValueString(), "a changed value must replace the configured text so the diff shows")
}

func TestNotifSubFields_FlattenUnsetCriteriaTakesTheServiceDefault(t *testing.T) {
	model := notifSubTestPlannedModel()
	empty, op := "", "="
	idx := 1
	sub := notifSubTestAPISubscription("1")
	sub.Filter.Criteria = &notificationapi.ExpressionFilterModel{
		Clauses: &[]notificationapi.ExpressionFilterClause{{LogicalOperator: &empty, FieldName: &empty, Operator: &op, Value: &empty, Index: &idx}},
	}
	flattenNotificationSubscription(sub, &model)
	assert.False(t, model.FilterCriteria.IsUnknown(), "a computed value must be known after flatten")
	assert.Contains(t, model.FilterCriteria.ValueString(), `"operator":"="`)

	noCriteria := notifSubTestPlannedModel()
	flattenNotificationSubscription(notifSubTestAPISubscription("2"), &noCriteria)
	assert.True(t, noCriteria.FilterCriteria.IsNull(), "no criteria from the service is null, not unknown")
}

// ── notification-003 / -021: channel address and custom-address flag ──────────

func TestNotifSubFields_ExpandChannelSendsAddressOnlyWithCustomAddress(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.ChannelAddress = types.StringValue("someone@example.com")

	model.ChannelUseCustomAddress = types.BoolValue(true)
	channel := expandNotificationSubscription(&model).Channel
	require.NotNil(t, channel.Address)
	assert.Equal(t, "someone@example.com", *channel.Address)
	assert.True(t, *channel.UseCustomAddress)

	model.ChannelUseCustomAddress = types.BoolValue(false)
	channel = expandNotificationSubscriptionUpdate(&model).Channel
	assert.Nil(t, channel.Address, "the service discards an address while the custom address is off")
	assert.False(t, *channel.UseCustomAddress)

	unset := notifSubTestPlannedModel()
	channel = expandNotificationSubscription(&unset).Channel
	assert.Nil(t, channel.Address)
	assert.False(t, *channel.UseCustomAddress)
}

func TestNotifSubFields_FlattenChannelReadsAddressFromTheService(t *testing.T) {
	address := "Someone@Example.com"
	useCustom := true

	model := notifSubTestPlannedModel()
	model.ChannelAddress = types.StringValue("someone@example.com")
	sub := notifSubTestAPISubscription("1")
	sub.Channel.Address, sub.Channel.UseCustomAddress = &address, &useCustom
	flattenNotificationSubscription(sub, &model)
	assert.Equal(t, "someone@example.com", model.ChannelAddress.ValueString(), "case-only difference keeps the configured spelling")
	assert.True(t, model.ChannelUseCustomAddress.ValueBool())

	other := "other@example.com"
	sub.Channel.Address = &other
	flattenNotificationSubscription(sub, &model)
	assert.Equal(t, "other@example.com", model.ChannelAddress.ValueString(), "a different address is drift, not echoed")

	// The service drops the address while the custom address is off: the old echo hid that.
	dropped := notifSubTestPlannedModel()
	dropped.ChannelAddress = types.StringValue("someone@example.com")
	flattenNotificationSubscription(notifSubTestAPISubscription("2"), &dropped)
	assert.True(t, dropped.ChannelAddress.IsNull())
	assert.False(t, dropped.ChannelUseCustomAddress.ValueBool())
}

func TestNotifSubFields_PlanCouplesAddressAndCustomFlag(t *testing.T) {
	cfg := func(address types.String, custom types.Bool) *notificationSubscriptionModel {
		return &notificationSubscriptionModel{ChannelAddress: address, ChannelUseCustomAddress: custom}
	}
	withState := &notificationSubscriptionModel{ChannelAddress: types.StringValue("a@example.com"), ChannelUseCustomAddress: types.BoolValue(true)}

	// configured address implies the custom address
	assert.Equal(t, types.BoolValue(true), notifSubPlanUseCustomAddress(cfg(types.StringValue("a@example.com"), types.BoolNull()), types.BoolUnknown(), nil))
	// nothing configured on a create: off
	assert.Equal(t, types.BoolValue(false), notifSubPlanUseCustomAddress(cfg(types.StringNull(), types.BoolNull()), types.BoolUnknown(), nil))
	// nothing configured on an update: the state value stands
	assert.Equal(t, types.BoolValue(true), notifSubPlanUseCustomAddress(cfg(types.StringNull(), types.BoolNull()), types.BoolUnknown(), withState))
	// explicit value wins
	assert.Equal(t, types.BoolValue(false), notifSubPlanUseCustomAddress(cfg(types.StringNull(), types.BoolValue(false)), types.BoolUnknown(), withState))
	// address still unknown: undecided
	assert.True(t, notifSubPlanUseCustomAddress(cfg(types.StringUnknown(), types.BoolNull()), types.BoolUnknown(), nil).IsUnknown())

	// custom off: no address is planned
	assert.True(t, notifSubPlanAddress(cfg(types.StringNull(), types.BoolNull()), types.StringUnknown(), types.BoolValue(false), withState).IsNull())
	// custom on, address unconfigured: the state address stands
	assert.Equal(t, types.StringValue("a@example.com"), notifSubPlanAddress(cfg(types.StringNull(), types.BoolNull()), types.StringUnknown(), types.BoolValue(true), withState))
	// configured address is the plan
	assert.Equal(t, types.StringValue("b@example.com"), notifSubPlanAddress(cfg(types.StringValue("b@example.com"), types.BoolNull()), types.StringValue("b@example.com"), types.BoolValue(true), withState))
}

func TestNotifSubFields_ValidateConfigRejectsAddressWithoutCustomFlag(t *testing.T) {
	ctx := context.Background()
	r := notifSubTestResource(t, nil)
	validate := func(address types.String, custom types.Bool) bool {
		model := notifSubTestPlannedModel()
		model.ChannelAddress, model.ChannelUseCustomAddress = address, custom
		notifSubTestNullFilterConfig(&model)
		resp := &resource.ValidateConfigResponse{}
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: notifSubTestSchema(t), Raw: notifSubTestRaw(t, model)}}, resp)
		return !resp.Diagnostics.HasError()
	}
	assert.False(t, validate(types.StringValue("a@example.com"), types.BoolValue(false)))
	assert.True(t, validate(types.StringValue("a@example.com"), types.BoolValue(true)))
	assert.True(t, validate(types.StringValue("a@example.com"), types.BoolNull()))
	assert.True(t, validate(types.StringNull(), types.BoolValue(false)))
}

// ── notification-017: description ─────────────────────────────────────────────

func TestNotifSubFields_DescriptionRoundTrip(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.Description = types.StringValue("watch the board")
	assert.Equal(t, "watch the board", *expandNotificationSubscription(&model).Description)
	assert.Equal(t, "watch the board", *expandNotificationSubscriptionUpdate(&model).Description)

	unset := notifSubTestPlannedModel()
	assert.Nil(t, expandNotificationSubscription(&unset).Description)

	sub := notifSubTestAPISubscription("1")
	desc := "from the service"
	sub.Description = &desc
	flattenNotificationSubscription(sub, &unset)
	assert.Equal(t, "from the service", unset.Description.ValueString())

	absent := notifSubTestPlannedModel()
	flattenNotificationSubscription(notifSubTestAPISubscription("2"), &absent)
	assert.True(t, absent.Description.IsNull(), "an absent description is null, not unknown")
}

// ── notification-020: admin_settings ──────────────────────────────────────────

func notifSubTestAdminObject(block bool) types.Object {
	return types.ObjectValueMust(notifSubAdminSettingsAttrTypes(), map[string]attr.Value{notifSubAdminBlockUserOptOut: types.BoolValue(block)})
}

func TestNotifSubFields_AdminSettingsExpandAndFlatten(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.AdminSettings = notifSubTestAdminObject(true)
	update := expandNotificationSubscriptionUpdate(&model)
	require.NotNil(t, update.AdminSettings)
	assert.True(t, *update.AdminSettings.BlockUserOptOut)

	unset := notifSubTestPlannedModel()
	assert.Nil(t, expandNotificationSubscriptionUpdate(&unset).AdminSettings)

	block := true
	sub := notifSubTestAPISubscription("1")
	sub.AdminSettings = &notificationapi.SubscriptionAdminSettings{BlockUserOptOut: &block}
	flattenNotificationSubscription(sub, &unset)
	got, ok := notifSubAdminDesired(unset.AdminSettings)
	assert.True(t, ok)
	assert.True(t, got)

	user := notifSubTestPlannedModel()
	flattenNotificationSubscription(notifSubTestAPISubscription("2"), &user)
	assert.True(t, user.AdminSettings.IsNull(), "a user subscription has no admin settings")
}

func TestNotifSubFields_CreateAppliesAdminSettingsFromTheWriteResponses(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	// No GetSubscription expectation: a read after the write could be stale, so none may be issued.
	created := notifSubTestAPISubscription("100")
	off, on := false, true
	created.AdminSettings = &notificationapi.SubscriptionAdminSettings{BlockUserOptOut: &off}
	patched := notifSubTestAPISubscription("100")
	patched.AdminSettings = &notificationapi.SubscriptionAdminSettings{BlockUserOptOut: &on}

	mock.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(created, nil).Times(1)
	mock.EXPECT().UpdateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.UpdateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			require.Equal(t, "100", *args.SubscriptionId)
			require.True(t, *args.UpdateParameters.AdminSettings.BlockUserOptOut)
			return patched, nil
		},
	).Times(1)

	model := notifSubTestPlannedModel()
	model.AdminSettings = notifSubTestAdminObject(true)
	sch := notifSubTestSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	notifSubTestResource(t, mock).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "100", got.ID.ValueString())
	block, ok := notifSubAdminDesired(got.AdminSettings)
	assert.True(t, ok)
	assert.True(t, block)
	assert.False(t, got.Diagnostics.IsUnknown())
}

func TestNotifSubFields_CreateFailsWhenAdminSettingsAreIgnored(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	// A user subscription: the service answers without admin settings, before and after the update.
	mock.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(notifSubTestAPISubscription("101"), nil).Times(1)
	mock.EXPECT().UpdateSubscription(gomock.Any(), gomock.Any()).Return(notifSubTestAPISubscription("101"), nil).Times(1)

	model := notifSubTestPlannedModel()
	model.AdminSettings = notifSubTestAdminObject(true)
	sch := notifSubTestSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	notifSubTestResource(t, mock).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "admin_settings")
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "101", got.ID.ValueString(), "the created subscription stays in state so it is not orphaned")
}

// ── stale-read cases: state is built from the write's own response ────────────

func TestNotifSubFields_CreateStateComesFromTheCreateResponseNotARead(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	created := notifSubTestAPISubscription("200")
	desc := "created description"
	created.Description = &desc
	mock.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(created, nil).Times(1)
	// GetSubscription is deliberately not expected: it could return the pre-write state.

	model := notifSubTestPlannedModel()
	model.Description = types.StringValue(desc)
	sch := notifSubTestSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	notifSubTestResource(t, mock).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, desc, got.Description.ValueString())
	for name, v := range map[string]attr.Value{
		"id": got.ID, "status": got.Status, "filter_type": got.FilterType, "filter_criteria": got.FilterCriteria,
		"channel_address": got.ChannelAddress, "channel_use_custom_address": got.ChannelUseCustomAddress,
		"description": got.Description, "admin_settings": got.AdminSettings, "diagnostics": got.Diagnostics,
	} {
		assert.False(t, v.IsUnknown(), "%s must be known after create", name)
	}
}

func TestNotifSubFields_UpdateStateComesFromTheUpdateResponseNotARead(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	updated := notifSubTestAPISubscription("300")
	desc := "renamed"
	updated.Description = &desc
	mock.EXPECT().UpdateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.UpdateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			require.Equal(t, "300", *args.SubscriptionId)
			require.Equal(t, "renamed", *args.UpdateParameters.Description)
			return updated, nil
		},
	).Times(1)

	prior := notifSubTestPlannedModel()
	prior.ID = types.StringValue("300")
	prior.Description = types.StringValue("before")
	plan := prior
	plan.Description = types.StringValue("renamed")
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)
	plan.FilterType, plan.FilterCriteria, plan.Status = types.StringValue("Expression"), types.StringNull(), types.StringValue("enabled")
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
	assert.Equal(t, "renamed", got.Description.ValueString())
}

// ── notification-044..046, 174..181: diagnostics ──────────────────────────────

func TestNotifSubFields_DiagnosticsFlatten(t *testing.T) {
	enabled, disabled := true, false
	start := azuredevops.Time{Time: time.Date(2026, 12, 4, 7, 46, 41, 0, time.UTC)}
	end := azuredevops.Time{Time: time.Date(2026, 12, 5, 7, 46, 41, 0, time.UTC)}
	maxEntries, traced := 50, 7
	diagnostics := &notificationapi.SubscriptionDiagnostics{
		DeliveryResults:   &notificationapi.SubscriptionTracing{Enabled: &enabled, StartDate: &start, EndDate: &end, MaxTracedEntries: &maxEntries, TracedEntries: &traced},
		DeliveryTracing:   &notificationapi.SubscriptionTracing{Enabled: &disabled},
		EvaluationTracing: &notificationapi.SubscriptionTracing{Enabled: &enabled},
	}
	attrs := notifSubDiagnosticsFlatten(diagnostics).Attributes()
	assert.Equal(t, types.BoolValue(true), attrs["delivery_results_enabled"])
	assert.Equal(t, types.StringValue("2026-12-04T07:46:41Z"), attrs["delivery_results_start_date"])
	assert.Equal(t, types.StringValue("2026-12-05T07:46:41Z"), attrs["delivery_results_end_date"])
	assert.Equal(t, types.Int64Value(50), attrs["delivery_results_max_traced_entries"])
	assert.Equal(t, types.Int64Value(7), attrs["delivery_results_traced_entries"])
	assert.Equal(t, types.BoolValue(false), attrs["delivery_tracing_enabled"])
	assert.Equal(t, types.StringNull(), attrs["delivery_tracing_start_date"])
	assert.Equal(t, types.Int64Null(), attrs["delivery_tracing_traced_entries"])
	assert.Equal(t, types.BoolValue(true), attrs["evaluation_tracing_enabled"])
	assert.Len(t, attrs, len(notifSubDiagnosticsAttrTypes()), "every declared attribute is populated")
}

func TestNotifSubFields_DiagnosticsAbsentFromTheServiceIsKnownAndDisabled(t *testing.T) {
	for _, d := range []*notificationapi.SubscriptionDiagnostics{nil, {}} {
		obj := notifSubDiagnosticsFlatten(d)
		assert.False(t, obj.IsNull())
		assert.False(t, obj.IsUnknown())
		assert.Equal(t, types.BoolValue(false), obj.Attributes()["delivery_results_enabled"])
		assert.Equal(t, types.BoolValue(false), obj.Attributes()["delivery_tracing_enabled"])
		assert.Equal(t, types.BoolValue(false), obj.Attributes()["evaluation_tracing_enabled"])
		assert.Equal(t, types.StringNull(), obj.Attributes()["delivery_results_end_date"])
	}
}

func TestNotifSubFields_DiagnosticsSchemaMatchesFlatten(t *testing.T) {
	diagnostics, ok := notifSubTestSchema(t).Attributes["diagnostics"].(schema.SingleNestedAttribute)
	require.True(t, ok)
	assert.True(t, diagnostics.Computed)
	assert.False(t, diagnostics.Optional, "diagnostics are read-only here")
	assert.Equal(t, diagnostics.GetType().(types.ObjectType).AttrTypes, notifSubDiagnosticsAttrTypes())
}

// notifSubTestNullFilterConfig clears the filter attributes of a planned model, which is how a
// configuration that does not set them presents them to ValidateConfig.
func notifSubTestNullFilterConfig(model *notificationSubscriptionModel) {
	model.FilterType = types.StringNull()
	model.FilterCriteria = types.StringNull()
	model.FilterClause = types.ListNull(types.ObjectType{AttrTypes: notifSubClauseAttrTypes()})
	model.FilterGroup = types.ListNull(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()})
	model.FilterMaxGroupLevel = types.Int64Null()
	model.FilterInclusions = types.SetNull(types.StringType)
	model.FilterExclusions = types.SetNull(types.StringType)
	model.FilterArtifactID = types.StringNull()
	model.FilterArtifactType = types.StringNull()
	model.FilterArtifactURI = types.StringNull()
}
