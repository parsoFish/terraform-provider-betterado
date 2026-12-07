//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	deliveryPlanTestPlanID    = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	deliveryPlanTestProjectID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	deliveryPlanTestTeamID    = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

func deliveryPlanTestSchemaType(t *testing.T) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	var resp resource.SchemaResponse
	NewDeliveryPlanResource().Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp, resp.Schema.Type().TerraformType(ctx)
}

// deliveryPlanTestNewResource returns a resource over a mocked work client and
// makes the stale-read poll fast.
func deliveryPlanTestNewResource(t *testing.T) (*DeliveryPlanResource, *azdosdkmocks.MockWorkClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	interval, timeout := deliveryPlanPollInterval, deliveryPlanPollTimeout
	deliveryPlanPollInterval, deliveryPlanPollTimeout = time.Millisecond, 2*time.Second
	t.Cleanup(func() { deliveryPlanPollInterval, deliveryPlanPollTimeout = interval, timeout })

	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	coreClient := azdosdkmocks.NewMockCoreClient(ctrl)
	return &DeliveryPlanResource{client: &client.AggregatedClient{WorkClient: work, CoreClient: coreClient, Ctx: context.Background()}}, work, coreClient
}

func deliveryPlanTestNullModel() deliveryPlanModel {
	return deliveryPlanModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(),
		Description:         types.StringNull(),
		CardSettings:        types.ObjectNull(deliveryPlanCardSettingsAttrTypes),
		CreatedBy:           types.ObjectNull(deliveryPlanIdentityAttrTypes),
		CreatedDate:         types.StringNull(),
		ModifiedBy:          types.ObjectNull(deliveryPlanIdentityAttrTypes),
		ModifiedDate:        types.StringNull(),
		Revision:            types.Int64Null(),
		TeamBacklogMappings: types.ListNull(deliveryPlanTeamBacklogMappingObjectType),
		Criteria:            types.ListNull(deliveryPlanClauseObjectType),
		Markers:             types.ListNull(deliveryPlanMarkerObjectType),
		StyleSettings:       types.ListNull(deliveryPlanStyleRuleObjectType),
		TagStyleSettings:    types.ListNull(deliveryPlanTagRuleObjectType),
		Type:                types.StringNull(),
		UserPermissions:     types.StringNull(),
	}
}

// deliveryPlanTestCardSettingsUnknown is card_settings as planned when the user
// set only show_id: everything else is unknown (resolved by the apply).
func deliveryPlanTestCardSettings(t *testing.T, showID bool, format string) types.Object {
	t.Helper()
	m := deliveryPlanCardSettingsModel{
		CoreFields:              types.ListUnknown(deliveryPlanFieldInfoObjectType),
		AssignedToDisplayFormat: types.StringUnknown(),
		ShowAssignedTo:          types.BoolUnknown(),
		ShowChildRollup:         types.BoolUnknown(),
		ShowEmptyFields:         types.BoolUnknown(),
		ShowID:                  types.BoolValue(showID),
		ShowParent:              types.BoolUnknown(),
		ShowState:               types.BoolUnknown(),
		ShowTags:                types.BoolUnknown(),
	}
	if format != "" {
		m.AssignedToDisplayFormat = types.StringValue(format)
	}
	obj, diags := types.ObjectValueFrom(context.Background(), deliveryPlanCardSettingsAttrTypes, m)
	require.False(t, diags.HasError(), "%v", diags)
	return obj
}

func deliveryPlanTestMappings(t *testing.T) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), deliveryPlanTeamBacklogMappingObjectType, []deliveryPlanTeamBacklogMappingModel{
		{TeamID: types.StringValue(deliveryPlanTestTeamID.String()), CategoryReferenceName: types.StringValue("Microsoft.FeatureCategory")},
	})
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func deliveryPlanTestPlanModel(t *testing.T, name string, cardSettings types.Object) deliveryPlanModel {
	t.Helper()
	m := deliveryPlanTestNullModel()
	m.ID = types.StringUnknown()
	m.ProjectID = types.StringValue(deliveryPlanTestProjectID.String())
	m.Name = types.StringValue(name)
	m.CardSettings = cardSettings
	m.TeamBacklogMappings = deliveryPlanTestMappings(t)
	m.Description = types.StringUnknown()
	m.CreatedBy = types.ObjectUnknown(deliveryPlanIdentityAttrTypes)
	m.CreatedDate = types.StringUnknown()
	m.ModifiedBy = types.ObjectUnknown(deliveryPlanIdentityAttrTypes)
	m.ModifiedDate = types.StringUnknown()
	m.Revision = types.Int64Unknown()
	m.Criteria = types.ListUnknown(deliveryPlanClauseObjectType)
	m.Markers = types.ListUnknown(deliveryPlanMarkerObjectType)
	m.StyleSettings = types.ListUnknown(deliveryPlanStyleRuleObjectType)
	m.TagStyleSettings = types.ListUnknown(deliveryPlanTagRuleObjectType)
	m.Type = types.StringUnknown()
	m.UserPermissions = types.StringUnknown()
	return m
}

func deliveryPlanTestRaw(t *testing.T, m deliveryPlanModel) tftypes.Value {
	t.Helper()
	resp, typ := deliveryPlanTestSchemaType(t)
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func deliveryPlanTestNullRaw(t *testing.T) tftypes.Value {
	_, typ := deliveryPlanTestSchemaType(t)
	return tftypes.NewValue(typ, nil)
}

// deliveryPlanTestAPIFields is the card settings the service holds: it derives
// core_fields from the show_* flags.
func deliveryPlanTestAPIFields(showID bool, format azwork.IdentityDisplayFormat) *azwork.CardFieldSettings {
	core := []azwork.FieldInfo{{
		DisplayName: converter.String("Assigned To"), ReferenceName: converter.String("System.AssignedTo"),
		FieldType: deliveryPlanPtrTo(azwork.FieldTypeValues.String), IsIdentity: converter.Bool(true),
	}}
	if showID {
		core = append(core, azwork.FieldInfo{
			DisplayName: converter.String("ID"), ReferenceName: converter.String("System.Id"),
			FieldType: deliveryPlanPtrTo(azwork.FieldTypeValues.Integer), IsIdentity: converter.Bool(false),
		})
	}
	return &azwork.CardFieldSettings{
		AssignedToDisplayFormat: &format,
		CoreFields:              &core,
		ShowAssignedTo:          converter.Bool(true),
		ShowChildRollup:         converter.Bool(false),
		ShowEmptyFields:         converter.Bool(false),
		ShowId:                  converter.Bool(showID),
		ShowParent:              converter.Bool(false),
		ShowState:               converter.Bool(true),
		ShowTags:                converter.Bool(true),
	}
}

// deliveryPlanTestAPIPlan is a plan as the service returns it. The properties
// bag is decoded the way the SDK decodes it: as generic JSON.
func deliveryPlanTestAPIPlan(t *testing.T, name string, revision int, fields *azwork.CardFieldSettings, extra map[string]interface{}) *azwork.Plan {
	t.Helper()
	props := map[string]interface{}{}
	for k, v := range extra {
		props[k] = v
	}
	if fields != nil {
		fieldMap, err := deliveryPlanToMap(fields)
		require.NoError(t, err)
		props["cardSettings"] = map[string]interface{}{"fields": fieldMap}
	}
	mappings, err := deliveryPlanToMap(map[string]interface{}{"m": []azwork.TeamBacklogMapping{{
		TeamId: &deliveryPlanTestTeamID, CategoryReferenceName: converter.String("Microsoft.FeatureCategory"),
	}}})
	require.NoError(t, err)
	props["teamBacklogMappings"] = mappings["m"]
	return &azwork.Plan{
		Id:                 &deliveryPlanTestPlanID,
		Name:               converter.String(name),
		Description:        converter.String("kept"),
		Revision:           &revision,
		Properties:         props,
		CreatedByIdentity:  &webapi.IdentityRef{DisplayName: converter.String("Fabrikam Admin")},
		ModifiedByIdentity: &webapi.IdentityRef{DisplayName: converter.String("Fabrikam Admin")},
	}
}

func deliveryPlanTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("not found")}
}

func deliveryPlanTestStateModel(t *testing.T, raw tftypes.Value) deliveryPlanModel {
	t.Helper()
	resp, _ := deliveryPlanTestSchemaType(t)
	state := tfsdk.State{Schema: resp.Schema, Raw: raw}
	var m deliveryPlanModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

// ── Create ────────────────────────────────────────────────────────────────────

func TestDeliveryPlanResource_Create_WithoutCardSettingsSendsPropertiesAndTeams(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	ctx := context.Background()

	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.CreatePlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, deliveryPlanTestProjectID.String(), *args.Project)
			assert.Equal(t, "plan-a", *args.PostedPlan.Name)
			assert.Equal(t, azwork.PlanTypeValues.DeliveryTimelineView, *args.PostedPlan.Type)
			props, ok := args.PostedPlan.Properties.(map[string]interface{})
			require.True(t, ok, "properties must always be sent")
			assert.NotContains(t, props, "cardSettings", "no card settings were configured")
			assert.Contains(t, props, "teamBacklogMappings")
			return deliveryPlanTestAPIPlan(t, "plan-a", 1, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil), nil
		},
	)
	// No card settings configured: no follow-up update.

	resp, schemaType := deliveryPlanTestSchemaType(t)
	plan := deliveryPlanTestPlanModel(t, "plan-a", types.ObjectUnknown(deliveryPlanCardSettingsAttrTypes))
	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(schemaType, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: resp.Schema, Raw: deliveryPlanTestRaw(t, plan)}}, cResp)
	require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)

	got := deliveryPlanTestStateModel(t, cResp.State.Raw)
	assert.Equal(t, deliveryPlanTestPlanID.String(), got.ID.ValueString())
	assert.False(t, got.CardSettings.IsNull())
	var cs deliveryPlanCardSettingsModel
	require.False(t, got.CardSettings.As(ctx, &cs, deliveryPlanObjectAsOptions()).HasError())
	assert.True(t, cs.ShowState.ValueBool())
	assert.Equal(t, "avatarAndFullName", cs.AssignedToDisplayFormat.ValueString())
	assert.Len(t, cs.CoreFields.Elements(), 1)
	assert.Equal(t, "Fabrikam Admin", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
}

func TestDeliveryPlanResource_Create_CardSettingsAreWrittenByAnUpdateWithTheCreateRevision(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	ctx := context.Background()

	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).Return(
		deliveryPlanTestAPIPlan(t, "plan-a", 1, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil), nil,
	)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdatePlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, deliveryPlanTestPlanID.String(), *args.Id)
			assert.Equal(t, 1, *args.UpdatedPlan.Revision, "the update carries the revision the create returned")
			assert.Equal(t, "kept", *args.UpdatedPlan.Description)
			fields := args.UpdatedPlan.Properties.(map[string]interface{})["cardSettings"].(map[string]interface{})["fields"].(map[string]interface{})
			assert.Equal(t, true, fields["showId"])
			assert.Equal(t, "fullName", fields["assignedToDisplayFormat"])
			assert.NotContains(t, fields, "additionalFields", "unknown settings are not overwritten")
			return deliveryPlanTestAPIPlan(t, "plan-a", 2, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), nil), nil
		},
	)

	resp, schemaType := deliveryPlanTestSchemaType(t)
	plan := deliveryPlanTestPlanModel(t, "plan-a", deliveryPlanTestCardSettings(t, true, "fullName"))
	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(schemaType, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: resp.Schema, Raw: deliveryPlanTestRaw(t, plan)}}, cResp)
	require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)

	got := deliveryPlanTestStateModel(t, cResp.State.Raw)
	var cs deliveryPlanCardSettingsModel
	require.False(t, got.CardSettings.As(ctx, &cs, deliveryPlanObjectAsOptions()).HasError())
	assert.True(t, cs.ShowID.ValueBool())
	assert.Equal(t, "fullName", cs.AssignedToDisplayFormat.ValueString())
	assert.Len(t, cs.CoreFields.Elements(), 2, "core_fields is whatever the service derived")
}

// A write response that does not yet show the written settings (the service is
// eventually consistent) must not become state: the read is polled until it does.
func TestDeliveryPlanResource_Create_StaleWriteResponseIsPolledUntilItShowsTheSettings(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	ctx := context.Background()

	stale := deliveryPlanTestAPIPlan(t, "plan-a", 1, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil)
	fresh := deliveryPlanTestAPIPlan(t, "plan-a", 2, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), nil)
	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).Return(stale, nil)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).Return(stale, nil) // the update response still shows the old settings
	gomock.InOrder(
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(stale, nil),
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	resp, schemaType := deliveryPlanTestSchemaType(t)
	plan := deliveryPlanTestPlanModel(t, "plan-a", deliveryPlanTestCardSettings(t, true, "fullName"))
	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(schemaType, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: resp.Schema, Raw: deliveryPlanTestRaw(t, plan)}}, cResp)
	require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)

	got := deliveryPlanTestStateModel(t, cResp.State.Raw)
	var cs deliveryPlanCardSettingsModel
	require.False(t, got.CardSettings.As(ctx, &cs, deliveryPlanObjectAsOptions()).HasError())
	assert.True(t, cs.ShowID.ValueBool(), "state shows the settled plan, not the stale response")
}

func TestDeliveryPlanResource_Create_NeverSettlingRecordsThePlanAndReportsATimeout(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	deliveryPlanPollTimeout = 20 * time.Millisecond
	ctx := context.Background()

	stale := deliveryPlanTestAPIPlan(t, "plan-a", 1, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil)
	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).Return(stale, nil)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).Return(stale, nil)
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(stale, nil).AnyTimes()

	resp, schemaType := deliveryPlanTestSchemaType(t)
	plan := deliveryPlanTestPlanModel(t, "plan-a", deliveryPlanTestCardSettings(t, true, "fullName"))
	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(schemaType, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: resp.Schema, Raw: deliveryPlanTestRaw(t, plan)}}, cResp)

	require.True(t, cResp.Diagnostics.HasError())
	assert.Contains(t, cResp.Diagnostics.Errors()[0].Detail(), "did not show the written settings")
	assert.Equal(t, deliveryPlanTestPlanID.String(), deliveryPlanTestStateModel(t, cResp.State.Raw).ID.ValueString(),
		"the plan exists, so it is recorded (tainted) rather than leaked")
}

func TestDeliveryPlanResource_Create_APIErrorIsReported(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, schemaType := deliveryPlanTestSchemaType(t)
	plan := deliveryPlanTestPlanModel(t, "plan-a", types.ObjectUnknown(deliveryPlanCardSettingsAttrTypes))
	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(schemaType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: resp.Schema, Raw: deliveryPlanTestRaw(t, plan)}}, cResp)

	require.True(t, cResp.Diagnostics.HasError())
	assert.Contains(t, cResp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.True(t, cResp.State.Raw.IsNull(), "nothing is recorded when the plan was not created")
}

// ── Read ──────────────────────────────────────────────────────────────────────

func deliveryPlanTestPriorState(t *testing.T) tftypes.Value {
	t.Helper()
	m := deliveryPlanTestNullModel()
	m.ID = types.StringValue(deliveryPlanTestPlanID.String())
	m.ProjectID = types.StringValue(deliveryPlanTestProjectID.String())
	m.Name = types.StringValue("old")
	return deliveryPlanTestRaw(t, m)
}

func deliveryPlanTestRead(t *testing.T, r *DeliveryPlanResource) *resource.ReadResponse {
	t.Helper()
	resp, _ := deliveryPlanTestSchemaType(t)
	prior := tfsdk.State{Schema: resp.Schema, Raw: deliveryPlanTestPriorState(t)}
	rResp := &resource.ReadResponse{State: tfsdk.State{Schema: resp.Schema, Raw: prior.Raw}}
	r.Read(context.Background(), resource.ReadRequest{State: prior}, rResp)
	return rResp
}

func TestDeliveryPlanResource_Read_FlattensThePlan(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(
		deliveryPlanTestAPIPlan(t, "new", 3, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), nil), nil,
	)

	rResp := deliveryPlanTestRead(t, r)
	require.False(t, rResp.Diagnostics.HasError(), "%v", rResp.Diagnostics)
	got := deliveryPlanTestStateModel(t, rResp.State.Raw)
	assert.Equal(t, "new", got.Name.ValueString())
	assert.Len(t, got.TeamBacklogMappings.Elements(), 1)
}

func TestDeliveryPlanResource_Read_NotFoundRemovesTheResource(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(nil, deliveryPlanTestNotFound())

	rResp := deliveryPlanTestRead(t, r)
	require.False(t, rResp.Diagnostics.HasError(), "%v", rResp.Diagnostics)
	assert.True(t, rResp.State.Raw.IsNull())
}

func TestDeliveryPlanResource_Read_EmptyBodyRemovesTheResource(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(&azwork.Plan{}, nil)

	rResp := deliveryPlanTestRead(t, r)
	require.False(t, rResp.Diagnostics.HasError(), "%v", rResp.Diagnostics)
	assert.True(t, rResp.State.Raw.IsNull())
}

func TestDeliveryPlanResource_Read_OtherErrorsAreNotTreatedAsGone(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{
		StatusCode: converter.Int(http.StatusForbidden), Message: converter.String("forbidden"),
	})

	rResp := deliveryPlanTestRead(t, r)
	require.True(t, rResp.Diagnostics.HasError())
	assert.False(t, rResp.State.Raw.IsNull(), "the resource stays in state")
}

// ── Update ────────────────────────────────────────────────────────────────────

func deliveryPlanTestUpdate(t *testing.T, r *DeliveryPlanResource, plan deliveryPlanModel) *resource.UpdateResponse {
	t.Helper()
	resp, _ := deliveryPlanTestSchemaType(t)
	prior := tfsdk.State{Schema: resp.Schema, Raw: deliveryPlanTestPriorState(t)}
	uResp := &resource.UpdateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: prior.Raw}}
	plan.ID = types.StringValue(deliveryPlanTestPlanID.String())
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: resp.Schema, Raw: deliveryPlanTestRaw(t, plan)},
		State: prior,
	}, uResp)
	return uResp
}

func TestDeliveryPlanResource_Update_CarriesRevisionAndKeepsUnmanagedProperties(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	ctx := context.Background()

	unmanaged := map[string]interface{}{
		"tagStyleSettings": []interface{}{map[string]interface{}{"name": "Tag rule"}},
		"futureProperty":   map[string]interface{}{"label": "Release"},
	}
	current := deliveryPlanTestAPIPlan(t, "old", 7, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), unmanaged)
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(current, nil)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdatePlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, 7, *args.UpdatedPlan.Revision, "optimistic concurrency needs the server's revision")
			assert.Equal(t, "renamed", *args.UpdatedPlan.Name)
			assert.Equal(t, "kept", *args.UpdatedPlan.Description)
			props := args.UpdatedPlan.Properties.(map[string]interface{})
			assert.Equal(t, unmanaged["tagStyleSettings"], props["tagStyleSettings"], "tag style settings are not managed here and must survive")
			assert.Equal(t, unmanaged["futureProperty"], props["futureProperty"], "an unknown property must survive")
			fields := props["cardSettings"].(map[string]interface{})["fields"].(map[string]interface{})
			assert.Equal(t, true, fields["showId"])
			assert.Contains(t, fields, "coreFields", "the server's own core fields are carried, not invented")
			return deliveryPlanTestAPIPlan(t, "renamed", 8, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), unmanaged), nil
		},
	)

	plan := deliveryPlanTestPlanModel(t, "renamed", deliveryPlanTestCardSettings(t, true, "fullName"))
	uResp := deliveryPlanTestUpdate(t, r, plan)
	require.False(t, uResp.Diagnostics.HasError(), "%v", uResp.Diagnostics)

	got := deliveryPlanTestStateModel(t, uResp.State.Raw)
	assert.Equal(t, "renamed", got.Name.ValueString())
	var cs deliveryPlanCardSettingsModel
	require.False(t, got.CardSettings.As(ctx, &cs, deliveryPlanObjectAsOptions()).HasError())
	assert.True(t, cs.ShowID.ValueBool())
}

// A rename whose write response still shows the old name must not become state:
// it passed a builder and a reviewer once and failed the live gate.
func TestDeliveryPlanResource_Update_StaleRenameIsPolledUntilTheNameShows(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)

	current := deliveryPlanTestAPIPlan(t, "old", 7, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil)
	stale := deliveryPlanTestAPIPlan(t, "old", 8, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), nil)
	fresh := deliveryPlanTestAPIPlan(t, "renamed", 8, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), nil)
	gomock.InOrder(
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(current, nil), // the read before the update
		work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).Return(stale, nil),
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(stale, nil),
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	plan := deliveryPlanTestPlanModel(t, "renamed", deliveryPlanTestCardSettings(t, true, "fullName"))
	uResp := deliveryPlanTestUpdate(t, r, plan)
	require.False(t, uResp.Diagnostics.HasError(), "%v", uResp.Diagnostics)
	assert.Equal(t, "renamed", deliveryPlanTestStateModel(t, uResp.State.Raw).Name.ValueString())
}

func TestDeliveryPlanResource_Update_ErrorsAreReported(t *testing.T) {
	t.Run("read before update fails", func(t *testing.T) {
		r, work, _ := deliveryPlanTestNewResource(t)
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(nil, errors.New("read boom"))
		uResp := deliveryPlanTestUpdate(t, r, deliveryPlanTestPlanModel(t, "x", deliveryPlanTestCardSettings(t, true, "")))
		require.True(t, uResp.Diagnostics.HasError())
		assert.Contains(t, uResp.Diagnostics.Errors()[0].Detail(), "read boom")
	})
	t.Run("plan vanished before update", func(t *testing.T) {
		r, work, _ := deliveryPlanTestNewResource(t)
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(&azwork.Plan{}, nil)
		uResp := deliveryPlanTestUpdate(t, r, deliveryPlanTestPlanModel(t, "x", deliveryPlanTestCardSettings(t, true, "")))
		require.True(t, uResp.Diagnostics.HasError())
		assert.Contains(t, uResp.Diagnostics.Errors()[0].Detail(), "no longer exists")
	})
	t.Run("put fails", func(t *testing.T) {
		r, work, _ := deliveryPlanTestNewResource(t)
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(deliveryPlanTestAPIPlan(t, "old", 1, nil, nil), nil)
		work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).Return(nil, errors.New("put boom"))
		uResp := deliveryPlanTestUpdate(t, r, deliveryPlanTestPlanModel(t, "x", deliveryPlanTestCardSettings(t, true, "")))
		require.True(t, uResp.Diagnostics.HasError())
		assert.Contains(t, uResp.Diagnostics.Errors()[0].Detail(), "put boom")
	})
}

// ── Delete ────────────────────────────────────────────────────────────────────

func TestDeliveryPlanResource_Delete(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{"deleted", nil, false},
		{"already gone", deliveryPlanTestNotFound(), false},
		{"other error", errors.New("delete boom"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, work, _ := deliveryPlanTestNewResource(t)
			work.EXPECT().DeletePlan(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args azwork.DeletePlanArgs) error {
					assert.Equal(t, deliveryPlanTestProjectID.String(), *args.Project)
					assert.Equal(t, deliveryPlanTestPlanID.String(), *args.Id)
					return tc.err
				},
			)
			resp, _ := deliveryPlanTestSchemaType(t)
			dResp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: resp.Schema, Raw: deliveryPlanTestPriorState(t)}}, dResp)
			assert.Equal(t, tc.wantErr, dResp.Diagnostics.HasError(), "%v", dResp.Diagnostics)
		})
	}
}

// ── Import ────────────────────────────────────────────────────────────────────

func TestDeliveryPlanResource_ImportState(t *testing.T) {
	resp, schemaType := deliveryPlanTestSchemaType(t)
	planID := deliveryPlanTestPlanID.String()
	projectID := deliveryPlanTestProjectID.String()

	run := func(t *testing.T, r *DeliveryPlanResource, id string) *resource.ImportStateResponse {
		iResp := &resource.ImportStateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(schemaType, nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, iResp)
		return iResp
	}

	t.Run("project ID and plan ID", func(t *testing.T) {
		r, _, _ := deliveryPlanTestNewResource(t) // no core lookup is expected
		iResp := run(t, r, projectID+"/"+planID)
		require.False(t, iResp.Diagnostics.HasError(), "%v", iResp.Diagnostics)
		got := deliveryPlanTestStateModel(t, iResp.State.Raw)
		assert.Equal(t, projectID, got.ProjectID.ValueString())
		assert.Equal(t, planID, got.ID.ValueString())
	})

	t.Run("project name is resolved to its ID", func(t *testing.T) {
		r, _, coreClient := deliveryPlanTestNewResource(t)
		coreClient.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
				assert.Equal(t, "Contoso Web", *args.ProjectId)
				return &core.TeamProject{Id: &deliveryPlanTestProjectID}, nil
			},
		)
		iResp := run(t, r, "Contoso Web/"+planID)
		require.False(t, iResp.Diagnostics.HasError(), "%v", iResp.Diagnostics)
		assert.Equal(t, projectID, deliveryPlanTestStateModel(t, iResp.State.Raw).ProjectID.ValueString())
	})

	t.Run("project lookup failure", func(t *testing.T) {
		r, _, coreClient := deliveryPlanTestNewResource(t)
		coreClient.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("lookup boom"))
		iResp := run(t, r, "AdventureWorks/"+planID)
		require.True(t, iResp.Diagnostics.HasError())
		assert.Contains(t, iResp.Diagnostics.Errors()[0].Detail(), "lookup boom")
	})

	for _, bad := range []string{"", planID, projectID + "/", "/" + planID, projectID + "/not-a-uuid", projectID + "/" + planID + "/x"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			r, _, _ := deliveryPlanTestNewResource(t)
			iResp := run(t, r, bad)
			assert.True(t, iResp.Diagnostics.HasError())
		})
	}
}

func deliveryPlanPtrTo[T any](v T) *T { return &v }
