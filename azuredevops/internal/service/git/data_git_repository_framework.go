package git

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryDataSource{}

	_ datasource.DataSourceWithConfigValidators = &gitRepositoryDataSource{}
)

// gitRepositoryDataSource is the framework implementation of betterado_git_repository (data source).
type gitRepositoryDataSource struct {
	client *client.AggregatedClient
}

// NewGitRepositoryDataSource returns a new framework data source.
func NewGitRepositoryDataSource() datasource.DataSource {
	return &gitRepositoryDataSource{}
}

// gitRepositoryDataModel is the tfsdk model for the data source.
type gitRepositoryDataModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	Name          types.String `tfsdk:"name"`
	DefaultBranch types.String `tfsdk:"default_branch"`
	IsFork        types.Bool   `tfsdk:"is_fork"`
	RemoteURL     types.String `tfsdk:"remote_url"`
	Size          types.Int64  `tfsdk:"size"`
	SSHURL        types.String `tfsdk:"ssh_url"`
	URL           types.String `tfsdk:"url"`
	WebURL        types.String `tfsdk:"web_url"`
	Disabled      types.Bool   `tfsdk:"disabled"`

	RepositoryID       types.String `tfsdk:"repository_id"`
	ProjectName        types.String `tfsdk:"project_name"`
	IsInMaintenance    types.Bool   `tfsdk:"is_in_maintenance"`
	ValidRemoteURLs    types.List   `tfsdk:"valid_remote_urls"`
	ParentRepositoryID types.String `tfsdk:"parent_repository_id"`
	ParentRepository   types.Object `tfsdk:"parent_repository"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *gitRepositoryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *gitRepositoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a Git repository in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the repository.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the repository belongs to.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the git repository. Exactly one of `name` and `repository_id` must be set.",
			},
			"repository_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the git repository. Exactly one of `name` and `repository_id` must be set.",
			},
			"project_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the project the repository belongs to.",
			},
			"is_in_maintenance": schema.BoolAttribute{
				Computed:    true,
				Description: "True if the repository is in maintenance.",
			},
			"valid_remote_urls": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The clone URLs the service accepts for the repository.",
			},
			"parent_repository_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the repository this repository was forked from. Null when the repository is not a fork.",
			},
			"parent_repository": schema.SingleNestedAttribute{
				Computed:    true,
				Description: parentRepositoryDescription,
				Attributes:  parentRepositoryDataSourceAttributes(),
			},
			"default_branch": schema.StringAttribute{
				Computed:    true,
				Description: "The ref of the default branch.",
			},
			"is_fork": schema.BoolAttribute{
				Computed:    true,
				Description: "True if the repository was created as a fork.",
			},
			"remote_url": schema.StringAttribute{
				Computed:    true,
				Description: "Git HTTPS clone URL.",
			},
			"size": schema.Int64Attribute{
				Computed:    true,
				Description: "Size of the repository in bytes.",
			},
			"ssh_url": schema.StringAttribute{
				Computed:    true,
				Description: "Git SSH clone URL.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "REST API URL for the repository.",
			},
			"web_url": schema.StringAttribute{
				Computed:    true,
				Description: "Web URL for the repository.",
			},
			"disabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the repository is disabled.",
			},
		},
	}
}

// ConfigValidators requires exactly one lookup input.
func (d *gitRepositoryDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("name"), path.MatchRoot("repository_id")),
	}
}

// parentRepositoryDataSourceAttributes builds the computed parent_repository attributes.
func parentRepositoryDataSourceAttributes() map[string]schema.Attribute {
	attrs := make(map[string]schema.Attribute, len(parentRepositoryAttrTypes))
	for name, t := range parentRepositoryAttrTypes {
		desc := parentRepositoryDescriptions[name]
		if t == types.BoolType {
			attrs[name] = schema.BoolAttribute{Computed: true, Description: desc}
			continue
		}
		attrs[name] = schema.StringAttribute{Computed: true, Description: desc}
	}
	return attrs
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *gitRepositoryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *gitRepositoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config gitRepositoryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	repo, ok := d.lookupRepository(ctx, config, &resp.Diagnostics)
	if !ok {
		return
	}

	state := flattenGitRepositoryData(repo, projectID)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// lookupRepository finds the repository by id or by name and reports the failure on
// diags when there is none.
func (d *gitRepositoryDataSource) lookupRepository(ctx context.Context, config gitRepositoryDataModel, diags *diag.Diagnostics) (*git.GitRepository, bool) {
	name := config.Name.ValueString()
	repoID := config.RepositoryID.ValueString()
	projectID := config.ProjectID.ValueString()

	var repos *[]git.GitRepository
	var err error
	if repoID != "" {
		var repo *git.GitRepository
		repo, err = gitRepositoryRead(ctx, d.client, repoID, "", projectID)
		if err == nil && repo != nil {
			repos = &[]git.GitRepository{*repo}
		}
		name = repoID
	} else {
		repos, err = getGitRepositoriesByNameAndProject(ctx, d.client, name, projectID, true, false)
	}
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			tflog.Warn(ctx, fmt.Sprintf("Git repository %s not found in project %s", name, projectID))
			diags.AddError(
				"Repository not found",
				fmt.Sprintf("Repository with name %s does not exist in project %s", name, projectID),
			)
			return nil, false
		}
		diags.AddError("Failed to find repositories", fmt.Sprintf("Error: %v", err))
		return nil, false
	}
	if repos == nil || len(*repos) == 0 {
		diags.AddError(
			"Repository not found",
			fmt.Sprintf("Repository with name %s does not exist in project %s", name, projectID),
		)
		return nil, false
	}
	if len(*repos) > 1 {
		diags.AddError(
			"Multiple repositories found",
			fmt.Sprintf("Multiple repositories with name %s found in project %s", name, projectID),
		)
		return nil, false
	}
	return &(*repos)[0], true
}

// flattenGitRepositoryData maps an API repository to the data source model.
func flattenGitRepositoryData(repo *git.GitRepository, projectID string) gitRepositoryDataModel {
	state := gitRepositoryDataModel{
		ID:               types.StringValue(repo.Id.String()),
		RepositoryID:     types.StringValue(repo.Id.String()),
		ProjectID:        types.StringValue(projectID),
		Name:             types.StringValue(converter.ToString(repo.Name, "")),
		DefaultBranch:    types.StringValue(converter.ToString(repo.DefaultBranch, "")),
		IsFork:           types.BoolValue(converter.ToBool(repo.IsFork, false)),
		RemoteURL:        types.StringValue(converter.ToString(repo.RemoteUrl, "")),
		SSHURL:           types.StringValue(converter.ToString(repo.SshUrl, "")),
		URL:              types.StringValue(converter.ToString(repo.Url, "")),
		WebURL:           types.StringValue(converter.ToString(repo.WebUrl, "")),
		Disabled:         types.BoolValue(converter.ToBool(repo.IsDisabled, false)),
		ProjectName:      repositoryProjectName(repo),
		IsInMaintenance:  types.BoolValue(converter.ToBool(repo.IsInMaintenance, false)),
		ValidRemoteURLs:  flattenValidRemoteURLs(repo.ValidRemoteUrls),
		ParentRepository: flattenParentRepository(repo.ParentRepository),
	}
	state.ParentRepositoryID = types.StringNull()
	if repo.ParentRepository != nil && repo.ParentRepository.Id != nil {
		state.ParentRepositoryID = types.StringValue(repo.ParentRepository.Id.String())
	}
	if repo.Size != nil {
		state.Size = types.Int64Value(int64(*repo.Size))
	} else {
		state.Size = types.Int64Value(0)
	}
	return state
}
