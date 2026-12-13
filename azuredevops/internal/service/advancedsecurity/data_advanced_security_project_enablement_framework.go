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
	_ datasource.DataSource              = (*ProjectEnablementDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectEnablementDataSource)(nil)
)

// NewProjectEnablementDataSource is the constructor for the framework provider.
func NewProjectEnablementDataSource() datasource.DataSource {
	return &ProjectEnablementDataSource{}
}

// ProjectEnablementDataSource is the terraform-plugin-framework implementation
// of the betterado_advanced_security_project_enablement data source: the
// Advanced Security status of one project.
type ProjectEnablementDataSource struct {
	client *client.AggregatedClient
}

func (d *ProjectEnablementDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_advanced_security_project_enablement"
}

func (d *ProjectEnablementDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := advsecScopeDataSourceAttributes()
	attributes["id"] = schema.StringAttribute{Computed: true, Description: "The `project_id` of the project."}
	attributes["project_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The ID or name of the project.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the Advanced Security status of one project: the defaults for repositories created in it from now on and the status of each of its repositories.",
		Attributes:  attributes,
	}
}

func (d *ProjectEnablementDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := advsecConfigureDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ProjectEnablementDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	c := advsecClient(d.client)
	if c == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config struct {
		ProjectID types.String `tfsdk:"project_id"`
	}
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, advsecPathProjectID(), &config.ProjectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := config.ProjectID.ValueString()
	got, err := c.GetProjectEnablement(ctx, project)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security project enablement", err.Error())
		return
	}
	state, err := projectEnablementFromAPI(ctx, project, got)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security project enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
