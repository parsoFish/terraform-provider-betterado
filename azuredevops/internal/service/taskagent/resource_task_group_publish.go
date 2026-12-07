package taskagent

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// taskGroupPublishWanted reports whether the plan publishes a preview task
// group: the service holds it as a preview and the configuration says it is not.
func taskGroupPublishWanted(planned, current types.Bool) bool {
	return !planned.IsNull() && !planned.IsUnknown() && !planned.ValueBool() &&
		!current.IsNull() && !current.IsUnknown() && current.ValueBool()
}

// taskGroupRejectPreviewOn refuses a configuration that asks for a preview: the
// service turns a task group into a preview only when a draft is published as
// one, and the only call that changes the flag afterwards publishes the preview.
// state is nil when the task group is being created.
func taskGroupRejectPreviewOn(plan, state *taskGroupModel, resp *resource.ModifyPlanResponse) {
	if plan.Preview.IsNull() || plan.Preview.IsUnknown() || !plan.Preview.ValueBool() {
		return
	}
	if state != nil && !state.Preview.IsNull() && !state.Preview.IsUnknown() && state.Preview.ValueBool() {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root("preview"), "A task group cannot be set to preview",
		"preview reports a preview version the service holds. Setting it to false publishes that preview; "+
			"it cannot be set to true.")
}

// publishTaskGroup publishes the preview version the model holds and returns the
// service's view of the published version. The service answers with every
// version of the task group; the one with the published version number is the
// result.
func (r *TaskGroupResource) publishTaskGroup(ctx context.Context, projectID string, tgID uuid.UUID, model *taskGroupModel) (*taskagent.TaskGroup, error) {
	version, diags := expandVersionFramework(ctx, model.Version)
	if diags.HasError() {
		return nil, fmt.Errorf("reading the version to publish: %s", diags.Errors()[0].Detail())
	}
	if version == nil || model.Revision.IsNull() || model.Revision.IsUnknown() {
		return nil, fmt.Errorf("the version and revision of the preview are not known")
	}
	revision := int(model.Revision.ValueInt64())
	param := &taskagent.TaskGroupPublishPreviewParameter{
		Preview:  converter.Bool(false),
		Revision: &revision,
		Version:  version,
	}
	if !model.DisablePriorVersions.IsNull() && !model.DisablePriorVersions.IsUnknown() {
		param.DisablePriorVersions = converter.Bool(model.DisablePriorVersions.ValueBool())
	}
	if taskGroupHasComment(model.Comment) {
		param.Comment = converter.String(model.Comment.ValueString())
	}

	published, err := r.client.TaskAgentClient.PublishPreviewTaskGroup(r.client.Ctx, taskagent.PublishPreviewTaskGroupArgs{
		TaskGroup:   param,
		Project:     &projectID,
		TaskGroupId: &tgID,
	})
	if err != nil {
		return nil, err
	}
	if published != nil {
		for i := range *published {
			g := (*published)[i]
			if g.Id != nil && *g.Id == tgID && taskGroupSameVersion(g.Version, version) {
				return &g, nil
			}
		}
	}
	return nil, fmt.Errorf("the service did not return version %d.%d.%d of task group %s after the publish",
		converter.ToInt(version.Major, 0), converter.ToInt(version.Minor, 0), converter.ToInt(version.Patch, 0), tgID)
}

// taskGroupSameVersion compares the major, minor and patch numbers of two versions.
func taskGroupSameVersion(a, b *taskagent.TaskVersion) bool {
	if a == nil || b == nil {
		return false
	}
	return converter.ToInt(a.Major, -1) == converter.ToInt(b.Major, -2) &&
		converter.ToInt(a.Minor, -1) == converter.ToInt(b.Minor, -2) &&
		converter.ToInt(a.Patch, -1) == converter.ToInt(b.Patch, -2)
}

// publishIntoState publishes the preview held in model and saves the service's
// view of the published version as the new state.
func (r *TaskGroupResource) publishIntoState(ctx context.Context, projectID string, tgID uuid.UUID, model *taskGroupModel, resp *resource.UpdateResponse) {
	published, err := r.publishTaskGroup(ctx, projectID, tgID, model)
	if err != nil {
		resp.Diagnostics.AddError("Error publishing the task group", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenTaskGroupResource(ctx, model, published)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}
