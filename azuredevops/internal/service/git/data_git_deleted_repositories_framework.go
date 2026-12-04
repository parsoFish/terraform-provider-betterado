package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitDeletedRepositoriesDataSource{}
	_ datasource.DataSourceWithConfigure = &gitDeletedRepositoriesDataSource{}
)

// NewGitDeletedRepositoriesDataSource returns the betterado_git_deleted_repositories data source.
func NewGitDeletedRepositoriesDataSource() datasource.DataSource {
	return &gitDeletedRepositoriesDataSource{}
}

type gitDeletedRepositoriesDataSource struct {
	client *client.AggregatedClient
}

type gitDeletedRepositoriesModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Name           types.String `tfsdk:"name"`
	RecycleBinOnly types.Bool   `tfsdk:"recycle_bin_only"`
	Repositories   types.List   `tfsdk:"repositories"`
}

// gitDeletedRepositoriesItemAttrTypes is the shape of one entry of repositories.
var gitDeletedRepositoriesItemAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"name":         types.StringType,
	"project_id":   types.StringType,
	"created_date": types.StringType,
	"deleted_date": types.StringType,
	"deleted_by":   types.ObjectType{AttrTypes: gitPullRequestIdentityAttrTypes},
}

func (d *gitDeletedRepositoriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_deleted_repositories"
}

func (d *gitDeletedRepositoriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	identity := schema.SingleNestedAttribute{
		Computed:    true,
		Description: "The identity that deleted the repository. Null when the service does not report one.",
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
			"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
			"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
		},
	}
	resp.Schema = schema.Schema{
		Description: "Lists the deleted Git repositories of a project: the ones that can still be restored from the " +
			"recycle bin and, unless `recycle_bin_only` is set, the ones the service still records as deleted.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The project ID, suffixed with the list that was read."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project to list deleted repositories of.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Only list deleted repositories with this name (case-insensitive).",
			},
			"recycle_bin_only": schema.BoolAttribute{
				Optional: true,
				Description: "When true, list only the repositories that are still in the recycle bin and can be restored. " +
					"When false or unset, list every repository the service records as deleted.",
			},
			"repositories": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The deleted repositories.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, Description: "The ID of the deleted repository."},
						"name":         schema.StringAttribute{Computed: true, Description: "The name the repository had."},
						"project_id":   schema.StringAttribute{Computed: true, Description: "The ID of the project the repository belonged to."},
						"created_date": schema.StringAttribute{Computed: true, Description: "When the repository was created (RFC 3339)."},
						"deleted_date": schema.StringAttribute{Computed: true, Description: "When the repository was deleted (RFC 3339)."},
						"deleted_by":   identity,
					},
				},
			},
		},
	}
}

func (d *gitDeletedRepositoriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *gitDeletedRepositoriesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitDeletedRepositoriesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := config.ProjectID.ValueString()
	if strings.TrimSpace(project) == "" {
		resp.Diagnostics.AddAttributeError(path.Root("project_id"), "Invalid project", "project_id must not be empty.")
		return
	}

	var (
		repos *[]git.GitDeletedRepository
		err   error
	)
	source := "deleted"
	if config.RecycleBinOnly.ValueBool() {
		source = "recycle-bin"
		repos, err = d.client.GitReposClient.GetRecycleBinRepositories(ctx, git.GetRecycleBinRepositoriesArgs{Project: converter.String(project)})
	} else {
		repos, err = d.client.GitReposClient.GetDeletedRepositories(ctx, git.GetDeletedRepositoriesArgs{Project: converter.String(project)})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading deleted repositories", fmt.Sprintf("Reading the %s repositories of project %s: %v", source, project, err))
		return
	}

	items := make([]attr.Value, 0)
	if repos != nil {
		for _, repo := range *repos {
			if !config.Name.IsNull() && !strings.EqualFold(converter.ToString(repo.Name, ""), config.Name.ValueString()) {
				continue
			}
			projectID := ""
			if repo.Project != nil && repo.Project.Id != nil {
				projectID = repo.Project.Id.String()
			}
			id := ""
			if repo.Id != nil {
				id = repo.Id.String()
			}
			obj, diags := types.ObjectValue(gitDeletedRepositoriesItemAttrTypes, map[string]attr.Value{
				"id":           types.StringValue(id),
				"name":         types.StringValue(converter.ToString(repo.Name, "")),
				"project_id":   types.StringValue(projectID),
				"created_date": gitPullRequestTime(repo.CreatedDate),
				"deleted_date": gitPullRequestTime(repo.DeletedDate),
				"deleted_by":   gitPullRequestIdentity(repo.DeletedBy),
			})
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitDeletedRepositoriesItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(project + "#" + source)
	state.Repositories = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
