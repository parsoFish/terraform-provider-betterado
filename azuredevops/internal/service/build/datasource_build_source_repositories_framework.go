package build

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildSourceRepositoriesDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildSourceRepositoriesDataSource{}
)

// BuildSourceRepositoriesDataSource is the framework data source for betterado_build_source_repositories.
// It lists the repositories a source provider (through a service connection) makes visible to a project.
type BuildSourceRepositoriesDataSource struct {
	client *client.AggregatedClient
}

// NewBuildSourceRepositoriesDataSource returns a new framework datasource.DataSource for
// betterado_build_source_repositories.
func NewBuildSourceRepositoriesDataSource() datasource.DataSource {
	return &BuildSourceRepositoriesDataSource{}
}

type buildSourceRepositoriesModel struct {
	ID                types.String               `tfsdk:"id"`
	ProjectID         types.String               `tfsdk:"project_id"`
	ProviderName      types.String               `tfsdk:"provider_name"`
	ServiceEndpointID types.String               `tfsdk:"service_endpoint_id"`
	Repository        types.String               `tfsdk:"repository"`
	ResultSet         types.String               `tfsdk:"result_set"`
	Repositories      []buildSourceRepositoryRow `tfsdk:"repositories"`
}

type buildSourceRepositoryRow struct {
	ID                 types.String      `tfsdk:"id"`
	Name               types.String      `tfsdk:"name"`
	FullName           types.String      `tfsdk:"full_name"`
	DefaultBranch      types.String      `tfsdk:"default_branch"`
	URL                types.String      `tfsdk:"url"`
	SourceProviderName types.String      `tfsdk:"source_provider_name"`
	Properties         map[string]string `tfsdk:"properties"`
}

func (d *BuildSourceRepositoriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_source_repositories"
}

func (d *BuildSourceRepositoriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the repositories a source provider makes visible to a project, through a " +
			"service connection. Azure Repos Git (`TfsGit`) lists none unless `repository` names one " +
			"repository; GitHub, GitHub Enterprise and Bitbucket need a `service_endpoint_id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<provider_name>`, followed by the service connection and the repository when they are set.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  build06NonEmptyValidators(),
			},
			"provider_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the source provider, for example `TfsGit` or `GitHub`. See `betterado_build_source_providers`.",
				Validators:  build06NonEmptyValidators(),
			},
			"service_endpoint_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the service connection to query. It can be left out for providers that need none, such as `TfsGit`.",
				Validators:  build06UUIDValidators(),
			},
			"repository": schema.StringAttribute{
				Optional:    true,
				Description: "The provider's identifier (or name) of one repository to return instead of the list.",
				Validators:  build06NonEmptyValidators(),
			},
			"result_set": schema.StringAttribute{
				Optional:    true,
				Description: "`top` returns only the repositories most relevant to the service connection; `all` (the default) returns every one. It is ignored when `repository` is set.",
				Validators: []validator.String{
					stringvalidator.OneOf(string(build.ResultSetValues.All), string(build.ResultSetValues.Top)),
				},
			},
			"repositories": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The repositories, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The provider's identifier of the repository.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The friendly name of the repository.",
						},
						"full_name": schema.StringAttribute{
							Computed:    true,
							Description: "The full name of the repository.",
						},
						"default_branch": schema.StringAttribute{
							Computed:    true,
							Description: "The default branch of the repository.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The URL of the repository.",
						},
						"source_provider_name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the source provider the repository is from.",
						},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Provider-specific properties of the repository, such as its clone URL.",
						},
					},
				},
			},
		},
	}
}

func (d *BuildSourceRepositoriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = build06ConfigureClient(req, resp, "betterado_build_source_repositories")
}

func (d *BuildSourceRepositoriesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_source_repositories Read: provider client not configured")
		return
	}
	var model buildSourceRepositoriesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpointID, err := build06ServiceEndpointID(model.ServiceEndpointID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service_endpoint_id", err.Error())
		return
	}

	args := build.ListRepositoriesArgs{
		Project:           converter.String(model.ProjectID.ValueString()),
		ProviderName:      converter.String(model.ProviderName.ValueString()),
		ServiceEndpointId: endpointID,
		Repository:        build06OptionalString(model.Repository),
	}
	if rs := build06OptionalString(model.ResultSet); rs != nil {
		set := build.ResultSet(*rs)
		args.ResultSet = &set
	}
	result, err := d.client.BuildClient.ListRepositories(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build source repositories", err.Error())
		return
	}

	model.ID = types.StringValue(build06JoinID(model.ProjectID.ValueString(), model.ProviderName.ValueString(),
		model.ServiceEndpointID.ValueString(), model.Repository.ValueString()))
	model.Repositories = buildSourceRepositoriesFlatten(result)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildSourceRepositoriesFlatten maps the API repositories to schema rows. The result and every map
// in it are never nil, so an empty collection reads as empty rather than null.
func buildSourceRepositoriesFlatten(result *build.SourceRepositories) []buildSourceRepositoryRow {
	rows := []buildSourceRepositoryRow{}
	if result == nil || result.Repositories == nil {
		return rows
	}
	for _, r := range *result.Repositories {
		properties := map[string]string{}
		if r.Properties != nil {
			for k, v := range *r.Properties {
				properties[k] = v
			}
		}
		rows = append(rows, buildSourceRepositoryRow{
			ID:                 types.StringPointerValue(r.Id),
			Name:               types.StringPointerValue(r.Name),
			FullName:           types.StringPointerValue(r.FullName),
			DefaultBranch:      types.StringPointerValue(r.DefaultBranch),
			URL:                types.StringPointerValue(r.Url),
			SourceProviderName: types.StringPointerValue(r.SourceProviderName),
			Properties:         properties,
		})
	}
	return rows
}
