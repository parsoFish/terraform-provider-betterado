package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Shared pieces of the Chef, Docker Host, GitHub Enterprise Cloud and OCI
// service endpoint resources and data sources (the "se28" family): one
// endpoint request body, the four write/read/delete calls, and the schema
// attributes every typed endpoint has.

// se28DefaultDescription is the description a typed endpoint gets when none is set.
const se28DefaultDescription = "Managed by Terraform"

// se28NonEmpty rejects empty strings.
func se28NonEmpty() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

// se28Endpoint is the wire shape of one typed endpoint.
type se28Endpoint struct {
	// ID is set for an update, nil for a create.
	ID          *uuid.UUID
	ProjectID   uuid.UUID
	Type        string
	Scheme      string
	Name        string
	Description string
	URL         string
	// AuthParams are the authorization scheme's parameters.
	AuthParams map[string]string
	// Data are the endpoint-level data values.
	Data map[string]string
}

// se28Build turns the wire shape into a service endpoint request body.
func se28Build(e se28Endpoint) *serviceendpoint.ServiceEndpoint {
	authParams := e.AuthParams
	if authParams == nil {
		authParams = map[string]string{}
	}
	ep := &serviceendpoint.ServiceEndpoint{
		Id:          e.ID,
		Name:        converter.String(e.Name),
		Owner:       converter.String("library"),
		Description: converter.String(e.Description),
		Type:        converter.String(e.Type),
		Url:         converter.String(e.URL),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Parameters: &authParams,
			Scheme:     converter.String(e.Scheme),
		},
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &e.ProjectID},
				Name:             converter.String(e.Name),
				Description:      converter.String(e.Description),
			},
		},
	}
	if len(e.Data) > 0 {
		data := e.Data
		ep.Data = &data
	}
	return ep
}

// se28ParseProjectID parses the project_id attribute.
func se28ParseProjectID(v types.String) (uuid.UUID, error) {
	id, err := uuid.Parse(v.ValueString())
	if err != nil {
		return uuid.Nil, fmt.Errorf("project_id %q is not a project ID (a UUID): %w", v.ValueString(), err)
	}
	return id, nil
}

// se28Create creates the endpoint and returns its ID.
func se28Create(ctx context.Context, c *client.AggregatedClient, e se28Endpoint) (types.String, error) {
	created, err := c.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: se28Build(e),
	})
	if err != nil {
		return types.StringNull(), fmt.Errorf("creating service endpoint: %w", err)
	}
	if created == nil || created.Id == nil {
		return types.StringNull(), fmt.Errorf("creating service endpoint: the service returned no endpoint ID")
	}
	return types.StringValue(created.Id.String()), nil
}

// se28Update updates the endpoint with the given ID.
func se28Update(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, e se28Endpoint) error {
	e.ID = &id
	if _, err := c.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   se28Build(e),
		EndpointId: &id,
	}); err != nil {
		return fmt.Errorf("updating service endpoint %s: %w", id, err)
	}
	return nil
}

// se28Read reads the endpoint; a nil endpoint with a nil error means it no
// longer exists. Any other failure is returned.
func se28Read(ctx context.Context, c *client.AggregatedClient, id types.String, projectID types.String) (*serviceendpoint.ServiceEndpoint, error) {
	endpointID, err := uuid.Parse(id.ValueString())
	if err != nil {
		return nil, fmt.Errorf("invalid service endpoint ID %q: %w", id.ValueString(), err)
	}
	project := projectID.ValueString()
	ep, err := c.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &project,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading service endpoint %s: %w", endpointID, err)
	}
	if ep == nil || ep.Id == nil {
		return nil, nil
	}
	return ep, nil
}

// se28Delete removes the endpoint from the project; an endpoint that is
// already gone is not an error.
func se28Delete(ctx context.Context, c *client.AggregatedClient, id types.String, projectID types.String) error {
	endpointID, err := uuid.Parse(id.ValueString())
	if err != nil {
		return fmt.Errorf("invalid service endpoint ID %q: %w", id.ValueString(), err)
	}
	projectIDs := []string{projectID.ValueString()}
	if err := c.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		return fmt.Errorf("deleting service endpoint %s: %w", endpointID, err)
	}
	return nil
}

// se28AuthMap builds the computed authorization attribute.
func se28AuthMap(ctx context.Context, scheme string) types.Map {
	m, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"scheme": scheme})
	return m
}

// se28SchemeOf returns the endpoint's authorization scheme, empty when absent.
func se28SchemeOf(ep *serviceendpoint.ServiceEndpoint) string {
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		return *ep.Authorization.Scheme
	}
	return ""
}

// se28ReadParam returns the named authorization parameter and whether the
// service returned it.
func se28ReadParam(ep *serviceendpoint.ServiceEndpoint, key string) (string, bool) {
	if ep.Authorization != nil && ep.Authorization.Parameters != nil {
		v, ok := (*ep.Authorization.Parameters)[key]
		return v, ok
	}
	return "", false
}

// se28ReadData returns the named endpoint data value and whether the service returned it.
func se28ReadData(ep *serviceendpoint.ServiceEndpoint, key string) (string, bool) {
	if ep.Data != nil {
		v, ok := (*ep.Data)[key]
		return v, ok
	}
	return "", false
}

// se28KeepOrRead returns the service's value when it returned one, otherwise
// the current value: the service never returns secrets, and an attribute it
// omits keeps what the configuration set.
func se28KeepOrRead(current types.String, value string, returned bool) types.String {
	if returned {
		return types.StringValue(value)
	}
	return current
}

// se28ResourceBase returns the attributes every typed endpoint resource has;
// callers add their own and must not reuse these keys.
func se28ResourceBase() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The ID of the service endpoint.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"project_id": schema.StringAttribute{
			Required:      true,
			Validators:    []validator.String{validate.UUIDString()},
			Description:   "The ID of the project.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"service_endpoint_name": schema.StringAttribute{
			Required:    true,
			Description: "The Service Endpoint name.",
			Validators:  se28NonEmpty(),
		},
		"description": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(se28DefaultDescription),
			Description: "The Service Endpoint description.",
		},
		"authorization": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "Specifies the authorization scheme.",
		},
	}
}

// se28Merge adds extra attributes to base and returns the merged map.
func se28Merge(base, extra map[string]schema.Attribute) map[string]schema.Attribute {
	out := make(map[string]schema.Attribute, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// se28DataBase returns the attributes every typed endpoint data source has.
func se28DataBase() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"project_id": dsschema.StringAttribute{
			Required:    true,
			Description: "The project ID or project name.",
		},
		"service_endpoint_id": dsschema.StringAttribute{
			Optional:    true,
			Validators:  []validator.String{validate.UUIDStringOrEmpty()},
			Computed:    true,
			Description: "The service endpoint ID. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
		},
		"service_endpoint_name": dsschema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The service endpoint name. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
		},
		"description": dsschema.StringAttribute{
			Computed:    true,
			Description: "The Service Endpoint description.",
		},
		"authorization": dsschema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "Specifies the authorization scheme.",
		},
	}
}

// se28DataMerge adds extra attributes to base and returns the merged map.
func se28DataMerge(base, extra map[string]dsschema.Attribute) map[string]dsschema.Attribute {
	out := make(map[string]dsschema.Attribute, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// se28ConfigureResource extracts the aggregated client for a resource.
func se28ConfigureResource(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return nil
	}
	return agg
}

// se28KeepOrString returns the service's value when it returned one,
// otherwise the current value.
func se28KeepOrString(current types.String, value *string) types.String {
	if value == nil {
		return current
	}
	return types.StringValue(*value)
}
