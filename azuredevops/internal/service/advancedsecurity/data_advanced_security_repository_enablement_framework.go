package advancedsecurity

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*RepositoryEnablementDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*RepositoryEnablementDataSource)(nil)
)

// NewRepositoryEnablementDataSource is the constructor for the framework provider.
func NewRepositoryEnablementDataSource() datasource.DataSource {
	return &RepositoryEnablementDataSource{}
}

// RepositoryEnablementDataSource is the terraform-plugin-framework
// implementation of the betterado_advanced_security_repository_enablement data
// source: the Advanced Security status of one repository.
type RepositoryEnablementDataSource struct {
	client *client.AggregatedClient
}

func (d *RepositoryEnablementDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_advanced_security_repository_enablement"
}

func (d *RepositoryEnablementDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	attributes := advsecRepositoryDataSourceAttributes()
	attributes["id"] = schema.StringAttribute{Computed: true, Description: "The `project_id/repository_id` of the repository."}
	attributes["project_id"] = schema.StringAttribute{Required: true, Description: "The ID or name of the project of the repository.", Validators: nonEmpty}
	attributes["repository_id"] = schema.StringAttribute{Required: true, Description: "The ID or name of the repository.", Validators: nonEmpty}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the Advanced Security status of one repository: Secret Protection, Code Security and its features, and who changed them when.",
		Attributes:  attributes,
	}
}

func (d *RepositoryEnablementDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := advsecConfigureDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *RepositoryEnablementDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	c := advsecClient(d.client)
	if c == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config struct {
		ProjectID    types.String
		RepositoryID types.String
	}
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, advsecPathProjectID(), &config.ProjectID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, advsecPathRepositoryID(), &config.RepositoryID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, repository := config.ProjectID.ValueString(), config.RepositoryID.ValueString()
	got, err := c.GetRepositoryEnablement(ctx, project, repository)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security repository enablement", err.Error())
		return
	}
	state := repositoryEnablementFromAPI(repositoryEnablementModel{
		ProjectID:    config.ProjectID,
		RepositoryID: config.RepositoryID,
	}, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
