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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gitextras"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryLimitedRefCriteriaDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryLimitedRefCriteriaDataSource{}
)

// NewGitRepositoryLimitedRefCriteriaDataSource returns the framework data source betterado_git_repository_limited_ref_criteria.
func NewGitRepositoryLimitedRefCriteriaDataSource() datasource.DataSource {
	return &gitRepositoryLimitedRefCriteriaDataSource{}
}

type gitRepositoryLimitedRefCriteriaDataSource struct {
	client *client.AggregatedClient
}

type gitRepositoryLimitedRefCriteriaDataModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	RepositoryID    types.String `tfsdk:"repository_id"`
	RefExactMatches types.Set    `tfsdk:"ref_exact_matches"`
	RefNamespaces   types.Set    `tfsdk:"ref_namespaces"`
}

func (d *gitRepositoryLimitedRefCriteriaDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_limited_ref_criteria"
}

func (d *gitRepositoryLimitedRefCriteriaDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the ref visibility settings (limited ref criteria) of a Git repository in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The ID of the repository the settings belong to."},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project the repository belongs to.",
			},
			"repository_id": schema.StringAttribute{Required: true, Description: "The ID of the Git repository."},
			"ref_exact_matches": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Full names of the refs that are shown.",
			},
			"ref_namespaces": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Ref prefixes that are shown, each ending in `/`.",
			},
		},
	}
}

func (d *gitRepositoryLimitedRefCriteriaDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitCommitDataSourceClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitRepositoryLimitedRefCriteriaDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitRepositoryLimitedRefCriteriaDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	repositoryID := config.RepositoryID.ValueString()
	args := gitextras.GetLimitedRefCriteriaArgs{RepositoryID: converter.String(repositoryID)}
	if p := config.ProjectID.ValueString(); p != "" {
		args.Project = converter.String(p)
	}
	got, err := d.client.GitExtrasClient.GetLimitedRefCriteria(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Repository not found", fmt.Sprintf("Repository %s was not found: %v", repositoryID, err))
			return
		}
		resp.Diagnostics.AddError("Error reading the ref visibility of the repository",
			fmt.Sprintf("Reading limited ref criteria of repository %s: %v", repositoryID, err))
		return
	}

	state := config
	state.ID = types.StringValue(repositoryID)
	exact := got.RefExactMatches
	if exact == nil {
		exact = []string{}
	}
	namespaces := got.RefNamespaces
	if namespaces == nil {
		namespaces = []string{}
	}
	var diags diag.Diagnostics
	state.RefExactMatches, diags = types.SetValueFrom(ctx, types.StringType, exact)
	resp.Diagnostics.Append(diags...)
	state.RefNamespaces, diags = types.SetValueFrom(ctx, types.StringType, namespaces)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
