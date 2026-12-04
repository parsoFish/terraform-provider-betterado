package build

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildSourceBranchesDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildSourceBranchesDataSource{}
)

// BuildSourceBranchesDataSource is the framework data source for betterado_build_source_branches.
// It lists the branches of one repository as a source provider sees them.
type BuildSourceBranchesDataSource struct {
	client *client.AggregatedClient
}

// NewBuildSourceBranchesDataSource returns a new framework datasource.DataSource for
// betterado_build_source_branches.
func NewBuildSourceBranchesDataSource() datasource.DataSource {
	return &BuildSourceBranchesDataSource{}
}

type buildSourceBranchesModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	ProviderName      types.String `tfsdk:"provider_name"`
	ServiceEndpointID types.String `tfsdk:"service_endpoint_id"`
	Repository        types.String `tfsdk:"repository"`
	BranchName        types.String `tfsdk:"branch_name"`
	Branches          []string     `tfsdk:"branches"`
}

func (d *BuildSourceBranchesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_source_branches"
}

func (d *BuildSourceBranchesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the branches of a repository as a source provider sees them: the full ref " +
			"names, for example `refs/heads/main`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<provider_name>`, followed by the service connection, the repository and the branch name when they are set.",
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
				Description: "The provider's identifier (or name) of the repository. It can be left out only for providers that do not support several repositories; for `TfsGit` it is the repository ID.",
				Validators:  build06NonEmptyValidators(),
			},
			"branch_name": schema.StringAttribute{
				Optional:    true,
				Description: "Checks for this branch specifically; the data source fails when the branch does not exist. Azure Repos Git (`TfsGit`) does not support this lookup and always reports the branch as missing: leave it unset there and read `branches`.",
				Validators:  build06NonEmptyValidators(),
			},
			"branches": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The branch refs, in the order the service lists them; empty when there are none.",
			},
		},
	}
}

func (d *BuildSourceBranchesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = build06ConfigureClient(req, resp, "betterado_build_source_branches")
}

func (d *BuildSourceBranchesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_source_branches Read: provider client not configured")
		return
	}
	var model buildSourceBranchesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpointID, err := build06ServiceEndpointID(model.ServiceEndpointID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service_endpoint_id", err.Error())
		return
	}

	list, err := d.client.BuildClient.ListBranches(ctx, build.ListBranchesArgs{
		Project:           converter.String(model.ProjectID.ValueString()),
		ProviderName:      converter.String(model.ProviderName.ValueString()),
		ServiceEndpointId: endpointID,
		Repository:        build06OptionalString(model.Repository),
		BranchName:        build06OptionalString(model.BranchName),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build source branches", err.Error())
		return
	}

	model.ID = types.StringValue(build06JoinID(model.ProjectID.ValueString(), model.ProviderName.ValueString(),
		model.ServiceEndpointID.ValueString(), model.Repository.ValueString(), model.BranchName.ValueString()))
	model.Branches = []string{}
	if list != nil {
		model.Branches = append(model.Branches, (*list)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
