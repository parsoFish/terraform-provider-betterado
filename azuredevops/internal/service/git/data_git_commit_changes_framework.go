package git

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitCommitChangesDataSource{}
	_ datasource.DataSourceWithConfigure = &gitCommitChangesDataSource{}
)

// NewGitCommitChangesDataSource returns the framework data source betterado_git_commit_changes.
func NewGitCommitChangesDataSource() datasource.DataSource {
	return &gitCommitChangesDataSource{}
}

type gitCommitChangesDataSource struct {
	client *client.AggregatedClient
}

type gitCommitChangesDataModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	RepositoryID types.String `tfsdk:"repository_id"`
	CommitID     types.String `tfsdk:"commit_id"`
	ChangeCounts types.Map    `tfsdk:"change_counts"`
	Changes      types.List   `tfsdk:"changes"`
}

type gitCommitChangeModel struct {
	ChangeType       types.String `tfsdk:"change_type"`
	Path             types.String `tfsdk:"path"`
	OriginalPath     types.String `tfsdk:"original_path"`
	IsFolder         types.Bool   `tfsdk:"is_folder"`
	GitObjectType    types.String `tfsdk:"git_object_type"`
	ObjectID         types.String `tfsdk:"object_id"`
	OriginalObjectID types.String `tfsdk:"original_object_id"`
}

var gitCommitChangeAttrTypes = map[string]attr.Type{
	"change_type":        types.StringType,
	"path":               types.StringType,
	"original_path":      types.StringType,
	"is_folder":          types.BoolType,
	"git_object_type":    types.StringType,
	"object_id":          types.StringType,
	"original_object_id": types.StringType,
}

// gitCommitChangeWire is the part of one change the service returns that the data source exposes.
// The SDK types the change list as untyped values, so each entry is decoded from its JSON form.
type gitCommitChangeWire struct {
	ChangeType   string `json:"changeType"`
	OriginalPath string `json:"originalPath"`
	Item         struct {
		Path             string `json:"path"`
		IsFolder         bool   `json:"isFolder"`
		GitObjectType    string `json:"gitObjectType"`
		ObjectID         string `json:"objectId"`
		OriginalObjectID string `json:"originalObjectId"`
	} `json:"item"`
}

func (d *gitCommitChangesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_commit_changes"
}

func (d *gitCommitChangesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the paths a commit of a Git repository changed in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The ID of the data source: `<repository_id>/<commit_id>`."},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project the repository belongs to. Required when `repository_id` is a repository name.",
			},
			"repository_id": schema.StringAttribute{Required: true, Description: "The ID of the Git repository."},
			"commit_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (SHA-1) of the commit.",
				Validators:  gitCommitIDValidators(),
			},
			"change_counts": schema.MapAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "The number of changes of each type (`Add`, `Edit`, `Delete`, ...) in the commit.",
			},
			"changes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every change of the commit, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"change_type":        schema.StringAttribute{Computed: true, Description: "The type of change, for example `add`, `edit`, `delete` or `rename`."},
					"path":               schema.StringAttribute{Computed: true, Description: "The path of the changed item after the change."},
					"original_path":      schema.StringAttribute{Computed: true, Description: "The path of the item before a rename. Empty when the item was not renamed."},
					"is_folder":          schema.BoolAttribute{Computed: true, Description: "True when the item is a folder."},
					"git_object_type":    schema.StringAttribute{Computed: true, Description: "The Git object type of the item, for example `blob` or `tree`."},
					"object_id":          schema.StringAttribute{Computed: true, Description: "The object ID of the item after the change. Empty for a deletion."},
					"original_object_id": schema.StringAttribute{Computed: true, Description: "The object ID of the item before the change. Empty for an addition."},
				}},
			},
		},
	}
}

func (d *gitCommitChangesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitCommitDataSourceClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitCommitChangesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitCommitChangesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repositoryID := config.RepositoryID.ValueString()
	commitID := config.CommitID.ValueString()
	counts, changes, err := gitCommitListChanges(ctx, d.client.GitReposClient, config.ProjectID.ValueString(), repositoryID, commitID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Commit not found",
				fmt.Sprintf("Commit %s was not found in repository %s: %v", commitID, repositoryID, err))
			return
		}
		resp.Diagnostics.AddError("Error reading commit changes",
			fmt.Sprintf("Reading changes of commit %s of repository %s: %v", commitID, repositoryID, err))
		return
	}

	state := config
	state.ID = types.StringValue(repositoryID + "/" + commitID)
	var diags diag.Diagnostics
	state.ChangeCounts, diags = types.MapValueFrom(ctx, types.Int64Type, counts)
	resp.Diagnostics.Append(diags...)
	state.Changes, diags = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: gitCommitChangeAttrTypes}, changes)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// gitCommitListChanges reads every change of a commit, page by page, with the per-type counts the
// service reports on the first page.
func gitCommitListChanges(ctx context.Context, c git.Client, project, repositoryID, commitID string) (map[string]int64, []gitCommitChangeModel, error) {
	counts := map[string]int64{}
	changes := []gitCommitChangeModel{}
	for page := 0; page < gitCommitMaxPages; page++ {
		args := git.GetChangesArgs{
			CommitId:     converter.String(commitID),
			RepositoryId: converter.String(repositoryID),
			Top:          converter.Int(gitCommitPageSize),
			Skip:         converter.Int(len(changes)),
		}
		if project != "" {
			args.Project = converter.String(project)
		}
		got, err := c.GetChanges(ctx, args)
		if err != nil {
			return nil, nil, err
		}
		if got == nil {
			return counts, changes, nil
		}
		if page == 0 && got.ChangeCounts != nil {
			for k, v := range *got.ChangeCounts {
				counts[k] = int64(v)
			}
		}
		if got.Changes == nil || len(*got.Changes) == 0 {
			return counts, changes, nil
		}
		for _, raw := range *got.Changes {
			m, err := gitCommitDecodeChange(raw)
			if err != nil {
				return nil, nil, err
			}
			changes = append(changes, m)
		}
	}
	return nil, nil, fmt.Errorf("commit %s still returned changes after %d pages", commitID, gitCommitMaxPages)
}

// gitCommitDecodeChange converts one untyped change from the SDK into the data source's model.
func gitCommitDecodeChange(raw interface{}) (gitCommitChangeModel, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return gitCommitChangeModel{}, fmt.Errorf("encoding a change: %w", err)
	}
	var w gitCommitChangeWire
	if err := json.Unmarshal(b, &w); err != nil {
		return gitCommitChangeModel{}, fmt.Errorf("decoding a change: %w", err)
	}
	return gitCommitChangeModel{
		ChangeType:       types.StringValue(w.ChangeType),
		Path:             types.StringValue(w.Item.Path),
		OriginalPath:     types.StringValue(w.OriginalPath),
		IsFolder:         types.BoolValue(w.Item.IsFolder),
		GitObjectType:    types.StringValue(w.Item.GitObjectType),
		ObjectID:         types.StringValue(w.Item.ObjectID),
		OriginalObjectID: types.StringValue(w.Item.OriginalObjectID),
	}, nil
}
