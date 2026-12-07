package tfvc

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &tfvcFileResource{}
	_ resource.ResourceWithConfigure   = &tfvcFileResource{}
	_ resource.ResourceWithImportState = &tfvcFileResource{}
)

// NewTfvcFileResource is the factory registered with the framework provider.
func NewTfvcFileResource() resource.Resource {
	return &tfvcFileResource{}
}

// tfvcFileResource implements resource.Resource for betterado_tfvc_file.
type tfvcFileResource struct {
	clients *client.AggregatedClient
}

func (r *tfvcFileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_file"
}

func (r *tfvcFileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.clients = tfvcConfigure(req.ProviderData, &resp.Diagnostics)
}

func tfvcFileID(project, filePath string) string {
	return project + "/" + filePath
}

// checkIn checks one change in as a changeset and returns the ID of the changeset. The service answers
// with the changeset it created, so the state is built from that and not from a read, which can still
// return the file as it was.
func (r *tfvcFileResource) checkIn(ctx context.Context, model tfvcFileModel, changeType git.VersionControlChangeType, comment string) (int, error) {
	item := map[string]interface{}{"path": model.Path.ValueString()}
	change := git.TfvcChange{ChangeType: &changeType}
	if changeType != git.VersionControlChangeTypeValues.Delete {
		item["contentMetadata"] = map[string]interface{}{"encoding": model.Encoding.ValueInt64()}
		contentType := git.ItemContentTypeValues.RawText
		change.NewContent = &git.ItemContent{Content: converter.String(model.Content.ValueString()), ContentType: &contentType}
	}
	change.Item = item

	created, err := r.clients.TfvcClient.CreateChangeset(ctx, tfvc.CreateChangesetArgs{
		Project: converter.String(model.ProjectID.ValueString()),
		Changeset: &git.TfvcChangeset{
			Changes: &[]git.TfvcChange{change},
			Comment: converter.String(comment),
		},
	})
	if err != nil {
		return 0, err
	}
	if created == nil || created.ChangesetId == nil {
		return 0, fmt.Errorf("the service accepted the changeset but did not return its ID")
	}
	return *created.ChangesetId, nil
}

func tfvcFileComment(model tfvcFileModel, verb string) string {
	if !model.Comment.IsNull() && !model.Comment.IsUnknown() {
		return model.Comment.ValueString()
	}
	return verb + " " + model.Path.ValueString()
}

// exists reports whether the file is on the server now.
func (r *tfvcFileResource) exists(ctx context.Context, model tfvcFileModel) (bool, error) {
	item, err := r.clients.TfvcClient.GetItem(ctx, tfvc.GetItemArgs{
		Project: converter.String(model.ProjectID.ValueString()),
		Path:    converter.String(model.Path.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return item != nil && !tfvcItemDeleted(item), nil
}

// tfvcItemDeleted tells a deleted item (a delete changeset leaves a record behind) from a present one.
func tfvcItemDeleted(item *git.TfvcItem) bool {
	return item.DeletionId != nil && *item.DeletionId > 0
}

func (r *tfvcFileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var plan tfvcFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	present, err := r.exists(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error checking file existence", fmt.Sprintf("Reading %s: %v", plan.Path.ValueString(), err))
		return
	}
	changeType, verb := git.VersionControlChangeTypeValues.Add, "Add"
	if present {
		if !plan.OverwriteOnCreate.ValueBool() {
			resp.Diagnostics.AddError("File already exists",
				fmt.Sprintf("%s is already in the repository. Set `overwrite_on_create` to `true` to check in an edit, or import it.", plan.Path.ValueString()))
			return
		}
		changeType, verb = git.VersionControlChangeTypeValues.Edit, "Update"
	}

	changesetID, err := r.checkIn(ctx, plan, changeType, tfvcFileComment(plan, verb))
	if err != nil {
		resp.Diagnostics.AddError("Error creating TFVC file", fmt.Sprintf("Checking %s in: %v", plan.Path.ValueString(), err))
		return
	}
	plan.ID = types.StringValue(tfvcFileID(plan.ProjectID.ValueString(), plan.Path.ValueString()))
	plan.ChangesetID = types.Int64Value(int64(changesetID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// tfvcFileGone reports an item the service no longer serves as a file.
func tfvcFileGone(item *git.TfvcItem) bool {
	return item == nil || tfvcItemDeleted(item)
}

func (r *tfvcFileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var state tfvcFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	item, err := r.clients.TfvcClient.GetItem(ctx, tfvc.GetItemArgs{
		Project:        converter.String(state.ProjectID.ValueString()),
		Path:           converter.String(state.Path.ValueString()),
		IncludeContent: converter.Bool(true),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading TFVC file", fmt.Sprintf("Reading %s: %v", state.Path.ValueString(), err))
		return
	}
	if tfvcFileGone(item) {
		resp.State.RemoveResource(ctx)
		return
	}
	if item.IsFolder != nil && *item.IsFolder {
		resp.Diagnostics.AddError("Not a file", fmt.Sprintf("%s is a folder; betterado_tfvc_file manages files.", state.Path.ValueString()))
		return
	}

	state.ID = types.StringValue(tfvcFileID(state.ProjectID.ValueString(), state.Path.ValueString()))
	state.Content = types.StringValue(converter.ToString(item.Content, ""))
	state.ChangesetID = tfvcInt64(item.Version)
	if state.Encoding.IsNull() {
		state.Encoding = tfvcInt64(item.Encoding)
	}
	if state.OverwriteOnCreate.IsNull() {
		state.OverwriteOnCreate = types.BoolValue(false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *tfvcFileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var plan, state tfvcFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.ChangesetID = state.ChangesetID

	// A new comment, encoding or overwrite flag alone changes nothing on the server: the comment belongs to the
	// changeset that wrote the file, and an edit with the same text would only be refused.
	if plan.Content.ValueString() != state.Content.ValueString() || plan.Encoding.ValueInt64() != state.Encoding.ValueInt64() {
		changesetID, err := r.checkIn(ctx, plan, git.VersionControlChangeTypeValues.Edit, tfvcFileComment(plan, "Update"))
		if err != nil {
			resp.Diagnostics.AddError("Error updating TFVC file", fmt.Sprintf("Checking the edit of %s in: %v", plan.Path.ValueString(), err))
			return
		}
		plan.ChangesetID = types.Int64Value(int64(changesetID))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *tfvcFileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var state tfvcFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.checkIn(ctx, state, git.VersionControlChangeTypeValues.Delete, tfvcFileComment(state, "Delete")); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting TFVC file", fmt.Sprintf("Checking the delete of %s in: %v", state.Path.ValueString(), err))
	}
}

// ImportState reads `<project_id>/<path>`: the project holds no slash, the path starts at `$/`.
func (r *tfvcFileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, filePath, ok := strings.Cut(req.ID, "/")
	if !ok || project == "" || !tfvcFilePathRE.MatchString(filePath) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected `<project_id>/<path>` with a server path such as `$/Project/file.txt`, got %q.", req.ID))
		return
	}
	var diags diag.Diagnostics
	diags.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("path"), filePath)...)
	resp.Diagnostics.Append(diags...)
}
