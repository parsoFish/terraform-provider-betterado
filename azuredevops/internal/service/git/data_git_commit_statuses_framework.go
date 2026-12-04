package git

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitCommitStatusesDataSource{}
	_ datasource.DataSourceWithConfigure = &gitCommitStatusesDataSource{}
)

// NewGitCommitStatusesDataSource returns the framework data source betterado_git_commit_statuses.
func NewGitCommitStatusesDataSource() datasource.DataSource {
	return &gitCommitStatusesDataSource{}
}

type gitCommitStatusesDataSource struct {
	client *client.AggregatedClient
}

type gitCommitStatusesDataModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	RepositoryID types.String `tfsdk:"repository_id"`
	CommitID     types.String `tfsdk:"commit_id"`
	LatestOnly   types.Bool   `tfsdk:"latest_only"`
	Statuses     types.List   `tfsdk:"statuses"`
}

func (d *gitCommitStatusesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_commit_statuses"
}

func (d *gitCommitStatusesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the statuses posted against a commit of a Git repository in Azure DevOps.",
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
			"latest_only": schema.BoolAttribute{
				Optional:    true,
				Description: "Only list the newest status of each context name and genre. Defaults to `false`.",
			},
			"statuses": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The statuses of the commit, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{Attributes: gitCommitStatusAttributes()},
			},
		},
	}
}

func (d *gitCommitStatusesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitCommitDataSourceClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitCommitStatusesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitCommitStatusesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repositoryID := config.RepositoryID.ValueString()
	commitID := config.CommitID.ValueString()
	statuses, err := gitCommitListStatuses(ctx, d.client.GitReposClient, config.ProjectID.ValueString(), repositoryID, commitID, config.LatestOnly.ValueBool())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Commit not found",
				fmt.Sprintf("Commit %s was not found in repository %s: %v", commitID, repositoryID, err))
			return
		}
		resp.Diagnostics.AddError("Error reading commit statuses",
			fmt.Sprintf("Reading statuses of commit %s of repository %s: %v", commitID, repositoryID, err))
		return
	}

	state := config
	state.ID = types.StringValue(repositoryID + "/" + commitID)
	var flattenDiags diag.Diagnostics
	state.Statuses, flattenDiags = gitCommitFlattenStatuses(ctx, statuses)
	resp.Diagnostics.Append(flattenDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
