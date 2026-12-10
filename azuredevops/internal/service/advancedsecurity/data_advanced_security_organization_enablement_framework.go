package advancedsecurity

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*OrganizationEnablementDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*OrganizationEnablementDataSource)(nil)
)

// NewOrganizationEnablementDataSource is the constructor for the framework provider.
func NewOrganizationEnablementDataSource() datasource.DataSource {
	return &OrganizationEnablementDataSource{}
}

// OrganizationEnablementDataSource is the terraform-plugin-framework
// implementation of the betterado_advanced_security_organization_enablement
// data source: the Advanced Security status of the organisation.
type OrganizationEnablementDataSource struct {
	client *client.AggregatedClient
}

func (d *OrganizationEnablementDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_advanced_security_organization_enablement"
}

func (d *OrganizationEnablementDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := advsecScopeDataSourceAttributes()
	attributes["id"] = schema.StringAttribute{Computed: true, Description: "The URL of the organisation."}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the Advanced Security status of the organisation: the defaults for repositories created from now on and the status of every repository in every project.",
		Attributes:  attributes,
	}
}

func (d *OrganizationEnablementDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := advsecConfigureDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *OrganizationEnablementDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	c := advsecClient(d.client)
	if c == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	got, err := c.GetOrganizationEnablement(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security organization enablement", err.Error())
		return
	}
	state, err := organizationEnablementFromAPI(ctx, d.client.OrganizationURL, got)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security organization enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
