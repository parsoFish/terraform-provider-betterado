//go:build all || serviceendpoint || serviceendpoint_typed || serviceendpoint_envelope || serviceendpoint_generic_v2 || serviceendpoint_github || resource_serviceendpoint_jfrog_artifactory_v2 || resource_serviceendpoint_jfrog_distribution_v2 || resource_serviceendpoint_jfrog_platform_v2 || resource_serviceendpoint_jfrog_xray_v2

package serviceendpoint

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// endpointResourceWithClient is the resource of a kind, already configured with a client.
func endpointResourceWithClient(spec endpointSpec, c *client.AggregatedClient) *endpointResource {
	r := newEndpointResource(spec)
	r.client = c
	return r
}

// endpointDataSourceWithClient is the data source of a kind, already configured with a client.
func endpointDataSourceWithClient(spec endpointSpec, c *client.AggregatedClient) *endpointDataSource {
	d := newEndpointDataSource(spec)
	d.client = c
	return d
}

// buildEndpointForTest expands a plan through the kind's specification and builds the request the way
// Create does; it returns the request, the authorization scheme it sends, and the expansion's error.
func buildEndpointForTest(spec endpointSpec, plan endpointValues) (*serviceendpoint.ServiceEndpoint, string, error) {
	wire, diags := spec.expand(context.Background(), plan)
	if diags.HasError() {
		return nil, "", errors.New(diags.Errors()[0].Detail())
	}
	return spec.build(plan, wire, uuid.New(), nil), wire.Scheme, nil
}

// endpointBlockForTest is the value of the list attribute or block name of a kind holding the given elements.
func endpointBlockForTest(spec endpointSpec, name string, elements ...map[string]attr.Value) types.List {
	elemType := spec.resourceAttrTypes()[name].(types.ListType).ElemType
	values := make([]attr.Value, 0, len(elements))
	for _, e := range elements {
		values = append(values, types.ObjectValueMust(elemType.(types.ObjectType).AttrTypes, e))
	}
	return types.ListValueMust(elemType, values)
}
