package tfvc

// resource_tfvc_branch_framework.go — terraform-plugin-framework implementation
// of betterado_tfvc_branch. The REST API has no route that creates or deletes a
// branch: a branch appears when a changeset carries a branch change and goes
// when a changeset deletes it, so Create and Delete each check in a changeset.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ resource.Resource                = (*BranchResource)(nil)
	_ resource.ResourceWithConfigure   = (*BranchResource)(nil)
	_ resource.ResourceWithImportState = (*BranchResource)(nil)
)

// tfvcServerPathPrefix starts every TFVC server path.
const tfvcServerPathPrefix = "$/"

// tfvcBranchSettleTimeout bounds the wait for the service to serve (or stop
// serving) a branch after its changeset (a variable so unit tests can shorten it).
var tfvcBranchSettleTimeout = 2 * time.Minute

var errTfvcBranchStale = errors.New("the service does not yet reflect the branch changeset")

// BranchResource is the resource for betterado_tfvc_branch.
type BranchResource struct {
	client *client.AggregatedClient
}

// NewBranchResource returns the TFVC branch resource.
func NewBranchResource() resource.Resource { return &BranchResource{} }

type tfvcBranchModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Path        types.String `tfsdk:"path"`
	SourcePath  types.String `tfsdk:"source_path"`
	Comment     types.String `tfsdk:"comment"`
	ChangesetID types.Int64  `tfsdk:"changeset_id"`
	Description types.String `tfsdk:"description"`
	Owner       types.String `tfsdk:"owner"`
	CreatedDate types.String `tfsdk:"created_date"`
	ParentPath  types.String `tfsdk:"parent_path"`
}

func (r *BranchResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_branch"
}

// tfvcServerPathValidator accepts a TFVC server path (`$/Project/Folder`).
type tfvcServerPathValidator struct{}

func (tfvcServerPathValidator) Description(_ context.Context) string {
	return "value must be a TFVC server path starting with $/ and not ending in /"
}

func (v tfvcServerPathValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (tfvcServerPathValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if !strings.HasPrefix(value, tfvcServerPathPrefix) || len(value) == len(tfvcServerPathPrefix) || strings.HasSuffix(value, "/") {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid TFVC server path",
			fmt.Sprintf("%q is not a TFVC server path below the root: expected `$/Project/Folder`", value))
	}
}

func tfvcComputed(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   desc,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func (r *BranchResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Team Foundation Version Control (TFVC) branch. The branch is created by checking in a changeset that branches `source_path` to `path`, and destroyed by checking in a changeset that deletes it: changesets are permanent history, so both leave a changeset behind. " +
			"The project must use the `Tfvc` version control type, and `source_path` must be an existing branch.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The server path of the branch.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The project ID or name the changeset is checked in through. Changing it replaces the branch.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"path": schema.StringAttribute{
				Required:      true,
				Description:   "The server path of the new branch, for example `$/MyProject/Release`. Changing it replaces the branch.",
				Validators:    []validator.String{tfvcServerPathValidator{}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"source_path": schema.StringAttribute{
				Required:      true,
				Description:   "The server path of the existing branch to branch from. Changing it replaces the branch. After an import it is the parent branch the service reports.",
				Validators:    []validator.String{tfvcServerPathValidator{}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"comment": schema.StringAttribute{
				Optional:    true,
				Description: "The comment of the changeset that creates the branch. It is not read back from the service.",
			},
			"changeset_id": schema.Int64Attribute{
				Computed:      true,
				Description:   "The number of the changeset that created the branch. Not known after an import.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"description":  tfvcComputed("The description of the branch."),
			"owner":        tfvcComputed("The display name of the owner of the branch."),
			"created_date": tfvcComputed("When the branch was created, RFC 3339."),
			"parent_path":  tfvcComputed("The server path of the parent branch the service reports."),
		},
	}
}

func (r *BranchResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	agg, diags := tfvcClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = agg
}

func (r *BranchResource) tfvcClient(resp interface{ AddError(string, string) }, op string) tfvc.Client {
	if r.client == nil || r.client.TfvcClient == nil {
		resp.AddError("Client not configured", "betterado_tfvc_branch "+op+": provider client not configured")
		return nil
	}
	return r.client.TfvcClient
}

func (r *BranchResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := tfvcCheckServerPath(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("path"), req.ID)...)
}

// tfvcCheckServerPath reports why a string is not a TFVC server path.
func tfvcCheckServerPath(p string) error {
	if !strings.HasPrefix(p, tfvcServerPathPrefix) || len(p) == len(tfvcServerPathPrefix) || strings.HasSuffix(p, "/") {
		return fmt.Errorf("%q is not a TFVC server path below the root: expected `$/Project/Folder`", p)
	}
	return nil
}

// tfvcOptionalString returns a pointer to the value, nil when it is not set.
func tfvcOptionalString(s types.String) *string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	v := s.ValueString()
	return &v
}

// tfvcGetBranch reads one branch; found is false when the service does not
// serve it or serves it as deleted.
func tfvcGetBranch(ctx context.Context, tc tfvc.Client, project *string, branchPath string) (*git.TfvcBranch, bool, error) {
	includeParent := true
	branch, err := tc.GetBranch(ctx, tfvc.GetBranchArgs{Path: &branchPath, Project: project, IncludeParent: &includeParent})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if branch == nil || branch.Path == nil || (branch.IsDeleted != nil && *branch.IsDeleted) {
		return nil, false, nil
	}
	return branch, true, nil
}

// tfvcCheckIn checks in one change and returns the number of the changeset.
func tfvcCheckIn(ctx context.Context, tc tfvc.Client, project *string, change git.TfvcChange, comment string) (int, error) {
	ref, err := tc.CreateChangeset(ctx, tfvc.CreateChangesetArgs{
		Project: project,
		Changeset: &git.TfvcChangeset{
			Changes: &[]git.TfvcChange{change},
			Comment: &comment,
		},
	})
	if err != nil {
		return 0, err
	}
	if ref == nil || ref.ChangesetId == nil {
		return 0, errors.New("the service accepted the changeset but returned no changeset number")
	}
	return *ref.ChangesetId, nil
}

// tfvcBranchSettle polls the branch until the service serves it (want true) or
// stops serving it (want false).
func tfvcBranchSettle(ctx context.Context, tc tfvc.Client, project *string, branchPath string, want bool) (*git.TfvcBranch, error) {
	var settled *git.TfvcBranch
	err := utils.RetryOnCondition(ctx, tfvcBranchSettleTimeout, func() error {
		branch, found, err := tfvcGetBranch(ctx, tc, project, branchPath)
		if err != nil {
			return err
		}
		if found != want {
			return errTfvcBranchStale
		}
		settled = branch
		return nil
	}, func(err error) bool { return errors.Is(err, errTfvcBranchStale) })
	return settled, err
}

// tfvcApplyBranch copies what the service serves onto the model.
func tfvcApplyBranch(model *tfvcBranchModel, branch *git.TfvcBranch) error {
	view, diags := tfvcFlattenBranch(branch)
	if diags.HasError() {
		return fmt.Errorf("reading the branch the service returned: %s", diags.Errors()[0].Detail())
	}
	model.ID = view.Path
	model.Description = view.Description
	model.CreatedDate = view.CreatedDate
	model.ParentPath = view.ParentPath
	model.Owner = types.StringNull()
	if branch.Owner != nil {
		model.Owner = tfvcString(branch.Owner.DisplayName)
	}
	// An import has no configured source: the parent the service reports stands in.
	if model.SourcePath.IsNull() || model.SourcePath.IsUnknown() {
		model.SourcePath = view.ParentPath
	}
	if model.ChangesetID.IsUnknown() {
		model.ChangesetID = types.Int64Null()
	}
	return nil
}

func (r *BranchResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	tc := r.tfvcClient(&resp.Diagnostics, "Create")
	if tc == nil {
		return
	}
	var plan tfvcBranchModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := tfvcOptionalString(plan.ProjectID)
	branchPath := plan.Path.ValueString()
	source := plan.SourcePath.ValueString()

	// An existing branch must be imported, not silently taken over.
	if _, found, err := tfvcGetBranch(ctx, tc, project, branchPath); err != nil {
		resp.Diagnostics.AddError("Error checking for an existing TFVC branch", err.Error())
		return
	} else if found {
		resp.Diagnostics.AddError("TFVC branch already exists", fmt.Sprintf("the branch %s already exists: import it with `terraform import`", branchPath))
		return
	}

	comment := fmt.Sprintf("Branch %s to %s", source, branchPath)
	if !plan.Comment.IsNull() && !plan.Comment.IsUnknown() {
		comment = plan.Comment.ValueString()
	}
	changeType := git.VersionControlChangeTypeValues.Branch
	changesetID, err := tfvcCheckIn(ctx, tc, project, git.TfvcChange{
		ChangeType:       &changeType,
		Item:             map[string]interface{}{"path": branchPath},
		SourceServerItem: &source,
		MergeSources:     &[]git.TfvcMergeSource{{ServerItem: &source, IsRename: boolPtr(false)}},
	}, comment)
	if err != nil {
		resp.Diagnostics.AddError("Error creating TFVC branch", err.Error())
		return
	}

	branch, err := tfvcBranchSettle(ctx, tc, project, branchPath, true)
	if err != nil {
		resp.Diagnostics.AddError("TFVC branch not visible after its changeset",
			fmt.Sprintf("changeset %d was checked in but %s is not served as a branch: %s. The source must be an existing branch, not a plain folder.", changesetID, branchPath, err))
		return
	}
	plan.ChangesetID = types.Int64Value(int64(changesetID))
	if err := tfvcApplyBranch(&plan, branch); err != nil {
		resp.Diagnostics.AddError("Error reading TFVC branch", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func boolPtr(b bool) *bool { return &b }

func (r *BranchResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	tc := r.tfvcClient(&resp.Diagnostics, "Read")
	if tc == nil {
		return
	}
	var state tfvcBranchModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	branch, found, err := tfvcGetBranch(ctx, tc, tfvcOptionalString(state.ProjectID), state.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading TFVC branch", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	if err := tfvcApplyBranch(&state, branch); err != nil {
		resp.Diagnostics.AddError("Error reading TFVC branch", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update only ever changes the comment, which the service does not hold: every
// other argument replaces the branch.
func (r *BranchResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior tfvcBranchModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	prior.Comment = plan.Comment
	resp.Diagnostics.Append(resp.State.Set(ctx, &prior)...)
}

func (r *BranchResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	tc := r.tfvcClient(&resp.Diagnostics, "Delete")
	if tc == nil {
		return
	}
	var state tfvcBranchModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := tfvcOptionalString(state.ProjectID)
	branchPath := state.Path.ValueString()

	if _, found, err := tfvcGetBranch(ctx, tc, project, branchPath); err != nil {
		resp.Diagnostics.AddError("Error reading TFVC branch before delete", err.Error())
		return
	} else if !found {
		return
	}
	changeType := git.VersionControlChangeTypeValues.Delete
	if _, err := tfvcCheckIn(ctx, tc, project, git.TfvcChange{
		ChangeType: &changeType,
		Item:       map[string]interface{}{"path": branchPath},
	}, "Delete branch "+branchPath); err != nil {
		resp.Diagnostics.AddError("Error deleting TFVC branch", err.Error())
		return
	}
	if _, err := tfvcBranchSettle(ctx, tc, project, branchPath, false); err != nil {
		resp.Diagnostics.AddError("TFVC branch still served after its delete changeset", err.Error())
	}
}
