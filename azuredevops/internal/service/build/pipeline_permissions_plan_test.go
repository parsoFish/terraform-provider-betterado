//go:build all || resource_pipeline_permissions

package build

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pipelinePermissionsPlanClient is the fake permissions service as the whole pipelinepermissions client.
type pipelinePermissionsPlanClient struct{ *pipelinePermissionsFakeAPI }

func (pipelinePermissionsPlanClient) UpdatePipelinePermisionsForResources(context.Context, pipelinepermissions.UpdatePipelinePermisionsForResourcesArgs) (*[]pipelinepermissions.ResourcePipelinePermissions, error) {
	return nil, errors.New("not used by the plan check")
}

func pipelinePermissionsPlanSchema(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// pipelinePermissionsPlanValues is the attributes of the resource as the plan or the state holds them.
func pipelinePermissionsPlanValues(all bool, ids ...int64) map[string]attr.Value {
	elems := make([]attr.Value, len(ids))
	for i, id := range ids {
		elems[i] = types.Int64Value(id)
	}
	return map[string]attr.Value{
		"project_id":    types.StringValue(pipelinePermissionsTestTarget.ProjectID),
		"resource_type": types.StringValue(pipelinePermissionsTestTarget.ResourceType),
		"resource_id":   types.StringValue(pipelinePermissionsTestTarget.ResourceID),
		"all_pipelines": types.BoolValue(all),
		"pipeline_ids":  types.SetValueMust(types.Int64Type, elems),
	}
}

func pipelinePermissionsPlanTfValue(t *testing.T, sch schema.Schema, values map[string]attr.Value) tftypes.Value {
	t.Helper()
	objType, ok := sch.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	attrs := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		attrs[name] = tftypes.NewValue(typ, nil)
	}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, attrs)}
	for name, value := range values {
		require.False(t, state.SetAttribute(context.Background(), path.Root(name), value).HasError(), name)
	}
	return state.Raw
}

// pipelinePermissionsPlanRun runs ModifyPlan of a resource over the fake service. A nil plan is a destroy
// and a nil state is a create.
func pipelinePermissionsPlanRun(t *testing.T, api *pipelinePermissionsFakeAPI, plan, state map[string]attr.Value) diag.Diagnostics {
	t.Helper()
	r := &PipelinePermissionsResource{client: &client.AggregatedClient{PipelinePermissionsClient: pipelinePermissionsPlanClient{api}}}
	sch := pipelinePermissionsPlanSchema(t, r)
	null := tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)
	req := resource.ModifyPlanRequest{Plan: tfsdk.Plan{Schema: sch, Raw: null}, State: tfsdk.State{Schema: sch, Raw: null}}
	if plan != nil {
		req.Plan.Raw = pipelinePermissionsPlanTfValue(t, sch, plan)
	}
	if state != nil {
		req.State.Raw = pipelinePermissionsPlanTfValue(t, sch, state)
	}
	resp := resource.ModifyPlanResponse{Plan: req.Plan}
	r.ModifyPlan(context.Background(), req, &resp)
	return resp.Diagnostics
}

func pipelinePermissionsPlanWarningsOf(t *testing.T, diags diag.Diagnostics) []diag.Diagnostic {
	t.Helper()
	require.False(t, diags.HasError(), "the check must never fail a plan: %v", diags)
	return diags.Warnings()
}

func TestPipelinePermissionsUnseenRevocations(t *testing.T) {
	held := pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{3, 1, 2}}
	for name, tc := range map[string]struct {
		planned  pipelinePermissionsSet
		prior    *pipelinePermissionsSet
		wantIDs  []int
		wantFlag bool
	}{
		"a create revokes every authorised pipeline it does not list": {
			planned: pipelinePermissionsSet{PipelineIDs: []int{2}}, wantIDs: []int{1, 3}, wantFlag: true,
		},
		"a pipeline the state held and the plan removes is a line of the plan": {
			planned: pipelinePermissionsSet{PipelineIDs: []int{2}},
			prior:   &pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 2}}, wantIDs: []int{3}, wantFlag: false,
		},
		"a pipeline authorised after the last refresh is unseen": {
			planned: pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 2}},
			prior:   &pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 2}}, wantIDs: []int{3}, wantFlag: false,
		},
		"everything listed is revoked nowhere": {
			planned: pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 2, 3}},
		},
		"all pipelines kept on is not revoked": {
			planned: pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 2, 3}}, prior: &pipelinePermissionsSet{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ids, flag := pipelinePermissionsUnseenRevocations(held, tc.planned, tc.prior)
			assert.Equal(t, tc.wantIDs, ids)
			assert.Equal(t, tc.wantFlag, flag)
		})
	}
}

func TestPipelinePermissionsPlan_aCreateWarnsOfTheAuthorisationsItWillRevoke(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{4: true, 7: true, 9: true}}

	warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, 7), nil))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Summary(), "betterado_pipeline_permissions")
	assert.Contains(t, warnings[0].Detail(), "ids 4, 9", "names the pipelines that lose authorisation, not the one that is listed")
	assert.NotContains(t, warnings[0].Detail(), "7")
	assert.Contains(t, warnings[0].Detail(), "endpoint res-1 of project proj", "names the resource")
	assert.Empty(t, api.updates, "a plan writes nothing")
}

func TestPipelinePermissionsPlan_aCreateNamesTheAuthorisationOfAllPipelines(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{all: true}

	warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false), nil))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Detail(), "all pipelines")
	assert.NotContains(t, warnings[0].Detail(), "pipelines with ids")
}

func TestPipelinePermissionsPlan_anUpdateWarnsOnlyOfWhatThePlanDoesNotShow(t *testing.T) {
	// the state held 1 and 2; the service now also authorises 3; the plan removes 2 (shown) and 3 is not
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{1: true, 2: true, 3: true}}

	warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api,
		pipelinePermissionsPlanValues(false, 1), pipelinePermissionsPlanValues(false, 1, 2)))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Detail(), "ids 3")
	assert.NotContains(t, warnings[0].Detail(), "2")
}

func TestPipelinePermissionsPlan_silentWhenNothingIsRevokedUnseen(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{1: true, 2: true}}

	assert.Empty(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, 1, 2), nil), "the plan lists everything the service holds")
	assert.Empty(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, 1), pipelinePermissionsPlanValues(false, 1, 2)),
		"the removed pipeline is a line of the plan")
}

func TestPipelinePermissionsPlan_silentOnADestroyAnUnchangedPlanAndAResourceTheServiceDoesNotHave(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{4: true}}
	assert.Empty(t, pipelinePermissionsPlanRun(t, api, nil, pipelinePermissionsPlanValues(false, 1)), "a destroy")
	assert.Empty(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, 1), pipelinePermissionsPlanValues(false, 1)), "an unchanged plan")
	assert.Zero(t, api.gets, "neither reads the service")

	missing := &pipelinePermissionsFakeAPI{missing: true}
	assert.Empty(t, pipelinePermissionsPlanRun(t, missing, pipelinePermissionsPlanValues(false, 1), nil), "nothing to revoke on a resource the service does not know")
}

func TestPipelinePermissionsPlan_silentWhileAValueIsUnknown(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{4: true}}
	for name, mutate := range map[string]func(map[string]attr.Value){
		"resource id":      func(v map[string]attr.Value) { v["resource_id"] = types.StringUnknown() },
		"project id":       func(v map[string]attr.Value) { v["project_id"] = types.StringUnknown() },
		"the whole id set": func(v map[string]attr.Value) { v["pipeline_ids"] = types.SetUnknown(types.Int64Type) },
		"one id of the set": func(v map[string]attr.Value) {
			v["pipeline_ids"] = types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Unknown()})
		},
		"all pipelines flag": func(v map[string]attr.Value) { v["all_pipelines"] = types.BoolUnknown() },
	} {
		t.Run(name, func(t *testing.T) {
			values := pipelinePermissionsPlanValues(false, 1)
			mutate(values)
			assert.Empty(t, pipelinePermissionsPlanRun(t, api, values, nil))
			assert.Zero(t, api.gets, "an unknown value is not read")
		})
	}
}

func TestPipelinePermissionsPlan_aFailedReadIsAWarningNotAnError(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{getErr: errors.New("service unavailable")}

	diags := pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, 1), nil)

	require.False(t, diags.HasError())
	warnings := diags.Warnings()
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Summary(), "Could not check what betterado_pipeline_permissions will revoke")
	assert.Contains(t, warnings[0].Detail(), "service unavailable")
}

func TestPipelinePermissionsPlan_aProviderWithoutAClientChecksNothing(t *testing.T) {
	r := &PipelinePermissionsResource{}
	sch := pipelinePermissionsPlanSchema(t, r)
	req := resource.ModifyPlanRequest{
		Plan:  tfsdk.Plan{Schema: sch, Raw: pipelinePermissionsPlanTfValue(t, sch, pipelinePermissionsPlanValues(false, 1))},
		State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)},
	}
	resp := resource.ModifyPlanResponse{Plan: req.Plan}
	r.ModifyPlan(context.Background(), req, &resp)
	assert.Empty(t, resp.Diagnostics)
}
