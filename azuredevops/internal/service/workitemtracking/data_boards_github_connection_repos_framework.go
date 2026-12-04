package workitemtracking

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BoardsGithubConnectionReposDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BoardsGithubConnectionReposDataSource)(nil)
)

// BoardsGithubConnectionReposDataSource is the framework implementation of the betterado_boards_github_connection_repos data source.
type BoardsGithubConnectionReposDataSource struct {
	client *client.AggregatedClient
}

// NewBoardsGithubConnectionReposDataSource returns a new datasource.DataSource for betterado_boards_github_connection_repos.
func NewBoardsGithubConnectionReposDataSource() datasource.DataSource {
	return &BoardsGithubConnectionReposDataSource{}
}

// boardsGithubConnectionReposDataModel is the model of the betterado_boards_github_connection_repos data source.
type boardsGithubConnectionReposDataModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	ConnectionID types.String `tfsdk:"connection_id"`
	Repositories types.List   `tfsdk:"repositories"`
}

// boardsGithubRepoAttrTypes is the attribute type map of one element of `repositories`.
var boardsGithubRepoAttrTypes = map[string]attr.Type{
	"url":           types.StringType,
	"error_message": types.StringType,
}

func (d *BoardsGithubConnectionReposDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_boards_github_connection_repos"
}

func (d *BoardsGithubConnectionReposDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the GitHub repositories attached to an Azure Boards GitHub connection of a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source: `<project_id>/<connection_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the connection belongs to.",
				Validators:  []validator.String{stringvalidator.RegexMatches(witMiscUUIDRegexp, witMiscUUIDMessage)},
			},
			"connection_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Boards GitHub connection.",
				Validators:  []validator.String{stringvalidator.RegexMatches(witMiscUUIDRegexp, witMiscUUIDMessage)},
			},
			"repositories": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The repositories attached to the connection.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"url":           schema.StringAttribute{Computed: true, Description: "The web URL of the repository."},
						"error_message": schema.StringAttribute{Computed: true, Description: "The error the service reports for the repository, empty when there is none."},
					},
				},
			},
		},
	}
}

func (d *BoardsGithubConnectionReposDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BoardsGithubConnectionReposDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_boards_github_connection_repos data source Read: provider client not configured")
		return
	}
	var model boardsGithubConnectionReposDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := model.ProjectID.ValueString()
	connection, err := uuid.Parse(model.ConnectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("connection_id"), "Invalid connection ID", err.Error())
		return
	}
	repos, err := boardsGithubListRepos(ctx, d.client.WorkItemTrackingClient, project, connection)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Boards GitHub connection repositories", fmt.Sprintf("GetGithubConnectionRepositories(%s, %s): %v", project, connection, err))
		return
	}

	items := make([]attr.Value, 0, len(repos))
	for _, repo := range repos {
		message := ""
		if repo.ErrorMessage != nil {
			message = *repo.ErrorMessage
		}
		obj, diags := types.ObjectValue(boardsGithubRepoAttrTypes, map[string]attr.Value{
			"url":           types.StringPointerValue(repo.GitHubRepositoryUrl),
			"error_message": types.StringValue(message),
		})
		resp.Diagnostics.Append(diags...)
		items = append(items, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: boardsGithubRepoAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(boardsGithubIDs(project, connection.String()))
	model.Repositories = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
