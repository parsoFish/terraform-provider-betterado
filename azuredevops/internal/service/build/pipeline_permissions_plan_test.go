//go:build all || resource_pipeline_permissions

package build

import (
	"context"
	"errors"
	"sort"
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

// The pipeline ids of these tests are four digits apart from any other digit in a warning, so an
// assertion on an id cannot match something else in the message.
const (
	pipelinePermissionsIDA = 4010
	pipelinePermissionsIDB = 7020
	pipelinePermissionsIDC = 9030
)

func pipelinePermissionsKnownPlan(all bool, ids ...int) pipelinePermissionsPlanned {
	return pipelinePermissionsPlanned{Set: pipelinePermissionsSet{AllPipelines: all, PipelineIDs: ids}, FlagKnown: true}
}

func TestPipelinePermissionsUnseenRevocations(t *testing.T) {
	held := pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{pipelinePermissionsIDC, pipelinePermissionsIDA, pipelinePermissionsIDB}}
	for name, tc := range map[string]struct {
		planned  pipelinePermissionsPlanned
		prior    *pipelinePermissionsSet
		wantIDs  []int
		wantFlag bool
	}{
		"a create revokes every authorised pipeline it does not list": {
			planned: pipelinePermissionsKnownPlan(false, pipelinePermissionsIDB), wantIDs: []int{pipelinePermissionsIDA, pipelinePermissionsIDC}, wantFlag: true,
		},
		"a pipeline the state held and the plan removes is a line of the plan": {
			planned: pipelinePermissionsKnownPlan(false, pipelinePermissionsIDB),
			prior:   &pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{pipelinePermissionsIDA, pipelinePermissionsIDB}}, wantIDs: []int{pipelinePermissionsIDC},
		},
		"a pipeline authorised after the last refresh is unseen": {
			planned: pipelinePermissionsKnownPlan(true, pipelinePermissionsIDA, pipelinePermissionsIDB),
			prior:   &pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{pipelinePermissionsIDA, pipelinePermissionsIDB}}, wantIDs: []int{pipelinePermissionsIDC},
		},
		"everything listed is revoked nowhere": {
			planned: pipelinePermissionsKnownPlan(true, pipelinePermissionsIDA, pipelinePermissionsIDB, pipelinePermissionsIDC),
		},
		"all pipelines kept on is not revoked": {
			planned: pipelinePermissionsKnownPlan(true, pipelinePermissionsIDA, pipelinePermissionsIDB, pipelinePermissionsIDC), prior: &pipelinePermissionsSet{},
		},
		"an unknown flag says nothing about all pipelines": {
			planned: pipelinePermissionsPlanned{Set: pipelinePermissionsSet{PipelineIDs: []int{pipelinePermissionsIDA, pipelinePermissionsIDB, pipelinePermissionsIDC}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ids, flag := pipelinePermissionsUnseenRevocations(held, tc.planned, tc.prior)
			assert.Equal(t, tc.wantIDs, ids)
			assert.Equal(t, tc.wantFlag, flag)
		})
	}
}

// The pipelines the warning names, and the all-pipelines flag, are what the patch the apply sends would
// revoke, less what the plan shows (the pipelines of the prior state it removes, the flag the prior state
// held): checked over a table of what the service holds, what the plan asks and what the state held.
func TestPipelinePermissionsUnseenRevocations_AreWhatThePatchRevokesLessWhatThePlanShows(t *testing.T) {
	a, b, c := pipelinePermissionsIDA, pipelinePermissionsIDB, pipelinePermissionsIDC
	sets := []pipelinePermissionsSet{
		{}, {AllPipelines: true}, {PipelineIDs: []int{a}}, {PipelineIDs: []int{a, b}}, {AllPipelines: true, PipelineIDs: []int{b, c}}, {PipelineIDs: []int{a, b, c}},
	}
	for _, current := range sets {
		for _, want := range sets {
			for _, prior := range append([]*pipelinePermissionsSet{nil}, pipelinePermissionsSetPointers(sets)...) {
				patch := pipelinePermissionsPatch(current, want)
				revoked := map[int]bool{}
				for _, entry := range *patch.Pipelines {
					if !*entry.Authorized {
						revoked[*entry.Id] = true
					}
				}
				flagRevoked := current.AllPipelines && !*patch.AllPipelines.Authorized
				if prior != nil {
					for _, id := range prior.PipelineIDs {
						delete(revoked, id) // the plan shows the prior pipeline it removes
					}
					if prior.AllPipelines {
						flagRevoked = false
					}
				}
				wantIDs := []int{}
				for id := range revoked {
					wantIDs = append(wantIDs, id)
				}
				sort.Ints(wantIDs)

				gotIDs, gotFlag := pipelinePermissionsUnseenRevocations(current, pipelinePermissionsKnownPlan(want.AllPipelines, want.PipelineIDs...), prior)

				assert.Equal(t, wantIDs, append([]int{}, gotIDs...), "current %+v want %+v prior %+v", current, want, prior)
				assert.Equal(t, flagRevoked, gotFlag, "current %+v want %+v prior %+v", current, want, prior)
			}
		}
	}
}

func pipelinePermissionsSetPointers(sets []pipelinePermissionsSet) []*pipelinePermissionsSet {
	out := make([]*pipelinePermissionsSet, len(sets))
	for i := range sets {
		out[i] = &sets[i]
	}
	return out
}

func TestPipelinePermissionsPlan_aCreateWarnsOfTheAuthorisationsItWillRevoke(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{pipelinePermissionsIDA: true, pipelinePermissionsIDB: true, pipelinePermissionsIDC: true}}

	warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, pipelinePermissionsIDB), nil))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Summary(), "betterado_pipeline_permissions")
	assert.Contains(t, warnings[0].Detail(), "ids 4010, 9030", "names the pipelines that lose authorisation")
	assert.NotContains(t, warnings[0].Detail(), "7020", "and not the one that is listed")
	assert.Contains(t, warnings[0].Detail(), "endpoint res-1 of project proj", "names the resource")
	assert.NotContains(t, warnings[0].Detail(), "not known until the apply", "every id of the plan is known")
	assert.Empty(t, api.updates, "a plan writes nothing")
}

func TestPipelinePermissionsPlan_aCreateNamesTheAuthorisationOfAllPipelines(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{all: true}

	warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false), nil))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Detail(), "all pipelines")
	assert.NotContains(t, warnings[0].Detail(), "pipelines with ids")
}

// all_pipelines turned off through ModifyPlan: unseen when the state did not hold it (a create, or a state
// that is stale), a line of the plan when the state did.
func TestPipelinePermissionsPlan_allPipelinesTurnedOff(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{all: true}

	stale := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false), pipelinePermissionsPlanValues(false, pipelinePermissionsIDA)))
	require.Len(t, stale, 1, "the state says all pipelines are off, the service says they are on")
	assert.Contains(t, stale[0].Detail(), "all pipelines")

	shown := pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false), pipelinePermissionsPlanValues(true))
	assert.Empty(t, shown, "the plan shows all_pipelines going from true to false")
}

func TestPipelinePermissionsPlan_anUpdateWarnsOnlyOfWhatThePlanDoesNotShow(t *testing.T) {
	// the state held A and B; the service now also authorises C; the plan removes B (shown) and C is not
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{pipelinePermissionsIDA: true, pipelinePermissionsIDB: true, pipelinePermissionsIDC: true}}

	warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api,
		pipelinePermissionsPlanValues(false, pipelinePermissionsIDA), pipelinePermissionsPlanValues(false, pipelinePermissionsIDA, pipelinePermissionsIDB)))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Detail(), "ids 9030")
	assert.NotContains(t, warnings[0].Detail(), "7020")
	assert.NotContains(t, warnings[0].Detail(), "4010")
}

func TestPipelinePermissionsPlan_silentWhenNothingIsRevokedUnseen(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{pipelinePermissionsIDA: true, pipelinePermissionsIDB: true}}

	assert.Empty(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA, pipelinePermissionsIDB), nil), "the plan lists everything the service holds")
	assert.Empty(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA),
		pipelinePermissionsPlanValues(false, pipelinePermissionsIDA, pipelinePermissionsIDB)), "the removed pipeline is a line of the plan")
}

func TestPipelinePermissionsPlan_silentOnADestroyAnUnchangedPlanAndAResourceTheServiceDoesNotHave(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{pipelinePermissionsIDC: true}}
	assert.Empty(t, pipelinePermissionsPlanRun(t, api, nil, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA)), "a destroy")
	assert.Empty(t, pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA), pipelinePermissionsPlanValues(false, pipelinePermissionsIDA)), "an unchanged plan")
	assert.Zero(t, api.gets, "neither reads the service")

	missing := &pipelinePermissionsFakeAPI{missing: true}
	assert.Empty(t, pipelinePermissionsPlanRun(t, missing, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA), nil), "nothing to revoke on a resource the service does not know")
}

// A pipeline id that is created in the same apply is unknown at plan time. The create then revokes every
// other authorised pipeline: the warning names those that are not among the known ids and says they keep
// their authorisation only if they are one of the ids not yet known.
func TestPipelinePermissionsPlan_unknownPipelineIDsDoNotSilenceTheWarning(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{pipelinePermissionsIDA: true, pipelinePermissionsIDB: true, pipelinePermissionsIDC: true}}
	for name, mutate := range map[string]func(map[string]attr.Value){
		"one id of the set is unknown": func(v map[string]attr.Value) {
			v["pipeline_ids"] = types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(pipelinePermissionsIDB), types.Int64Unknown()})
		},
		"the whole id set is unknown": func(v map[string]attr.Value) { v["pipeline_ids"] = types.SetUnknown(types.Int64Type) },
	} {
		t.Run(name, func(t *testing.T) {
			values := pipelinePermissionsPlanValues(false)
			mutate(values)
			before := api.gets

			warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, values, nil))

			require.Len(t, warnings, 1)
			assert.Greater(t, api.gets, before, "the service is read")
			assert.Contains(t, warnings[0].Detail(), "not known until the apply")
			assert.Contains(t, warnings[0].Detail(), "only if it is one of them")
			assert.Contains(t, warnings[0].Detail(), "4010")
			assert.Contains(t, warnings[0].Detail(), "9030")
			if name == "one id of the set is unknown" {
				assert.NotContains(t, warnings[0].Detail(), "7020", "a known planned id is not named")
			}
		})
	}
}

func TestPipelinePermissionsPlan_silentOnlyWhileTheTargetIsUnknown(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{pipelinePermissionsIDA: true}}
	for name, mutate := range map[string]func(map[string]attr.Value){
		"resource id": func(v map[string]attr.Value) { v["resource_id"] = types.StringUnknown() },
		"project id":  func(v map[string]attr.Value) { v["project_id"] = types.StringUnknown() },
		"type":        func(v map[string]attr.Value) { v["resource_type"] = types.StringUnknown() },
	} {
		t.Run(name, func(t *testing.T) {
			values := pipelinePermissionsPlanValues(false, pipelinePermissionsIDB)
			mutate(values)
			assert.Empty(t, pipelinePermissionsPlanRun(t, api, values, nil))
			assert.Zero(t, api.gets, "an unknown target is not read")
		})
	}

	t.Run("an unknown all_pipelines flag still names the pipelines", func(t *testing.T) {
		values := pipelinePermissionsPlanValues(false, pipelinePermissionsIDB)
		values["all_pipelines"] = types.BoolUnknown()
		warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, values, nil))
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0].Detail(), "ids 4010")
		assert.NotContains(t, warnings[0].Detail(), "all pipelines")
	})
}

// On a replace the state belongs to another object: its pipelines are not subtracted.
func TestPipelinePermissionsPlan_aReplaceIgnoresThePriorState(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{pipelinePermissionsIDA: true, pipelinePermissionsIDB: true}}
	state := pipelinePermissionsPlanValues(false, pipelinePermissionsIDA, pipelinePermissionsIDB)
	for name, mutate := range map[string]func(map[string]attr.Value){
		"resource id changes": func(v map[string]attr.Value) { v["resource_id"] = types.StringValue("res-2") },
		"project changes":     func(v map[string]attr.Value) { v["project_id"] = types.StringValue("proj-2") },
		"type changes":        func(v map[string]attr.Value) { v["resource_type"] = types.StringValue("queue") },
	} {
		t.Run(name, func(t *testing.T) {
			plan := pipelinePermissionsPlanValues(false, pipelinePermissionsIDA)
			mutate(plan)

			warnings := pipelinePermissionsPlanWarningsOf(t, pipelinePermissionsPlanRun(t, api, plan, state))

			require.Len(t, warnings, 1, "B is authorised on the new resource and the plan does not show it going")
			assert.Contains(t, warnings[0].Detail(), "ids 7020")
			assert.NotContains(t, warnings[0].Detail(), "4010")
		})
	}

	same := pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA), state)
	assert.Empty(t, same, "with the same target the removed pipeline is a line of the plan")
}

func TestPipelinePermissionsPlan_aFailedReadIsAWarningNotAnError(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{getErr: errors.New("service unavailable")}

	diags := pipelinePermissionsPlanRun(t, api, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA), nil)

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
		Plan:  tfsdk.Plan{Schema: sch, Raw: pipelinePermissionsPlanTfValue(t, sch, pipelinePermissionsPlanValues(false, pipelinePermissionsIDA))},
		State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)},
	}
	resp := resource.ModifyPlanResponse{Plan: req.Plan}
	r.ModifyPlan(context.Background(), req, &resp)
	assert.Empty(t, resp.Diagnostics)
}
