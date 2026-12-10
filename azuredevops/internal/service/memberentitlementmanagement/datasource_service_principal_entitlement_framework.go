package memberentitlementmanagement

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ServicePrincipalEntitlementDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ServicePrincipalEntitlementDataSource)(nil)
)

// ServicePrincipalEntitlementDataSource is the terraform-plugin-framework
// implementation of the betterado_service_principal_entitlement data source.
// The collection GET answers 405, so a service principal entitlement can only
// be looked up by its ID.
type ServicePrincipalEntitlementDataSource struct {
	client *client.AggregatedClient
}

// NewServicePrincipalEntitlementDataSource returns a new datasource.DataSource
// for betterado_service_principal_entitlement.
func NewServicePrincipalEntitlementDataSource() datasource.DataSource {
	return &ServicePrincipalEntitlementDataSource{}
}

func (d *ServicePrincipalEntitlementDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_service_principal_entitlement"
}

func (d *ServicePrincipalEntitlementDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = servicePrincipalEntitlementDataSourceSchema()
}

func (d *ServicePrincipalEntitlementDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *ServicePrincipalEntitlementDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model servicePrincipalEntitlementModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service principal entitlement ID", err.Error())
		return
	}

	spe, gone, err := servicePrincipalEntitlementFetchAny(ctx, d.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service principal entitlement", err.Error())
		return
	}
	if gone {
		resp.Diagnostics.AddError("Service principal entitlement not found",
			fmt.Sprintf("No service principal entitlement with id %s exists in the organization.", id))
		return
	}

	// The data source model has no configured values to preserve: start from
	// the config so only id is set, and let the API fill the rest.
	resp.Diagnostics.Append(flattenServicePrincipalEntitlementFramework(ctx, &model, spe)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
