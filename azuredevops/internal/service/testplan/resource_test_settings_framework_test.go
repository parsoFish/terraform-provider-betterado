//go:build all || resource_test_settings

package testplan

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const testSettingsTestProject = "33333333-3333-3333-3333-333333333333"

// testSettingsFake is a scripted testsettings.Client: reads answer the next reading of
// the script (errors included; the last one repeats).
type testSettingsFake struct {
	createdID int
	createErr error
	deleteErr error
	reads     []testSettingsReading
	reading   int
	created   []*test.TestSettings
	deleted   []int
}

type testSettingsReading struct {
	settings *test.TestSettings
	err      error
}

func (f *testSettingsFake) CreateTestSettings(_ context.Context, _ string, s *test.TestSettings) (int, error) {
	f.created = append(f.created, s)
	return f.createdID, f.createErr
}

func (f *testSettingsFake) GetTestSettingsByID(context.Context, string, int) (*test.TestSettings, error) {
	i := f.reading
	if i >= len(f.reads) {
		i = len(f.reads) - 1
	}
	f.reading++
	return f.reads[i].settings, f.reads[i].err
}

func (f *testSettingsFake) DeleteTestSettings(_ context.Context, _ string, id int) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func testSettingsTestResource(f *testSettingsFake) *TestSettingsResource {
	return &TestSettingsResource{client: &client.AggregatedClient{TestSettingsClient: f, Ctx: context.Background()}}
}

func testSettingsTestResourceWithProject(t *testing.T, f *testSettingsFake) (*TestSettingsResource, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	core := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &TestSettingsResource{client: &client.AggregatedClient{TestSettingsClient: f, CoreClient: core, Ctx: context.Background()}}, core
}

func testSettingsFastVisible(t *testing.T) {
	t.Helper()
	timeout, interval := testSettingsVisibleTimeout, testSettingsVisibleInterval
	testSettingsVisibleTimeout, testSettingsVisibleInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { testSettingsVisibleTimeout, testSettingsVisibleInterval = timeout, interval })
}

func testSettingsNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func testSettingsServed() *test.TestSettings {
	return &test.TestSettings{
		TestSettingsId:      converter.Int(214),
		TestSettingsName:    converter.String("Fabrikam run"),
		TestSettingsContent: converter.String("<TestSettings/>"),
		Description:         converter.String("for Fabrikam"),
		IsPublic:            converter.Bool(true),
		MachineRoles:        converter.String("<roles />"),
	}
}

func testSettingsOpenPlan() testSettingsModel {
	return testSettingsModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(testSettingsTestProject),
		Name:                types.StringValue("Fabrikam run"),
		Description:         types.StringUnknown(),
		TestSettingsContent: types.StringValue("<TestSettings/>"),
		IsPublic:            types.BoolUnknown(),
		MachineRoles:        types.StringUnknown(),
		AreaPath:            types.StringUnknown(),
	}
}

func testSettingsRawState(t *testing.T, r *TestSettingsResource, m testSettingsModel) tfsdk.State {
	t.Helper()
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state
}

func TestUnitTestSettings_SchemaShape(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	attrs := resp.Schema.Attributes

	for _, name := range []string{"project_id", "name", "test_settings_content"} {
		assert.True(t, attrs[name].IsRequired(), name)
	}
	for _, name := range []string{"description", "is_public", "machine_roles"} {
		assert.True(t, attrs[name].IsOptional() && attrs[name].IsComputed(), name)
	}
	assert.True(t, attrs["area_path"].IsOptional() && attrs["area_path"].IsComputed())
}

func TestUnitTestSettings_Create_SendsTheConfiguredValuesAndReadsBack(t *testing.T) {
	fake := &testSettingsFake{createdID: 214, reads: []testSettingsReading{{settings: testSettingsServed()}}}
	r := testSettingsTestResource(fake)
	state := testSettingsRawState(t, r, testSettingsOpenPlan())
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}

	model := testSettingsOpenPlan()
	model.IsPublic = types.BoolValue(true)
	model.AreaPath = types.StringValue("Fabrikam")
	require.False(t, plan.Set(context.Background(), &model).HasError())

	resp := resource.CreateResponse{State: tfsdk.State{Schema: state.Schema, Raw: tftypes.NewValue(state.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.created, 1)
	sent := fake.created[0]
	assert.Equal(t, "Fabrikam run", *sent.TestSettingsName)
	assert.Equal(t, "<TestSettings/>", *sent.TestSettingsContent)
	assert.True(t, *sent.IsPublic)
	assert.Equal(t, "Fabrikam", *sent.AreaPath)
	assert.Nil(t, sent.Description, "an open value is not sent")
	assert.Nil(t, sent.MachineRoles)

	var got testSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "214", got.ID.ValueString())
	assert.Equal(t, "for Fabrikam", got.Description.ValueString(), "an open value comes from the service")
	assert.Equal(t, "<roles />", got.MachineRoles.ValueString())
	assert.Equal(t, "Fabrikam", got.AreaPath.ValueString(), "the area path is kept as configured")
}

// The service can answer 404 for settings it has just created: Create waits.
func TestUnitTestSettings_Create_WaitsUntilTheSettingsAreVisible(t *testing.T) {
	testSettingsFastVisible(t)
	fake := &testSettingsFake{createdID: 214, reads: []testSettingsReading{
		{err: testSettingsNotFound()}, {err: testSettingsNotFound()}, {settings: testSettingsServed()},
	}}
	got, err := testSettingsTestResource(fake).waitVisible(context.Background(), testSettingsTestProject, 214)
	require.NoError(t, err)
	assert.Equal(t, 214, *got.TestSettingsId)
	assert.Equal(t, 3, fake.reading)
}

func TestUnitTestSettings_WaitVisibleTimesOutAndReturnsOtherErrorsAtOnce(t *testing.T) {
	testSettingsFastVisible(t)
	_, err := testSettingsTestResource(&testSettingsFake{reads: []testSettingsReading{{err: testSettingsNotFound()}}}).
		waitVisible(context.Background(), testSettingsTestProject, 214)
	require.Error(t, err)

	fake := &testSettingsFake{reads: []testSettingsReading{{err: errors.New("boom")}, {settings: testSettingsServed()}}}
	_, err = testSettingsTestResource(fake).waitVisible(context.Background(), testSettingsTestProject, 214)
	require.Error(t, err)
	assert.Equal(t, 1, fake.reading, "a non-404 error is not retried")
}

func TestUnitTestSettings_Create_FailsWhenTheServiceRefusesTheCreate(t *testing.T) {
	fake := &testSettingsFake{createErr: errors.New("refused")}
	r := testSettingsTestResource(fake)
	model := testSettingsOpenPlan()
	model.AreaPath = types.StringValue("Fabrikam")
	req, resp := testSettingsCreateRequest(t, r, model)
	r.Create(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "nothing was created: nothing is tracked")
}

func TestUnitTestSettings_ReadRemovesAGoneResourceAndReturnsOtherErrors(t *testing.T) {
	model := testSettingsOpenPlan()
	model.ID = types.StringValue("214")
	model.Description, model.IsPublic, model.MachineRoles = types.StringValue(""), types.BoolValue(true), types.StringValue("")
	for _, c := range []struct {
		err     error
		removed bool
	}{{testSettingsNotFound(), true}, {errors.New("boom"), false}} {
		r := testSettingsTestResource(&testSettingsFake{reads: []testSettingsReading{{err: c.err}}})
		state := testSettingsRawState(t, r, model)
		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
		assert.Equal(t, c.removed, resp.State.Raw.IsNull())
		assert.Equal(t, !c.removed, resp.Diagnostics.HasError())
	}
}

func TestUnitTestSettings_ReadKeepsTheAreaPath(t *testing.T) {
	model := testSettingsOpenPlan()
	model.ID = types.StringValue("214")
	model.AreaPath = types.StringValue("Fabrikam")
	model.Description, model.IsPublic, model.MachineRoles = types.StringValue(""), types.BoolValue(true), types.StringValue("")
	r := testSettingsTestResource(&testSettingsFake{reads: []testSettingsReading{{settings: testSettingsServed()}}})
	state := testSettingsRawState(t, r, model)
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Fabrikam", got.AreaPath.ValueString())
	assert.Equal(t, "for Fabrikam", got.Description.ValueString())
}

func TestUnitTestSettings_DeleteRemovesByIdAndIgnoresAGoneObject(t *testing.T) {
	model := testSettingsOpenPlan()
	model.ID = types.StringValue("214")
	model.Description, model.IsPublic, model.MachineRoles = types.StringValue(""), types.BoolValue(true), types.StringValue("")

	for _, c := range []struct {
		err      error
		hasError bool
	}{{nil, false}, {testSettingsNotFound(), false}, {errors.New("refused"), true}} {
		fake := &testSettingsFake{deleteErr: c.err}
		r := testSettingsTestResource(fake)
		resp := resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: testSettingsRawState(t, r, model)}, &resp)
		assert.Equal(t, []int{214}, fake.deleted)
		assert.Equal(t, c.hasError, resp.Diagnostics.HasError())
	}
}

func TestUnitTestSettings_ImportStateTakesProjectAndId(t *testing.T) {
	r := testSettingsTestResource(&testSettingsFake{reads: []testSettingsReading{{settings: testSettingsServed()}}})
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	empty := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}

	resp := resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testSettingsTestProject + "/214"}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "214", got.ID.ValueString())
	assert.Equal(t, testSettingsTestProject, got.ProjectID.ValueString())
	assert.Equal(t, "Fabrikam run", got.Name.ValueString())
	assert.True(t, got.AreaPath.IsNull())

	for _, bad := range []string{"", "214", testSettingsTestProject + "/", testSettingsTestProject + "/abc", "/214"} {
		resp := resource.ImportStateResponse{State: empty}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q", bad)
	}
}

func TestUnitTestSettings_DataSourceReadsByIdAndReturnsErrors(t *testing.T) {
	for _, c := range []struct {
		reading  testSettingsReading
		hasError bool
	}{{testSettingsReading{settings: testSettingsServed()}, false}, {testSettingsReading{err: testSettingsNotFound()}, true}} {
		d := &TestSettingsDataSource{client: &client.AggregatedClient{TestSettingsClient: &testSettingsFake{reads: []testSettingsReading{c.reading}}, Ctx: context.Background()}}
		var schemaResp datasource.SchemaResponse
		d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
		require.False(t, schemaResp.Diagnostics.HasError())
		objType := schemaResp.Schema.Type().TerraformType(context.Background())
		values := map[string]tftypes.Value{}
		for name, attrType := range objType.(tftypes.Object).AttributeTypes {
			values[name] = tftypes.NewValue(attrType, nil)
		}
		values["project_id"] = tftypes.NewValue(tftypes.String, testSettingsTestProject)
		values["test_settings_id"] = tftypes.NewValue(tftypes.String, "214")
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
		d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}, &resp)
		require.Equal(t, c.hasError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		if c.hasError {
			continue
		}
		var got testSettingsDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "214", got.ID.ValueString())
		assert.Equal(t, "Fabrikam run", got.Name.ValueString())
		assert.Equal(t, "<TestSettings/>", got.TestSettingsContent.ValueString())
		assert.True(t, got.IsPublic.ValueBool())
		assert.Equal(t, "for Fabrikam", got.Description.ValueString())
	}
}

func testSettingsCreateRequest(t *testing.T, r *TestSettingsResource, m testSettingsModel) (resource.CreateRequest, *resource.CreateResponse) {
	t.Helper()
	state := testSettingsRawState(t, r, testSettingsOpenPlan())
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	empty := tfsdk.State{Schema: state.Schema, Raw: tftypes.NewValue(state.Schema.Type().TerraformType(context.Background()), nil)}
	return resource.CreateRequest{Plan: plan}, &resource.CreateResponse{State: empty}
}

// The service refuses test settings without an area path: when the configuration leaves
// it out, Create uses the project's root area, which carries the project's name.
func TestUnitTestSettings_Create_DefaultsTheAreaPathToTheProjectRoot(t *testing.T) {
	fake := &testSettingsFake{createdID: 214, reads: []testSettingsReading{{settings: testSettingsServed()}}}
	r, coreMock := testSettingsTestResourceWithProject(t, fake)
	coreMock.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(&core.TeamProject{Name: converter.String("Fabrikam")}, nil)

	req, resp := testSettingsCreateRequest(t, r, testSettingsOpenPlan())
	r.Create(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.created, 1)
	assert.Equal(t, "Fabrikam", *fake.created[0].AreaPath)
	var got testSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Fabrikam", got.AreaPath.ValueString())
}

func TestUnitTestSettings_Create_FailsWhenTheRootAreaCannotBeResolved(t *testing.T) {
	fake := &testSettingsFake{}
	r, coreMock := testSettingsTestResourceWithProject(t, fake)
	coreMock.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	req, resp := testSettingsCreateRequest(t, r, testSettingsOpenPlan())
	r.Create(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, fake.created, "nothing is sent without an area path")
}

func TestUnitTestSettings_AreaPathReplacesOnlyWhenConfiguredAndChanged(t *testing.T) {
	cases := []struct {
		name                  string
		state, config, plan   types.String
		wantReplacementNeeded bool
	}{
		{"unchanged", types.StringValue("A"), types.StringValue("A"), types.StringValue("A"), false},
		{"changed", types.StringValue("A"), types.StringValue("B"), types.StringValue("B"), true},
		{"left open", types.StringValue("A"), types.StringNull(), types.StringValue("A"), false},
		{"adopted after an import", types.StringNull(), types.StringValue("A"), types.StringValue("A"), false},
	}
	for _, c := range cases {
		resp := &stringplanmodifier.RequiresReplaceIfFuncResponse{}
		testSettingsAreaPathChanged(context.Background(), planmodifier.StringRequest{StateValue: c.state, ConfigValue: c.config, PlanValue: c.plan}, resp)
		assert.Equal(t, c.wantReplacementNeeded, resp.RequiresReplace, c.name)
	}
}

func TestUnitTestSettings_AreaPathStaysNullAfterAnImportWhileTheConfigLeavesItOpen(t *testing.T) {
	var schemaResp resource.SchemaResponse
	NewTestSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	attr, ok := schemaResp.Schema.Attributes["area_path"].(resourceschema.StringAttribute)
	require.True(t, ok)

	r := testSettingsTestResource(&testSettingsFake{})
	state := testSettingsRawState(t, r, testSettingsModel{
		ID: types.StringValue("214"), ProjectID: types.StringValue(testSettingsTestProject), Name: types.StringValue("n"),
		Description: types.StringValue(""), TestSettingsContent: types.StringValue("c"), IsPublic: types.BoolValue(true),
		MachineRoles: types.StringValue(""), AreaPath: types.StringNull(),
	})
	for _, m := range attr.PlanModifiers {
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		m.PlanModifyString(context.Background(), planmodifier.StringRequest{State: state, StateValue: types.StringNull(), ConfigValue: types.StringNull(), PlanValue: types.StringUnknown()}, resp)
		if _, keep := m.(testSettingsAreaPathKeepState); keep {
			assert.True(t, resp.PlanValue.IsNull(), "no perpetual 'known after apply' after an import")
		}
	}
}

func TestUnitTestSettings_UpdateAdoptsTheAreaPathAndKeepsTheRest(t *testing.T) {
	r := testSettingsTestResource(&testSettingsFake{})
	stateModel := testSettingsModel{
		ID: types.StringValue("214"), ProjectID: types.StringValue(testSettingsTestProject), Name: types.StringValue("Fabrikam run"),
		Description: types.StringValue("d"), TestSettingsContent: types.StringValue("<TestSettings/>"), IsPublic: types.BoolValue(true),
		MachineRoles: types.StringValue("<roles />"), AreaPath: types.StringNull(),
	}
	planModel := stateModel
	planModel.AreaPath = types.StringValue("Fabrikam")
	planModel.ID = types.StringUnknown()
	state := testSettingsRawState(t, r, stateModel)
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}
	require.False(t, plan.Set(context.Background(), &planModel).HasError())

	resp := resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "214", got.ID.ValueString())
	assert.Equal(t, "Fabrikam", got.AreaPath.ValueString())
	assert.Equal(t, "d", got.Description.ValueString())
}

func TestUnitTestSettings_FlattenReadsAnOmittedPublicFlagAsPrivate(t *testing.T) {
	served := testSettingsServed()
	served.IsPublic = nil
	model := testSettingsOpenPlan()
	testSettingsFlatten(served, &model)
	assert.False(t, model.IsPublic.IsNull())
	assert.False(t, model.IsPublic.ValueBool())
}
