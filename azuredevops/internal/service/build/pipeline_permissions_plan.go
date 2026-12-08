package build

// pipeline_permissions_plan.go is the plan-time warning of betterado_pipeline_permissions. The resource
// owns the whole set of pipelines authorised on a resource, so an apply revokes every pipeline it does
// not name. The plan shows that for a pipeline already in the state (it is a removed element), but not
// for one the state does not hold: on create, every pipeline the service already authorises is revoked
// without a line in the plan, and so is one authorised after the last refresh. This file names those
// pipelines before the apply.

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// pipelinePermissionsPlanTypeName is the type name the warnings name.
const pipelinePermissionsPlanTypeName = "betterado_pipeline_permissions"

// pipelinePermissionsPlanned is the authorisation a plan asks for, as far as the plan knows it.
type pipelinePermissionsPlanned struct {
	// Set holds the pipeline ids the plan knows and the flag when it is known.
	Set pipelinePermissionsSet
	// IDsUncertain is true when some pipeline id of the plan is not known yet (it is created in the same
	// apply): a pipeline that is authorised now and not among the known ids may still be one of them.
	IDsUncertain bool
	// FlagKnown is false when all_pipelines is not known yet.
	FlagKnown bool
}

// pipelinePermissionsUnseenRevocations returns what an apply that moves the resource from the set the
// service holds now (current) to planned revokes without the plan showing it: the pipelines authorised
// now that planned does not list and that the prior state did not hold (a prior one the plan removes is
// a line of the plan), and whether all pipelines are authorised now, planned turns that off and the prior
// state did not hold it either. prior is nil on create, and on a replace, when it belongs to another object.
func pipelinePermissionsUnseenRevocations(current pipelinePermissionsSet, planned pipelinePermissionsPlanned, prior *pipelinePermissionsSet) ([]int, bool) {
	keep := map[int]bool{}
	for _, id := range planned.Set.PipelineIDs {
		keep[id] = true
	}
	if prior != nil {
		for _, id := range prior.PipelineIDs {
			keep[id] = true
		}
	}
	var unseen []int
	for _, id := range pipelinePermissionsSorted(current.PipelineIDs) {
		if !keep[id] {
			unseen = append(unseen, id)
		}
	}
	allUnseen := planned.FlagKnown && current.AllPipelines && !planned.Set.AllPipelines && (prior == nil || !prior.AllPipelines)
	return unseen, allUnseen
}

// pipelinePermissionsPlanWarnings reads what the service authorises on the resource now and returns a
// warning that names the resource and the pipelines the apply will revoke without the plan showing it. A
// resource the service does not know has nothing to revoke. A failed read is a warning that the check
// could not be made, never an error: the check must not fail a plan.
func pipelinePermissionsPlanWarnings(ctx context.Context, api pipelinePermissionsAPI, target pipelinePermissionsTarget, planned pipelinePermissionsPlanned, prior *pipelinePermissionsSet) diag.Diagnostics {
	var diags diag.Diagnostics
	current, notFound, err := pipelinePermissionsRead(ctx, api, target)
	if err != nil {
		diags.AddWarning(
			fmt.Sprintf("Could not check what %s will revoke", pipelinePermissionsPlanTypeName),
			fmt.Sprintf("Applying this change revokes every pipeline authorised on %s that `pipeline_ids` does not list. "+
				"Reading what is authorised now failed, so they could not be listed here: %s. The plan is not affected.", pipelinePermissionsPlanSubject(target), err),
		)
		return diags
	}
	if notFound {
		return nil
	}
	unseen, allUnseen := pipelinePermissionsUnseenRevocations(current, planned, prior)
	if len(unseen) == 0 && !allUnseen {
		return nil
	}
	var lost []string
	if len(unseen) > 0 {
		ids := make([]string, len(unseen))
		for i, id := range unseen {
			ids[i] = strconv.Itoa(id)
		}
		lost = append(lost, "the pipelines with ids "+strings.Join(ids, ", "))
	}
	if allUnseen {
		lost = append(lost, "the authorisation of all pipelines (`all_pipelines` is false)")
	}
	uncertain := ""
	if planned.IDsUncertain && len(unseen) > 0 {
		uncertain = " Some pipeline ids of `pipeline_ids` are not known until the apply: a pipeline named here keeps its authorisation only if it is one of them."
	}
	diags.AddWarning(
		fmt.Sprintf("%s will revoke authorisations its configuration does not name", pipelinePermissionsPlanTypeName),
		fmt.Sprintf("%s is the whole set of pipelines authorised on %s, so applying this change revokes %s, which the service authorises now and the plan does not show.%s "+
			"List the pipelines in `pipeline_ids` to keep them. If a `betterado_pipeline_authorization` manages an entry of the same resource, the two undo each other: manage the resource with one of them.",
			pipelinePermissionsPlanTypeName, pipelinePermissionsPlanSubject(target), strings.Join(lost, " and "), uncertain),
	)
	return diags
}

func pipelinePermissionsPlanSubject(t pipelinePermissionsTarget) string {
	return fmt.Sprintf("%s %s of project %s", t.ResourceType, t.ResourceID, t.ProjectID)
}

// ModifyPlan warns, on a plan that creates or updates the resource, of the authorisations the apply will
// revoke without the plan showing it. It adds nothing to a plan that destroys the resource or changes
// nothing, or while the resource it is about (project, type, id) is not known. A pipeline id that is not
// known yet does not silence it: the warning then says a named pipeline keeps its authorisation only if it
// is one of those ids. On a replace the prior state belongs to another object and is not used.
func (r *PipelinePermissionsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.client == nil || req.Plan.Raw.IsNull() {
		return
	}
	if !req.State.Raw.IsNull() && req.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	var plan pipelinePermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !pipelinePermissionsPlanTargetKnown(plan) {
		return
	}
	planned, d := pipelinePermissionsPlannedOf(ctx, &plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	var prior *pipelinePermissionsSet
	if !req.State.Raw.IsNull() {
		var state pipelinePermissionsModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if state.target() == plan.target() {
			held, d := pipelinePermissionsFromModel(ctx, &state)
			resp.Diagnostics.Append(d...)
			if resp.Diagnostics.HasError() {
				return
			}
			prior = &held
		}
	}
	resp.Diagnostics.Append(pipelinePermissionsPlanWarnings(ctx, r.client.PipelinePermissionsClient, plan.target(), planned, prior)...)
}

// pipelinePermissionsPlanTargetKnown reports whether the resource the plan is about is known.
func pipelinePermissionsPlanTargetKnown(m pipelinePermissionsModel) bool {
	for _, v := range []types.String{m.ProjectID, m.ResourceType, m.ResourceID} {
		if v.IsUnknown() || v.IsNull() {
			return false
		}
	}
	return true
}

// pipelinePermissionsPlannedOf reads what the plan knows of the wanted authorisation: the pipeline ids that
// are known, whether some are not, and the all-pipelines flag when it is known.
func pipelinePermissionsPlannedOf(ctx context.Context, m *pipelinePermissionsModel) (pipelinePermissionsPlanned, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := pipelinePermissionsPlanned{FlagKnown: !m.AllPipelines.IsUnknown() && !m.AllPipelines.IsNull()}
	out.Set.AllPipelines = out.FlagKnown && m.AllPipelines.ValueBool()
	if m.PipelineIDs.IsUnknown() || m.PipelineIDs.IsNull() {
		out.IDsUncertain = true
		return out, diags
	}
	for _, element := range m.PipelineIDs.Elements() {
		id, ok := element.(types.Int64)
		if !ok || id.IsUnknown() || id.IsNull() {
			out.IDsUncertain = true
			continue
		}
		out.Set.PipelineIDs = append(out.Set.PipelineIDs, int(id.ValueInt64()))
	}
	sort.Ints(out.Set.PipelineIDs)
	return out, diags
}
