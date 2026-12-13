package workitemtracking

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*WorkItemTagResource)(nil)
	_ resource.ResourceWithConfigure   = (*WorkItemTagResource)(nil)
	_ resource.ResourceWithImportState = (*WorkItemTagResource)(nil)
)

// witTagNameRegexp rejects the two characters Azure DevOps uses to separate tags.
var witTagNameRegexp = regexp.MustCompile(`^[^;,]+$`)

// WorkItemTagResource is the framework implementation of betterado_workitem_tag.
type WorkItemTagResource struct {
	client *client.AggregatedClient
}

// NewWorkItemTagResource returns a new resource.Resource for betterado_workitem_tag.
func NewWorkItemTagResource() resource.Resource {
	return &WorkItemTagResource{}
}

// workItemTagModel is the Terraform state model of betterado_workitem_tag.
type workItemTagModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	LastUpdated types.String `tfsdk:"last_updated"`
}

func (r *WorkItemTagResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_tag"
}

func (r *WorkItemTagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a work item tag definition of an Azure DevOps project: renames it in place and deletes it on destroy. " +
			"Azure DevOps has no API that creates a tag definition: a tag comes into being when a work item is tagged. " +
			"Creating this resource adopts the existing tag of that name (waiting for it to appear), so tag a work item first, " +
			"for instance with the `tags` of a `betterado_workitem`. Destroying the resource deletes the tag definition and removes the tag from every work item that carries it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the tag definition.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the tag belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name": schema.StringAttribute{
				Required: true,
				Description: "The name of the tag. Changing it renames the tag everywhere it is used. " +
					"Tag names are case-insensitive, cannot contain `,` or `;`, and are at most 400 characters long.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(witMiscNonBlankRegexp, witMiscBlankMessage),
					stringvalidator.LengthAtMost(witTagMaxNameLength),
					stringvalidator.RegexMatches(witTagNameRegexp, "a tag name cannot contain ',' or ';'"),
				},
			},
			"last_updated": schema.StringAttribute{
				Computed:    true,
				Description: "When the tag definition was last updated (RFC 3339).",
			},
		},
	}
}

func (r *WorkItemTagResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// witTagStateFrom fills the model from an API tag definition.
func witTagStateFrom(model *workItemTagModel, tag *workitemtracking.WorkItemTagDefinition) error {
	f, err := witTagFlatten(tag)
	if err != nil {
		return err
	}
	model.ID = f.ID
	model.Name = f.Name
	model.LastUpdated = f.LastUpdated
	return nil
}

// Create adopts the tag of that name: Azure DevOps creates tag definitions only
// when a work item is tagged, and shows one a moment after that.
func (r *WorkItemTagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workItemTagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()
	name := plan.Name.ValueString()

	var found *workitemtracking.WorkItemTagDefinition
	err := witMiscPoll(ctx, witMiscPollTimeout, witMiscPollInterval, fmt.Sprintf("tag %q to exist in project %s", name, project), func() (bool, error) {
		tags, listErr := witTagList(ctx, r.client.WorkItemTrackingClient, project)
		if listErr != nil {
			return false, fmt.Errorf("listing tags of project %s: %w", project, listErr)
		}
		found = witTagFind(tags, name)
		return found != nil, nil
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Error adopting work item tag",
			fmt.Sprintf("%v. Azure DevOps creates a tag definition only when a work item is tagged: tag a work item with %q first (for example through the tags of a betterado_workitem) and make this resource depend on it.", err, name),
		)
		return
	}
	if found.Id == nil {
		resp.Diagnostics.AddError("Error adopting work item tag", fmt.Sprintf("the API returned the tag %q without an id", name))
		return
	}

	// The tag exists under another casing: rename it to the casing asked for and
	// take state from the PATCH answer (reads right after a write may still show
	// the old name). Otherwise the listing entry is the tag as asked for.
	settled := found
	if found.Name == nil || *found.Name != name {
		renamed, renameErr := r.rename(ctx, project, *found.Id, name)
		if renameErr != nil {
			resp.Diagnostics.AddError("Error renaming adopted work item tag", renameErr.Error())
			return
		}
		settled, err = r.settledAfterRename(ctx, project, *found.Id, name, renamed)
		if err != nil {
			resp.Diagnostics.AddError("Error adopting work item tag", err.Error())
			return
		}
	}

	if err := witTagStateFrom(&plan, settled); err != nil {
		resp.Diagnostics.AddError("Error adopting work item tag", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WorkItemTagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workItemTagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := state.ProjectID.ValueString()
	id := state.ID.ValueString()

	tag, err := r.client.WorkItemTrackingClient.GetTag(ctx, workitemtracking.GetTagArgs{
		Project:     &project,
		TagIdOrName: &id,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading work item tag", fmt.Sprintf("GetTag(%s): %v", id, err))
		return
	}
	if witTagReadIsStale(state.LastUpdated, tag) {
		// A replica that has not seen the latest write answered: keep what state
		// holds (the next read gets another replica).
		tflog.Debug(ctx, "work item tag read is older than state, keeping state", map[string]any{"id": id})
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}
	if err := witTagStateFrom(&state, tag); err != nil {
		resp.Diagnostics.AddError("Error reading work item tag", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *WorkItemTagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workItemTagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error updating work item tag", fmt.Sprintf("the tag id %q in state is not a UUID: %v", state.ID.ValueString(), err))
		return
	}
	project, name := plan.ProjectID.ValueString(), plan.Name.ValueString()
	renamed, err := r.rename(ctx, project, id, name)
	if err != nil {
		resp.Diagnostics.AddError("Error renaming work item tag", err.Error())
		return
	}
	// State is built from the PATCH answer: reads right after a write come from
	// replicas that may still show the old name for minutes.
	settled, err := r.settledAfterRename(ctx, project, id, name, renamed)
	if err != nil {
		resp.Diagnostics.AddError("Error renaming work item tag", err.Error())
		return
	}
	if err := witTagStateFrom(&plan, settled); err != nil {
		resp.Diagnostics.AddError("Error renaming work item tag", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WorkItemTagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workItemTagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := state.ProjectID.ValueString()
	id := state.ID.ValueString()
	err := r.client.WorkItemTrackingClient.DeleteTag(ctx, workitemtracking.DeleteTagArgs{
		Project:     &project,
		TagIdOrName: &id,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting work item tag", fmt.Sprintf("DeleteTag(%s): %v", id, err))
	}
}

// ImportState accepts "<project id>/<tag id>" or "<project id>/<tag name>".
func (r *WorkItemTagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, ref, ok := strings.Cut(req.ID, "/")
	if !ok || project == "" || ref == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected \"<project id>/<tag id or name>\", got %q", req.ID))
		return
	}
	if !witMiscUUIDRegexp.MatchString(project) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the project in %q must be a project ID (a UUID)", req.ID))
		return
	}
	tags, err := witTagList(ctx, r.client.WorkItemTrackingClient, project)
	if err != nil {
		resp.Diagnostics.AddError("Error importing work item tag", fmt.Sprintf("listing tags of project %s: %v", project, err))
		return
	}
	var tag *workitemtracking.WorkItemTagDefinition
	if id, parseErr := uuid.Parse(ref); parseErr == nil {
		tag = witTagFindByID(tags, id)
	}
	if tag == nil {
		tag = witTagFind(tags, ref)
	}
	if tag == nil || tag.Id == nil {
		resp.Diagnostics.AddError("Error importing work item tag", fmt.Sprintf("project %s has no tag %q", project, ref))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tag.Id.String())...)
}

// rename renames the tag with the given id and returns the definition the service answered with.
func (r *WorkItemTagResource) rename(ctx context.Context, project string, id uuid.UUID, name string) (*workitemtracking.WorkItemTagDefinition, error) {
	idString := id.String()
	tag, err := r.client.WorkItemTrackingClient.UpdateTag(ctx, workitemtracking.UpdateTagArgs{
		Project:     &project,
		TagIdOrName: &idString,
		TagData:     &workitemtracking.WorkItemTagDefinition{Name: &name},
	})
	if err != nil {
		return nil, fmt.Errorf("UpdateTag(%s): %w", idString, err)
	}
	return tag, nil
}

// settledAfterRename returns the tag as the PATCH answered when it carries the
// new name, and otherwise polls GetTag until the new name is read back.
func (r *WorkItemTagResource) settledAfterRename(ctx context.Context, project string, id uuid.UUID, name string, answer *workitemtracking.WorkItemTagDefinition) (*workitemtracking.WorkItemTagDefinition, error) {
	if answer != nil && answer.Id != nil && answer.Name != nil && *answer.Name == name {
		return answer, nil
	}
	return r.awaitName(ctx, project, id, name)
}

// witTagSettledReads is how many consecutive GetTag answers must carry the new
// name before state is built: the service does not read monotonically after a
// rename, so one answer with the new name does not mean the next has it.
const witTagSettledReads = 3

// awaitName polls GetTag (bounded, context-aware) until witTagSettledReads
// consecutive answers show the tag with the given id under the given name, and
// returns the last of them. A stale answer in between restarts the count.
func (r *WorkItemTagResource) awaitName(ctx context.Context, project string, id uuid.UUID, name string) (*workitemtracking.WorkItemTagDefinition, error) {
	idString := id.String()
	var settled *workitemtracking.WorkItemTagDefinition
	matches := 0
	err := witMiscPoll(ctx, witMiscPollTimeout, witMiscPollInterval, fmt.Sprintf("tag %s to be named %q", idString, name), func() (bool, error) {
		tag, getErr := r.client.WorkItemTrackingClient.GetTag(ctx, workitemtracking.GetTagArgs{
			Project:     &project,
			TagIdOrName: &idString,
		})
		if getErr != nil {
			return false, fmt.Errorf("GetTag(%s): %w", idString, getErr)
		}
		if tag == nil || tag.Name == nil || *tag.Name != name {
			matches = 0
			return false, nil
		}
		matches++
		settled = tag
		return matches >= witTagSettledReads, nil
	})
	if err != nil {
		return nil, err
	}
	return settled, nil
}
