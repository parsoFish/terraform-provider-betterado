package serviceendpoint

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Shared pieces of the typed service endpoint data sources
// (betterado_serviceendpoint_generic, _checkmarx_sca,
// _dynamics_lifecycle_services): client wiring, the id-or-name lookup with an
// endpoint-type check, and the computed authorization map.

// serviceEndpointLookupValidators requires exactly one of service_endpoint_id
// and service_endpoint_name.
func serviceEndpointLookupValidators() []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("service_endpoint_id"),
			path.MatchRoot("service_endpoint_name"),
		),
	}
}

// configureServiceEndpointDataSource extracts the aggregated client from the
// provider data, reporting a wrong type as a diagnostic.
func configureServiceEndpointDataSource(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return nil
	}
	return c
}

// lookupServiceEndpointOfType finds one service endpoint by ID or, when the ID
// is empty, by name, and checks that it has the wanted endpoint type.
func lookupServiceEndpointOfType(
	ctx context.Context,
	c *client.AggregatedClient,
	project string,
	id, name types.String,
	wantType string,
) (*serviceendpoint.ServiceEndpoint, error) {
	return lookupServiceEndpoint(ctx, c, project, id, name, wantType, false)
}

// lookupServiceEndpoint is lookupServiceEndpointOfType with the choice of
// whether a lookup by name also returns endpoints the service flags as failed
// (not ready, for instance a connection whose credentials it could not
// validate). The service leaves those out of a list unless asked.
func lookupServiceEndpoint(
	ctx context.Context,
	c *client.AggregatedClient,
	project string,
	id, name types.String,
	wantType string,
	includeFailed bool,
) (*serviceendpoint.ServiceEndpoint, error) {
	var ep *serviceendpoint.ServiceEndpoint

	if !id.IsNull() && !id.IsUnknown() && id.ValueString() != "" {
		endpointID, err := uuid.Parse(id.ValueString())
		if err != nil {
			return nil, fmt.Errorf("invalid service endpoint ID %q: %w", id.ValueString(), err)
		}
		ep, err = c.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &endpointID,
			Project:    &project,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil, fmt.Errorf("no service endpoint with ID %s found in project %q", endpointID, project)
			}
			return nil, fmt.Errorf("reading service endpoint %s: %w", endpointID, err)
		}
	} else {
		endpointName := name.ValueString()
		args := serviceendpoint.GetServiceEndpointsByNamesArgs{
			Project:       &project,
			EndpointNames: &[]string{endpointName},
			Type:          &wantType,
		}
		if includeFailed {
			args.IncludeFailed = &includeFailed
		}
		eps, err := c.ServiceEndpointClient.GetServiceEndpointsByNames(ctx, args)
		if err != nil {
			return nil, fmt.Errorf("looking up service endpoint %q: %w", endpointName, err)
		}
		if eps == nil || len(*eps) == 0 {
			return nil, fmt.Errorf("no service endpoint of type %q named %q found in project %q", wantType, endpointName, project)
		}
		ep = &(*eps)[0]
	}

	if ep == nil || ep.Id == nil {
		return nil, fmt.Errorf("the service endpoint was not found in project %q", project)
	}
	// The service keeps the type spelling the endpoint was created with, and the
	// catalogue spells some types differently from the resources that create them
	// ("AWS" against "aws"): the same type, whatever its case.
	if ep.Type == nil || !strings.EqualFold(*ep.Type, wantType) {
		got := "<none>"
		if ep.Type != nil {
			got = *ep.Type
		}
		return nil, fmt.Errorf("service endpoint %s has type %q, this data source reads type %q", ep.Id, got, wantType)
	}
	return ep, nil
}

// serviceEndpointAuthMap builds the computed authorization map from an
// endpoint's authorization scheme.
func serviceEndpointAuthMap(ctx context.Context, ep *serviceendpoint.ServiceEndpoint) types.Map {
	scheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		scheme = *ep.Authorization.Scheme
	}
	m, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"scheme": scheme})
	return m
}

// endpointDataValue returns the named entry of the endpoint's data map, empty
// when absent.
func endpointDataValue(ep *serviceendpoint.ServiceEndpoint, key string) types.String {
	if ep.Data != nil {
		if v, ok := (*ep.Data)[key]; ok {
			return types.StringValue(v)
		}
	}
	return types.StringValue("")
}

// endpointAuthParam returns the named authorization parameter, empty when
// absent (secrets are never returned by the API).
func endpointAuthParam(ep *serviceendpoint.ServiceEndpoint, key string) types.String {
	if ep.Authorization != nil && ep.Authorization.Parameters != nil {
		if v, ok := (*ep.Authorization.Parameters)[key]; ok {
			return types.StringValue(v)
		}
	}
	return types.StringValue("")
}

// endpointString returns a string pointer's value as types.String, empty when nil.
func endpointString(v *string) types.String {
	if v == nil {
		return types.StringValue("")
	}
	return types.StringValue(*v)
}
