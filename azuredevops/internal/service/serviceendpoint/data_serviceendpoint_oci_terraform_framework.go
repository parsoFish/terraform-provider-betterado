package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointOCITerraformDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointOCITerraformDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointOCITerraformDataSource)(nil)
)

// NewServiceEndpointOCITerraformDataSource is the constructor for the framework provider.
func NewServiceEndpointOCITerraformDataSource() datasource.DataSource {
	return &ServiceEndpointOCITerraformDataSource{}
}

// ServiceEndpointOCITerraformDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_oci_terraform data source.
type ServiceEndpointOCITerraformDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointOCITerraformDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	User                types.String `tfsdk:"user"`
	Tenancy             types.String `tfsdk:"tenancy"`
	Region              types.String `tfsdk:"region"`
	Fingerprint         types.String `tfsdk:"fingerprint"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointOCITerraformDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_oci_terraform"
}

func (d *ServiceEndpointOCITerraformDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing OCI for Terraform Service Connection within Azure DevOps. The private key is never returned by the service and is not exposed.",
		Attributes: se28DataMerge(se28DataBase(), map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The server URL.",
			},
			"user": schema.StringAttribute{
				Computed:    true,
				Description: "The OCID of the OCI user.",
			},
			"tenancy": schema.StringAttribute{
				Computed:    true,
				Description: "The OCID of the OCI tenancy.",
			},
			"region": schema.StringAttribute{
				Computed:    true,
				Description: "The OCI region.",
			},
			"fingerprint": schema.StringAttribute{
				Computed:    true,
				Description: "The fingerprint of the OCI API signing key.",
			},
		}),
	}
}

func (d *ServiceEndpointOCITerraformDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointOCITerraformDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointOCITerraformDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointOCITerraformDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointOCITerraformType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.User = endpointDataValue(ep, "user")
	config.Tenancy = endpointDataValue(ep, "tenancy")
	config.Region = endpointDataValue(ep, "region")
	config.Fingerprint = endpointDataValue(ep, "fingerprint")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
