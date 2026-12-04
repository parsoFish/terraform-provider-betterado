package git

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryForksDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryForksDataSource{}
)

// NewGitRepositoryForksDataSource returns the betterado_git_repository_forks data source.
func NewGitRepositoryForksDataSource() datasource.DataSource {
	return &gitRepositoryForksDataSource{}
}

// gitRepositoryForksDataSource lists the forks of a repository in the organisation.
type gitRepositoryForksDataSource struct {
	client *client.AggregatedClient
}

type gitRepositoryForksDataModel struct {
	ID           types.String `tfsdk:"id"`
	RepositoryID types.String `tfsdk:"repository_id"`
	ProjectID    types.String `tfsdk:"project_id"`
	CollectionID types.String `tfsdk:"collection_id"`
	Forks        types.List   `tfsdk:"forks"`
}

var gitRepositoryForkAttrTypes = map[string]attr.Type{
	"id":            types.StringType,
	"name":          types.StringType,
	"project_id":    types.StringType,
	"project_name":  types.StringType,
	"collection_id": types.StringType,
	"remote_url":    types.StringType,
	"ssh_url":       types.StringType,
	"url":           types.StringType,
	"is_fork":       types.BoolType,
}

func (d *gitRepositoryForksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_forks"
}

func (d *gitRepositoryForksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the forks of a Git repository within the organisation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the parent repository the forks were listed for.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the parent repository.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project that holds the parent repository. Required when `repository_id` is a name.",
			},
			"collection_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the project collection to search for forks. Defaults to the organisation's own collection.",
				Validators:  gitListingUUIDValidators(),
			},
			"forks": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The forks of the repository, empty when it has none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.StringAttribute{Computed: true, Description: "The ID of the fork."},
						"name":          schema.StringAttribute{Computed: true, Description: "The name of the fork."},
						"project_id":    schema.StringAttribute{Computed: true, Description: "The ID of the project that holds the fork."},
						"project_name":  schema.StringAttribute{Computed: true, Description: "The name of the project that holds the fork."},
						"collection_id": schema.StringAttribute{Computed: true, Description: "The ID of the project collection that holds the fork."},
						"remote_url":    schema.StringAttribute{Computed: true, Description: "Git HTTPS clone URL of the fork."},
						"ssh_url":       schema.StringAttribute{Computed: true, Description: "Git SSH clone URL of the fork."},
						"url":           schema.StringAttribute{Computed: true, Description: "REST API URL of the fork."},
						"is_fork":       schema.BoolAttribute{Computed: true, Description: "True when the repository was created as a fork."},
					},
				},
			},
		},
	}
}

func (d *gitRepositoryForksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitListingConfigure(req)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// gitRepositoryForksCollectionID resolves the collection to search: the configured
// one, else the single collection of the organisation.
func gitRepositoryForksCollectionID(ctx context.Context, c *client.AggregatedClient, configured types.String) (uuid.UUID, error) {
	if !configured.IsNull() && !configured.IsUnknown() && configured.ValueString() != "" {
		id, err := uuid.Parse(configured.ValueString())
		if err != nil {
			return uuid.Nil, fmt.Errorf("collection_id %q is not a UUID: %w", configured.ValueString(), err)
		}
		return id, nil
	}
	collections, err := c.CoreClient.GetProjectCollections(ctx, core.GetProjectCollectionsArgs{})
	if err != nil {
		return uuid.Nil, fmt.Errorf("looking up the organisation's project collection: %w", err)
	}
	count := 0
	if collections != nil {
		count = len(*collections)
	}
	if count != 1 || (*collections)[0].Id == nil {
		return uuid.Nil, fmt.Errorf("expected exactly one project collection with an id, the service returned %d: set collection_id", count)
	}
	return *(*collections)[0].Id, nil
}

func (d *gitRepositoryForksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		gitListingNotConfigured(&resp.Diagnostics)
		return
	}
	var config gitRepositoryForksDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	collectionID, err := gitRepositoryForksCollectionID(ctx, d.client, config.CollectionID)
	if err != nil {
		resp.Diagnostics.AddError("Cannot resolve the project collection", err.Error())
		return
	}

	repoID := config.RepositoryID.ValueString()
	forks, err := d.client.GitReposClient.GetForks(ctx, git.GetForksArgs{
		RepositoryNameOrId: &repoID,
		CollectionId:       &collectionID,
		Project:            gitListingProject(config.ProjectID.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Repository not found", gitListingNotFoundHint("List forks", repoID, err))
			return
		}
		resp.Diagnostics.AddError("Error listing forks", fmt.Sprintf("Listing forks of repository %q failed: %v", repoID, err))
		return
	}

	values := make([]attr.Value, 0)
	if forks != nil {
		for _, fork := range *forks {
			values = append(values, flattenGitRepositoryFork(fork))
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitRepositoryForkAttrTypes}, values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := gitRepositoryForksDataModel{
		ID:           types.StringValue(repoID),
		RepositoryID: config.RepositoryID,
		ProjectID:    config.ProjectID,
		CollectionID: types.StringValue(collectionID.String()),
		Forks:        list,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenGitRepositoryFork maps one API repository reference to the nested object.
func flattenGitRepositoryFork(ref git.GitRepositoryRef) attr.Value {
	id, projectID, projectName, collectionID := "", "", "", ""
	if ref.Id != nil {
		id = ref.Id.String()
	}
	if ref.Project != nil {
		if ref.Project.Id != nil {
			projectID = ref.Project.Id.String()
		}
		projectName = converter.ToString(ref.Project.Name, "")
	}
	if ref.Collection != nil && ref.Collection.Id != nil {
		collectionID = ref.Collection.Id.String()
	}
	return types.ObjectValueMust(gitRepositoryForkAttrTypes, map[string]attr.Value{
		"id":            types.StringValue(id),
		"name":          types.StringValue(converter.ToString(ref.Name, "")),
		"project_id":    types.StringValue(projectID),
		"project_name":  types.StringValue(projectName),
		"collection_id": types.StringValue(collectionID),
		"remote_url":    types.StringValue(converter.ToString(ref.RemoteUrl, "")),
		"ssh_url":       types.StringValue(converter.ToString(ref.SshUrl, "")),
		"url":           types.StringValue(converter.ToString(ref.Url, "")),
		"is_fork":       types.BoolValue(converter.ToBool(ref.IsFork, false)),
	})
}
