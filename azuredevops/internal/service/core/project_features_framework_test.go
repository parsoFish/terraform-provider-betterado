//go:build all || core

package core

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const projectFeaturesTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"

func projectFeaturesTestMocks(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockFeaturemanagementClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	fm := azdosdkmocks.NewMockFeaturemanagementClient(ctrl)
	return &client.AggregatedClient{FeatureManagementClient: fm, Ctx: context.Background()}, fm
}

// projectFeaturesQueryResult builds a QueryFeatureStates response from short-name states.
func projectFeaturesQueryResult(states map[ProjectFeatureType]string) *featuremanagement.ContributedFeatureStateQuery {
	out := map[string]featuremanagement.ContributedFeatureState{}
	for id, short := range projectFeatureNameMap {
		if s, ok := states[short]; ok {
			value := featuremanagement.ContributedFeatureEnabledValue(s)
			out[id] = featuremanagement.ContributedFeatureState{FeatureId: converter.String(id), State: &value}
		}
	}
	return &featuremanagement.ContributedFeatureStateQuery{FeatureStates: &out}
}

func projectFeaturesSetResult(state string) *featuremanagement.ContributedFeatureState {
	value := featuremanagement.ContributedFeatureEnabledValue(state)
	return &featuremanagement.ContributedFeatureState{State: &value}
}

func projectFeaturesNotFoundErr() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func projectFeaturesResourceSchema(t *testing.T) (*ProjectFeaturesResource, tfsdk.State, tfsdk.Plan) {
	t.Helper()
	r := &ProjectFeaturesResource{}
	sr := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, sr)
	require.False(t, sr.Diagnostics.HasError())
	null := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	return r, tfsdk.State{Schema: sr.Schema, Raw: null}, tfsdk.Plan{Schema: sr.Schema, Raw: null}
}

func projectFeaturesModelOf(t *testing.T, id string, features map[string]string) projectFeaturesModel {
	t.Helper()
	m, d := types.MapValueFrom(context.Background(), types.StringType, features)
	require.False(t, d.HasError())
	idVal := types.StringUnknown()
	if id != "" {
		idVal = types.StringValue(id)
	}
	return projectFeaturesModel{ID: idVal, ProjectID: types.StringValue(projectFeaturesTestProjectID), Features: m}
}

func projectFeaturesPlanOf(t *testing.T, plan tfsdk.Plan, m projectFeaturesModel) tfsdk.Plan {
	t.Helper()
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func projectFeaturesStateOf(t *testing.T, state tfsdk.State, m projectFeaturesModel) tfsdk.State {
	t.Helper()
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state
}

// projectFeaturesInitPrivate gives a response the private state the framework would hand a
// resource. The type is internal to the framework, so it is built by reflection.
func projectFeaturesInitPrivate(response any) {
	field := reflect.ValueOf(response).Elem().FieldByName("Private")
	field.Set(reflect.New(field.Type().Elem()))
}

func projectFeaturesFastPolling(t *testing.T, timeout time.Duration) {
	t.Helper()
	oldTimeout, oldInterval := projectFeaturesPollTimeout, projectFeaturesPollInterval
	projectFeaturesPollTimeout, projectFeaturesPollInterval = timeout, time.Millisecond
	t.Cleanup(func() { projectFeaturesPollTimeout, projectFeaturesPollInterval = oldTimeout, oldInterval })
}

func projectFeaturesStateFeatures(t *testing.T, state tfsdk.State) map[string]string {
	t.Helper()
	var got projectFeaturesModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	out, d := featuresFromMap(context.Background(), got.Features)
	require.False(t, d.HasError())
	return out
}

// ── Create / Update: state comes from the write, not from a read after it ─────

func TestProjectFeaturesResource_Create_StateFromWriteAndWaitsForTheReadToCatchUp(t *testing.T) {
	projectFeaturesFastPolling(t, time.Second)
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg

	// The service answers every write with the new state but still serves the old
	// one for a moment: the first reads are stale. Create must not return before a
	// read agrees, or the refresh straight after the apply plans a change.
	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).
		Return(projectFeaturesSetResult("disabled"), nil).Times(2)
	stale := projectFeaturesQueryResult(map[ProjectFeatureType]string{"boards": "enabled", "artifacts": "enabled"})
	fresh := projectFeaturesQueryResult(map[ProjectFeatureType]string{"boards": "disabled", "artifacts": "disabled"})
	gomock.InOrder(
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(stale, nil).Times(2),
		// Two matching reads in a row settle the write.
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(fresh, nil).Times(2),
	)

	m := projectFeaturesModelOf(t, "", map[string]string{"boards": "disabled", "artifacts": "disabled"})
	resp := &resource.CreateResponse{State: state}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: projectFeaturesPlanOf(t, plan, m)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"boards": "disabled", "artifacts": "disabled"}, projectFeaturesStateFeatures(t, resp.State))
}

func TestProjectFeaturesResource_Create_WriteReturningNoStateIsConfirmedByTheRead(t *testing.T) {
	projectFeaturesFastPolling(t, time.Second)
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg

	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(&featuremanagement.ContributedFeatureState{}, nil)
	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).
		Return(projectFeaturesQueryResult(map[ProjectFeatureType]string{"boards": "disabled"}), nil).Times(3) // the adopting read, then two stable reads

	m := projectFeaturesModelOf(t, "", map[string]string{"boards": "disabled"})
	resp := &resource.CreateResponse{State: state}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: projectFeaturesPlanOf(t, plan, m)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"boards": "disabled"}, projectFeaturesStateFeatures(t, resp.State))
}

func TestProjectFeaturesResource_Create_PollTimeoutIsAnError(t *testing.T) {
	projectFeaturesFastPolling(t, 20*time.Millisecond)
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg

	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(&featuremanagement.ContributedFeatureState{}, nil)
	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).AnyTimes().
		Return(projectFeaturesQueryResult(map[ProjectFeatureType]string{"boards": "enabled"}), nil)

	m := projectFeaturesModelOf(t, "", map[string]string{"boards": "disabled"})
	resp := &resource.CreateResponse{State: state}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: projectFeaturesPlanOf(t, plan, m)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestProjectFeaturesResource_Create_IgnoredWriteIsAnError(t *testing.T) {
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg

	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).
		Return(projectFeaturesQueryResult(map[ProjectFeatureType]string{"testplans": "enabled"}), nil)
	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(projectFeaturesSetResult("enabled"), nil)

	m := projectFeaturesModelOf(t, "", map[string]string{"testplans": "disabled"})
	resp := &resource.CreateResponse{State: state}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: projectFeaturesPlanOf(t, plan, m)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "requested state")
}

func TestProjectFeaturesResource_Update_WaitsForTheReadToCatchUp(t *testing.T) {
	projectFeaturesFastPolling(t, time.Second)
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg

	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(projectFeaturesSetResult("enabled"), nil)
	gomock.InOrder(
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).
			Return(projectFeaturesQueryResult(map[ProjectFeatureType]string{"artifacts": "disabled"}), nil),
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).
			Return(projectFeaturesQueryResult(map[ProjectFeatureType]string{"artifacts": "enabled"}), nil).Times(2),
	)

	prior := projectFeaturesModelOf(t, projectFeaturesTestProjectID, map[string]string{"artifacts": "disabled"})
	want := projectFeaturesModelOf(t, projectFeaturesTestProjectID, map[string]string{"artifacts": "enabled"})
	resp := &resource.UpdateResponse{State: projectFeaturesStateOf(t, state, prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  projectFeaturesPlanOf(t, plan, want),
		State: projectFeaturesStateOf(t, state, prior),
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"artifacts": "enabled"}, projectFeaturesStateFeatures(t, resp.State))
}

// ── Read ──────────────────────────────────────────────────────────────────────

func projectFeaturesRead(t *testing.T, queryErr error) *resource.ReadResponse {
	t.Helper()
	agg, fm := projectFeaturesTestMocks(t)
	r, state, _ := projectFeaturesResourceSchema(t)
	r.client = agg

	if queryErr != nil {
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(nil, queryErr)
	} else {
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).
			Return(projectFeaturesQueryResult(map[ProjectFeatureType]string{"boards": "disabled", "artifacts": "enabled", "pipelines": "enabled"}), nil)
	}
	m := projectFeaturesModelOf(t, projectFeaturesTestProjectID, map[string]string{"boards": "enabled", "artifacts": "enabled"})
	resp := &resource.ReadResponse{State: projectFeaturesStateOf(t, state, m)}
	r.Read(context.Background(), resource.ReadRequest{State: projectFeaturesStateOf(t, state, m)}, resp)
	return resp
}

func TestProjectFeaturesResource_Read_TracksOnlyDeclaredFeatures(t *testing.T) {
	resp := projectFeaturesRead(t, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"boards": "disabled", "artifacts": "enabled"}, projectFeaturesStateFeatures(t, resp.State))
}

func TestProjectFeaturesResource_Read_NotFoundRemovesTheResource(t *testing.T) {
	resp := projectFeaturesRead(t, projectFeaturesNotFoundErr())
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a project deleted outside Terraform must drop the resource from state")
}

func TestProjectFeaturesResource_Read_ProjectDoesNotExistRemovesTheResource(t *testing.T) {
	gone := azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String("VS800075: The project with id 'x' does not exist")}
	resp := projectFeaturesRead(t, gone)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestProjectFeaturesResource_Read_OtherErrorIsReturnedNotTreatedAsGone(t *testing.T) {
	for name, err := range map[string]error{
		"plain error":  errors.New("boom"),
		"server error": azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("internal")},
	} {
		t.Run(name, func(t *testing.T) {
			resp := projectFeaturesRead(t, err)
			require.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "the state must be kept on a transient error")
		})
	}
}

func TestProjectFeaturesResource_Import_UnknownProjectIsAnError(t *testing.T) {
	agg, fm := projectFeaturesTestMocks(t)
	r, state, _ := projectFeaturesResourceSchema(t)
	r.client = agg
	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(nil, projectFeaturesNotFoundErr())

	resp := &resource.ImportStateResponse{State: state}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: projectFeaturesTestProjectID}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "project not found")
}

// ── Data source ───────────────────────────────────────────────────────────────

func projectFeaturesDataRead(t *testing.T, projectID string, queryErr error, states map[ProjectFeatureType]string) *datasource.ReadResponse {
	t.Helper()
	agg, fm := projectFeaturesTestMocks(t)
	d := &ProjectFeaturesDataSource{client: agg}
	sr := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, sr)
	require.False(t, sr.Diagnostics.HasError())

	if queryErr != nil {
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(nil, queryErr)
	} else {
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesQueryResult(states), nil)
	}

	typ := sr.Schema.Type().TerraformType(context.Background())
	cfg := tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(typ, nil)}
	featuresType := tftypes.Map{ElementType: tftypes.String}
	cfg.Raw = tftypes.NewValue(typ, map[string]tftypes.Value{
		"id":         tftypes.NewValue(tftypes.String, nil),
		"project_id": tftypes.NewValue(tftypes.String, projectID),
		"features":   tftypes.NewValue(featuresType, nil),
	})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(typ, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func TestProjectFeaturesDataSource_Read_ReturnsEveryFeatureState(t *testing.T) {
	resp := projectFeaturesDataRead(t, projectFeaturesTestProjectID, nil, map[ProjectFeatureType]string{
		"boards": "disabled", "repositories": "enabled", "pipelines": "enabled", "testplans": "disabled", "artifacts": "enabled",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got projectFeaturesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, projectFeaturesTestProjectID, got.ID.ValueString())
	features, d := featuresFromMap(context.Background(), got.Features)
	require.False(t, d.HasError())
	assert.Equal(t, map[string]string{
		"boards": "disabled", "repositories": "enabled", "pipelines": "enabled", "testplans": "disabled", "artifacts": "enabled",
	}, features)
}

func TestProjectFeaturesDataSource_Read_Errors(t *testing.T) {
	notFound := projectFeaturesDataRead(t, projectFeaturesTestProjectID, projectFeaturesNotFoundErr(), nil)
	require.True(t, notFound.Diagnostics.HasError())
	assert.Equal(t, "project not found", notFound.Diagnostics.Errors()[0].Summary())

	other := projectFeaturesDataRead(t, projectFeaturesTestProjectID, errors.New("boom"), nil)
	require.True(t, other.Diagnostics.HasError())
	assert.Equal(t, "reading project feature states", other.Diagnostics.Errors()[0].Summary())
}

func TestProjectFeaturesDataSource_Schema(t *testing.T) {
	d := &ProjectFeaturesDataSource{}
	sr := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, sr)
	require.False(t, sr.Diagnostics.HasError())
	assert.True(t, sr.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, sr.Schema.Attributes["features"].IsComputed())
	assert.True(t, sr.Schema.Attributes["id"].IsComputed())
}
