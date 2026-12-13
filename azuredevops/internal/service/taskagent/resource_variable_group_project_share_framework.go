package taskagent

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

const (
	// variableGroupProjectShareImportParts is the number of parts of an import id.
	variableGroupProjectShareImportParts = 3
)

var (
	_ resource.Resource                   = (*VariableGroupProjectShareResource)(nil)
	_ resource.ResourceWithConfigure      = (*VariableGroupProjectShareResource)(nil)
	_ resource.ResourceWithImportState    = (*VariableGroupProjectShareResource)(nil)
	_ resource.ResourceWithValidateConfig = (*VariableGroupProjectShareResource)(nil)

	variableGroupProjectShareGroupIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// VariableGroupProjectShareResource shares an existing variable group with one more project.
type VariableGroupProjectShareResource struct {
	client *client.AggregatedClient
	// pollInterval and pollTimeout override the read-back timing; zero means the defaults.
	pollInterval time.Duration
	pollTimeout  time.Duration
}

// NewVariableGroupProjectShareResource returns a new framework resource for betterado_variable_group_project_share.
func NewVariableGroupProjectShareResource() resource.Resource {
	return &VariableGroupProjectShareResource{}
}

// variableGroupProjectShareModel is the state model of betterado_variable_group_project_share.
type variableGroupProjectShareModel struct {
	ID              types.String `tfsdk:"id"`
	VariableGroupID types.String `tfsdk:"variable_group_id"`
	SourceProjectID types.String `tfsdk:"source_project_id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
}

// pollTiming is the interval and timeout of a wait; zero is the retry package's default.
func (r *VariableGroupProjectShareResource) pollTiming() (interval, timeout time.Duration) {
	return r.pollInterval, r.pollTimeout
}

func (r *VariableGroupProjectShareResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_variable_group_project_share"
}

func (r *VariableGroupProjectShareResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Shares an existing variable group with one more Azure DevOps project, and stops sharing it when destroyed. " +
			"The organisation must allow variable groups to be shared; the service refuses the request otherwise.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the share, in the format `variable_group_id/project_id`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"variable_group_id": schema.StringAttribute{
				Required:      true,
				Description:   "The numeric ID of the variable group to share.",
				PlanModifiers: requiresReplace,
				Validators: []validator.String{
					stringvalidator.RegexMatches(variableGroupProjectShareGroupIDPattern, "must be a positive integer"),
				},
			},
			"source_project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of a project that already holds the variable group. Its name and description are read there to build the share.",
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project to share the variable group with.",
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the variable group in the project it is shared with.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				Computed:      true,
				Description:   "The description of the variable group in the project it is shared with.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *VariableGroupProjectShareResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// ValidateConfig rejects sharing a variable group with the project it is read from: the service
// already holds that reference, and a later destroy would then delete the group itself.
func (r *VariableGroupProjectShareResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var source, target types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("source_project_id"), &source)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &target)...)
	if resp.Diagnostics.HasError() || source.IsNull() || source.IsUnknown() || target.IsNull() || target.IsUnknown() {
		return
	}
	if strings.EqualFold(source.ValueString(), target.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("project_id"), "Cannot share a variable group with its own project",
			"project_id must differ from source_project_id: the variable group already belongs to that project.")
	}
}

func (r *VariableGroupProjectShareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan variableGroupProjectShareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groupID, err := strconv.Atoi(plan.VariableGroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid variable_group_id", err.Error())
		return
	}
	source, target := plan.SourceProjectID.ValueString(), plan.ProjectID.ValueString()
	targetID, err := uuid.Parse(target)
	if err != nil {
		resp.Diagnostics.AddError("Invalid project_id", err.Error())
		return
	}

	group, err := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{GroupId: &groupID, Project: &source})
	if err != nil {
		resp.Diagnostics.AddError("Error reading the variable group to share",
			fmt.Sprintf("reading variable group %d in project %s: %v", groupID, source, err))
		return
	}
	if group == nil || group.Id == nil {
		resp.Diagnostics.AddError("Variable group not found",
			fmt.Sprintf("variable group %d does not exist in source_project_id %s", groupID, source))
		return
	}

	existing, err := r.readShare(ctx, groupID, target)
	if err != nil {
		resp.Diagnostics.AddError("Error checking the variable group's projects",
			fmt.Sprintf("reading variable group %d in project %s: %v", groupID, target, err))
		return
	}
	if existing != nil {
		resp.Diagnostics.AddError("Variable group is already shared with the project",
			fmt.Sprintf("variable group %d is already in project %s; import it with `%s/%d/%s` instead", groupID, target, source, groupID, target))
		return
	}

	err = r.client.TaskAgentClient.ShareVariableGroup(ctx, taskagent.ShareVariableGroupArgs{
		VariableGroupId: &groupID,
		VariableGroupProjectReferences: &[]taskagent.VariableGroupProjectReference{{
			Name:             converter.String(converter.ToString(group.Name, "")),
			Description:      converter.String(converter.ToString(group.Description, "")),
			ProjectReference: &taskagent.ProjectReference{Id: &targetID},
		}},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error sharing the variable group",
			fmt.Sprintf("sharing variable group %d with project %s: %v", groupID, target, err))
		return
	}

	// The share is not visible in the target project at once: build the state from the project's
	// own view of the group, once it reads back.
	shared, err := r.waitForShare(ctx, groupID, target, true)
	if err != nil {
		resp.Diagnostics.AddError("Error waiting for the variable group share", err.Error())
		return
	}
	plan.ID = types.StringValue(variableGroupProjectShareID(groupID, target))
	plan.Name = types.StringValue(converter.ToString(shared.Name, ""))
	plan.Description = types.StringValue(converter.ToString(shared.Description, ""))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VariableGroupProjectShareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state variableGroupProjectShareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groupID, err := strconv.Atoi(state.VariableGroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid variable_group_id in state", err.Error())
		return
	}
	target := state.ProjectID.ValueString()

	shared, err := r.readShare(ctx, groupID, target)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the variable group share",
			fmt.Sprintf("reading variable group %d in project %s: %v", groupID, target, err))
		return
	}
	if shared == nil {
		log.Printf("[INFO] betterado_variable_group_project_share: variable group %d is no longer in project %s; removing from state", groupID, target)
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(variableGroupProjectShareID(groupID, target))
	state.Name = types.StringValue(converter.ToString(shared.Name, ""))
	state.Description = types.StringValue(converter.ToString(shared.Description, ""))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never reached: every argument forces a new share.
func (r *VariableGroupProjectShareResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update is not supported", "every argument of a variable group share forces a new share; this is a provider bug")
}

func (r *VariableGroupProjectShareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state variableGroupProjectShareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groupID, err := strconv.Atoi(state.VariableGroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid variable_group_id in state", err.Error())
		return
	}
	target := state.ProjectID.ValueString()

	shared, err := r.readShare(ctx, groupID, target)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the variable group share before removing it",
			fmt.Sprintf("reading variable group %d in project %s: %v", groupID, target, err))
		return
	}
	if shared == nil {
		return // already gone
	}
	// Removing the last project reference deletes the variable group itself. When the reference this
	// resource holds is the only one left, the group is no longer shared: leave it alone.
	if refs := shared.VariableGroupProjectReferences; refs != nil && len(*refs) <= 1 {
		resp.Diagnostics.AddWarning("Variable group left in place",
			fmt.Sprintf("project %s holds the only remaining reference to variable group %d, so it is no longer shared; "+
				"removing the reference would delete the group. The share is dropped from state only.", target, groupID))
		return
	}

	err = r.client.TaskAgentClient.DeleteVariableGroup(ctx, taskagent.DeleteVariableGroupArgs{
		ProjectIds: &[]string{target},
		GroupId:    &groupID,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error removing the variable group share",
			fmt.Sprintf("removing variable group %d from project %s: %v", groupID, target, err))
		return
	}
	if _, err := r.waitForShare(ctx, groupID, target, false); err != nil {
		resp.Diagnostics.AddError("Error waiting for the variable group share to go", err.Error())
	}
}

// ImportState reads an id of the form <source_project_id>/<variable_group_id>/<project_id>.
func (r *VariableGroupProjectShareResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	source, groupID, target, err := variableGroupProjectShareParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("source_project_id"), source)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("variable_group_id"), strconv.Itoa(groupID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), target)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), variableGroupProjectShareID(groupID, target))...)
}

// readShare reads the variable group as project sees it. It returns nil when the project does not
// hold the group: the service answers a missing group with 404 or with a null body.
func (r *VariableGroupProjectShareResource) readShare(ctx context.Context, groupID int, project string) (*taskagent.VariableGroup, error) {
	group, err := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{GroupId: &groupID, Project: &project})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if group == nil || group.Id == nil {
		return nil, nil
	}
	return group, nil
}

// waitForShare polls until the project holds the group (present true) or no longer does (false),
// because the service can serve the old state for a few seconds after a write. When present, the
// group as the project sees it is returned.
func (r *VariableGroupProjectShareResource) waitForShare(ctx context.Context, groupID int, project string, present bool) (*taskagent.VariableGroup, error) {
	interval, timeout := r.pollTiming()
	state := "appear in"
	if !present {
		state = "disappear from"
	}
	group, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("variable group %d to %s project %s", groupID, state, project),
		Timeout:  retry.Or(timeout, variableGroupProjectSharePollTimeout),
		Interval: interval,
	}, func(ctx context.Context) (*taskagent.VariableGroup, bool, error) {
		group, err := r.readShare(ctx, groupID, project)
		if err != nil {
			return nil, false, fmt.Errorf("reading variable group %d in project %s: %w", groupID, project, err)
		}
		return group, (group != nil) == present, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("variable group %d did not %s project %s within %s", groupID, state, project, t.Timeout)
		})
	}
	return group, nil
}

func variableGroupProjectShareID(groupID int, project string) string {
	return fmt.Sprintf("%d/%s", groupID, project)
}

// variableGroupProjectShareParseImportID splits <source_project_id>/<variable_group_id>/<project_id>.
func variableGroupProjectShareParseImportID(id string) (source string, groupID int, target string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != variableGroupProjectShareImportParts {
		return "", 0, "", fmt.Errorf("expected an id of the form <source_project_id>/<variable_group_id>/<project_id>, got %q", id)
	}
	if !variableGroupUUIDPattern.MatchString(parts[0]) {
		return "", 0, "", fmt.Errorf("the source project id %q is not a UUID", parts[0])
	}
	if !variableGroupProjectShareGroupIDPattern.MatchString(parts[1]) {
		return "", 0, "", fmt.Errorf("the variable group id %q is not a positive integer", parts[1])
	}
	if !variableGroupUUIDPattern.MatchString(parts[2]) {
		return "", 0, "", fmt.Errorf("the project id %q is not a UUID", parts[2])
	}
	groupID, err = strconv.Atoi(parts[1])
	if err != nil {
		return "", 0, "", fmt.Errorf("the variable group id %q: %w", parts[1], err)
	}
	return parts[0], groupID, parts[2], nil
}

// variableGroupProjectSharePollTimeout bounds how long a write waits for the share to show.
const variableGroupProjectSharePollTimeout = 5 * time.Minute
