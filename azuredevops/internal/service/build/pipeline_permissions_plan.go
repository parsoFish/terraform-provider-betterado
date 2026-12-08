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
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// pipelinePermissionsPlanTypeName is the type name the warnings name.
const pipelinePermissionsPlanTypeName = "betterado_pipeline_permissions"

// pipelinePermissionsUnseenRevocations returns what an apply that moves the resource from the set the
// service holds now (current) to planned revokes without the plan showing it: the pipelines authorised
// now that planned does not list and that the prior state did not hold (a prior one the plan removes is
// a line of the plan), and whether all pipelines are authorised now, planned turns that off and the prior
// state did not hold it either. prior is nil on create.
func pipelinePermissionsUnseenRevocations(current, planned pipelinePermissionsSet, prior *pipelinePermissionsSet) ([]int, bool) {
	keep := map[int]bool{}
	for _, id := range planned.PipelineIDs {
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
	allUnseen := current.AllPipelines && !planned.AllPipelines && (prior == nil || !prior.AllPipelines)
	return unseen, allUnseen
}

// pipelinePermissionsPlanWarnings reads what the service authorises on the resource now and returns a
// warning that names the resource and the pipelines the apply will revoke without the plan showing it. A
// resource the service does not know has nothing to revoke. A failed read is a warning that the check
// could not be made, never an error: the check must not fail a plan.
func pipelinePermissionsPlanWarnings(ctx context.Context, api pipelinePermissionsAPI, target pipelinePermissionsTarget, planned pipelinePermissionsSet, prior *pipelinePermissionsSet) diag.Diagnostics {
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
	diags.AddWarning(
		fmt.Sprintf("%s will revoke authorisations its configuration does not name", pipelinePermissionsPlanTypeName),
		fmt.Sprintf("%s is the whole set of pipelines authorised on %s, so applying this change revokes %s, which the service authorises now and the plan does not show. "+
			"List the pipelines in `pipeline_ids` to keep them. If a `betterado_pipeline_authorization` manages an entry of the same resource, the two undo each other: manage the resource with one of them.",
			pipelinePermissionsPlanTypeName, pipelinePermissionsPlanSubject(target), strings.Join(lost, " and ")),
	)
	return diags
}

func pipelinePermissionsPlanSubject(t pipelinePermissionsTarget) string {
	return fmt.Sprintf("%s %s of project %s", t.ResourceType, t.ResourceID, t.ProjectID)
}

// ModifyPlan warns, on a plan that creates or updates the resource, of the authorisations the apply will
// revoke without the plan showing it. It adds nothing to a plan that destroys the resource or changes
// nothing, or while a value it needs is unknown.
func (r *PipelinePermissionsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.client == nil || req.Plan.Raw.IsNull() {
		return
	}
	if !req.State.Raw.IsNull() && req.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	var plan pipelinePermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !pipelinePermissionsPlanKnown(plan) {
		return
	}
	planned, d := pipelinePermissionsFromModel(ctx, &plan)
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
		held, d := pipelinePermissionsFromModel(ctx, &state)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		prior = &held
	}
	resp.Diagnostics.Append(pipelinePermissionsPlanWarnings(ctx, r.client.PipelinePermissionsClient, plan.target(), planned, prior)...)
}

// pipelinePermissionsPlanKnown reports whether every value the check reads is known in the plan.
func pipelinePermissionsPlanKnown(m pipelinePermissionsModel) bool {
	for _, known := range []bool{
		!m.ProjectID.IsUnknown() && !m.ProjectID.IsNull(),
		!m.ResourceType.IsUnknown() && !m.ResourceType.IsNull(),
		!m.ResourceID.IsUnknown() && !m.ResourceID.IsNull(),
		!m.AllPipelines.IsUnknown() && !m.AllPipelines.IsNull(),
		!m.PipelineIDs.IsUnknown() && !m.PipelineIDs.IsNull(),
	} {
		if !known {
			return false
		}
	}
	for _, element := range m.PipelineIDs.Elements() {
		if element.IsUnknown() || element.IsNull() {
			return false
		}
	}
	return true
}
