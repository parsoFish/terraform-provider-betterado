package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource                     = (*endpointDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*endpointDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*endpointDataSource)(nil)
)

// endpointDataSource is the data source behind every typed service endpoint:
// it finds one endpoint by id or name, checks its type and sets the shared
// attributes and the kind's own.
type endpointDataSource struct {
	spec      endpointSpec
	client    *client.AggregatedClient
	attrTypes map[string]attr.Type
}

// newEndpointDataSource returns the data source of a kind.
func newEndpointDataSource(spec endpointSpec) *endpointDataSource {
	return &endpointDataSource{spec: spec, attrTypes: spec.dataAttrTypes()}
}

func (d *endpointDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_" + d.spec.TypeName
}

func (d *endpointDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.spec.dataSchema()
}

func (d *endpointDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	if d.spec.Style.DataNoValidators {
		return nil
	}
	return serviceEndpointLookupValidators()
}

func (d *endpointDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *endpointDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	config, diags := loadEndpointValues(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	wantType := d.spec.EndpointType
	if d.spec.DataType != "" {
		wantType = d.spec.DataType
	}
	var ep *serviceendpoint.ServiceEndpoint
	if d.spec.Style.DataLegacyLookup {
		var ok bool
		if ep, ok = legacyLookup(ctx, d.client, config, &resp.Diagnostics); !ok {
			return
		}
	} else {
		var err error
		ep, err = lookupServiceEndpoint(ctx, d.client, config.str(attrEndpointProj).ValueString(),
			config.str(attrDataEndpoint), config.str(attrEndpointName), wantType, d.spec.DataIncludeFailed)
		if err != nil {
			resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
			return
		}
	}
	if !d.spec.Style.DataFillsEverything {
		config = config.
			with(attrDataEndpoint, types.StringValue(ep.Id.String())).
			with(attrEndpointName, endpointString(ep.Name)).
			with(attrEndpointDesc, endpointString(ep.Description)).
			with(attrEndpointAuth, serviceEndpointAuthMap(ctx, ep))
		if _, hasURL := d.attrTypes[d.spec.urlAttr()]; hasURL && !d.spec.DataOwnURL {
			config = config.with(d.spec.urlAttr(), endpointString(ep.Url))
		}
	}
	if d.spec.DataFill != nil {
		filled, diags := d.spec.DataFill(ctx, config, ep)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		config = filled
	}
	resp.Diagnostics.Append(storeEndpointValues(ctx, &resp.State, d.attrTypes, config)...)
}

// legacyLookup finds the endpoint of a data source by id, or by name, without checking its type.
func legacyLookup(ctx context.Context, c *client.AggregatedClient, config endpointValues, diags *diag.Diagnostics) (*serviceendpoint.ServiceEndpoint, bool) {
	projectID := config.str(attrEndpointProj).ValueString()
	var ep *serviceendpoint.ServiceEndpoint
	var lookupErr error
	if id := config.str(attrDataEndpoint); !id.IsNull() && !id.IsUnknown() && id.ValueString() != "" {
		endpointID, err := uuid.Parse(id.ValueString())
		if err != nil {
			diags.AddError("Invalid service endpoint ID", err.Error())
			return nil, false
		}
		ep, lookupErr = c.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &endpointID,
			Project:    &projectID,
		})
	} else {
		name := config.str(attrEndpointName).ValueString()
		eps, err := c.ServiceEndpointClient.GetServiceEndpointsByNames(ctx, serviceendpoint.GetServiceEndpointsByNamesArgs{
			Project:       &projectID,
			EndpointNames: &[]string{name},
		})
		if err != nil {
			diags.AddError("Error looking up service endpoint by name", err.Error())
			return nil, false
		}
		if eps == nil || len(*eps) == 0 {
			diags.AddError("Service endpoint not found",
				fmt.Sprintf("No service endpoint with name %q found in project %q", name, projectID))
			return nil, false
		}
		ep = &(*eps)[0]
	}
	if lookupErr != nil {
		diags.AddError("Error reading service endpoint", lookupErr.Error())
		return nil, false
	}
	if ep == nil || ep.Id == nil {
		diags.AddError("Service endpoint not found", "The service endpoint was not found.")
		return nil, false
	}
	return ep, true
}
