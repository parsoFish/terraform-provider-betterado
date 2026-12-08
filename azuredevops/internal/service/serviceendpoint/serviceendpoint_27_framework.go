package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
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

// Shared pieces of the App Center, AWS for Terraform, Azure Classic, Azure
// DevOps workload identity and Cargo service endpoint resources and data
// sources. Every helper carries the se27 prefix: other branches add files to
// this package at the same time.

const (
	se27EndpointOwner        = "library"
	se27DefaultDescription   = "Managed by Terraform"
	se27MaxDescriptionLength = 4096
	se27SchemeKey            = "scheme"
)

var (
	se27UUIDRegexp     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	se27NonBlankRegexp = regexp.MustCompile(`\S`)
	se27HTTPURLRegexp  = regexp.MustCompile(`^https?://\S+$`)
)

// se27EndpointSpec is everything a resource sends to the service.
type se27EndpointSpec struct {
	ProjectID   string
	Name        string
	Description string
	Type        string
	URL         string
	Scheme      string
	AuthParams  map[string]string
	Data        map[string]string
}

// se27BuildEndpoint expands a spec into the API object. id is nil on create.
// Empty data and authorization values are not sent.
func se27BuildEndpoint(spec se27EndpointSpec, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
	projectID, err := uuid.Parse(spec.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("project_id %q is not a UUID: %w", spec.ProjectID, err)
	}
	params := make(map[string]string, len(spec.AuthParams))
	for k, v := range spec.AuthParams {
		if v != "" {
			params[k] = v
		}
	}
	data := make(map[string]string, len(spec.Data))
	for k, v := range spec.Data {
		if v != "" {
			data[k] = v
		}
	}
	endpoint := &serviceendpoint.ServiceEndpoint{
		Id:          id,
		Name:        converter.String(spec.Name),
		Owner:       converter.String(se27EndpointOwner),
		Description: converter.String(spec.Description),
		Type:        converter.String(spec.Type),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(spec.Scheme),
			Parameters: &params,
		},
		Data: &data,
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(spec.Name),
				Description:      converter.String(spec.Description),
			},
		},
	}
	if spec.URL != "" {
		endpoint.Url = converter.String(spec.URL)
	}
	return endpoint, nil
}

// se27AuthMap builds the computed authorization attribute.
func se27AuthMap(scheme string) types.Map {
	return types.MapValueMust(types.StringType, map[string]attr.Value{se27SchemeKey: types.StringValue(scheme)})
}

// se27ResponseData returns the named entry of a response's data map.
func se27ResponseData(ep *serviceendpoint.ServiceEndpoint, key string) (string, bool) {
	if ep == nil || ep.Data == nil {
		return "", false
	}
	v, ok := (*ep.Data)[key]
	return v, ok
}

// se27ResponseParam returns the named authorization parameter of a response.
func se27ResponseParam(ep *serviceendpoint.ServiceEndpoint, key string) (string, bool) {
	if ep == nil || ep.Authorization == nil || ep.Authorization.Parameters == nil {
		return "", false
	}
	v, ok := (*ep.Authorization.Parameters)[key]
	return v, ok
}

// se27ResponseScheme returns the response's authorization scheme, empty when absent.
func se27ResponseScheme(ep *serviceendpoint.ServiceEndpoint) string {
	if ep != nil && ep.Authorization != nil && ep.Authorization.Scheme != nil {
		return *ep.Authorization.Scheme
	}
	return ""
}

// se27ReadString keeps the prior value unless the response carries a
// non-empty one. Use it for an attribute the service may leave out of a
// response.
func se27ReadString(prior types.String, got string, present bool) types.String {
	if present && got != "" {
		return types.StringValue(got)
	}
	return prior
}

// se27FillUnknown resolves an Optional+Computed attribute after a write: a
// value the plan already holds stands, an unknown takes the response's value
// (empty when the response has none), so state never holds an unknown.
func se27FillUnknown(plan types.String, got string, present bool) types.String {
	if !plan.IsUnknown() {
		return plan
	}
	if present {
		return types.StringValue(got)
	}
	return types.StringValue("")
}

// se27ComputedString resolves a Computed attribute after a write: the
// response's value wins, then the plan's known value, then the empty string.
func se27ComputedString(plan types.String, got string, present bool) types.String {
	if present {
		return types.StringValue(got)
	}
	if plan.IsUnknown() || plan.IsNull() {
		return types.StringValue("")
	}
	return plan
}

// se27ComputedBool resolves a Computed boolean the service returns as a
// string. An absent value keeps the prior known one, else false; a value that
// is not a boolean is an error.
func se27ComputedBool(prior types.Bool, got string, present bool, name string) (types.Bool, error) {
	if !present || got == "" {
		if prior.IsUnknown() || prior.IsNull() {
			return types.BoolValue(false), nil
		}
		return prior, nil
	}
	b, err := strconv.ParseBool(got)
	if err != nil {
		return prior, fmt.Errorf("the service returned %q for %s, which is not a boolean", got, name)
	}
	return types.BoolValue(b), nil
}

// ── resource schema pieces ───────────────────────────────────────────────────

func se27IDAttribute() schema.Attribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   "The ID of the service endpoint.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func se27ProjectIDAttribute() schema.Attribute {
	return schema.StringAttribute{
		Required:      true,
		Description:   "The ID of the project.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		Validators: []validator.String{
			stringvalidator.RegexMatches(se27UUIDRegexp, "must be a valid project ID (a UUID)"),
		},
	}
}

func se27NameAttribute() schema.Attribute {
	return schema.StringAttribute{
		Required:    true,
		Description: "The Service Endpoint name.",
		Validators:  []validator.String{stringvalidator.RegexMatches(se27NonBlankRegexp, "must not be blank")},
	}
}

func se27DescriptionAttribute() schema.Attribute {
	return schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Default:     stringdefault.StaticString(se27DefaultDescription),
		Description: "The Service Endpoint description.",
		Validators:  []validator.String{stringvalidator.LengthAtMost(se27MaxDescriptionLength)},
	}
}

func se27AuthorizationAttribute() schema.Attribute {
	return schema.MapAttribute{
		Computed:    true,
		ElementType: types.StringType,
		Description: "Specifies the authorization scheme.",
	}
}

// se27NonBlankValidators validates a string that must hold something.
func se27NonBlankValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(se27NonBlankRegexp, "must not be blank")}
}

// se27ConfigureResource extracts the aggregated client from the provider data.
func se27ConfigureResource(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return nil
	}
	return c
}

// ── resource CRUD driver ─────────────────────────────────────────────────────

// se27Ops carries the type-specific parts of a resource; the CRUD wiring is
// shared. M is the resource's state model.
type se27Ops[M any] struct {
	// Build expands a model into the API object; id is nil on create.
	Build func(m M, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, error)
	// FromWrite builds the state after a write from the plan and the write's own
	// response. The service is eventually consistent, so state is never read
	// back straight after a write.
	FromWrite func(plan M, written *serviceendpoint.ServiceEndpoint) (M, error)
	// Refresh updates a model from a read.
	Refresh func(state M, ep *serviceendpoint.ServiceEndpoint) (M, error)
	// Key returns the endpoint ID and project ID held in a model.
	Key func(m M) (endpointID, projectID string)
	// SetID returns the model with its ID set.
	SetID func(m M, id string) M
}

func se27NotConfigured(diags interface{ AddError(string, string) }) {
	diags.AddError("Provider not configured", "The provider has not been configured.")
}

func (o se27Ops[M]) create(ctx context.Context, c *client.AggregatedClient, req resource.CreateRequest, resp *resource.CreateResponse) {
	if c == nil {
		se27NotConfigured(&resp.Diagnostics)
		return
	}
	var plan M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint, err := o.Build(plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}
	created, err := c.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{Endpoint: endpoint})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating service endpoint", "the service returned no ID for the new service endpoint")
		return
	}
	state, err := o.FromWrite(plan, created)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the created service endpoint", err.Error())
		return
	}
	state = o.SetID(state, created.Id.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (o se27Ops[M]) read(ctx context.Context, c *client.AggregatedClient, req resource.ReadRequest, resp *resource.ReadResponse) {
	if c == nil {
		se27NotConfigured(&resp.Diagnostics)
		return
	}
	var state M
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, projectID := o.Key(state)
	endpointID, err := uuid.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	ep, err := c.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &projectID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	if ep == nil || ep.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	refreshed, err := o.Refresh(state, ep)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (o se27Ops[M]) update(ctx context.Context, c *client.AggregatedClient, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if c == nil {
		se27NotConfigured(&resp.Diagnostics)
		return
	}
	var plan, prior M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, _ := o.Key(prior)
	endpointID, err := uuid.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	endpoint, err := o.Build(plan, &endpointID)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}
	updated, err := c.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}
	written := serviceendpoint.ServiceEndpoint{}
	if updated != nil {
		written = *updated
	}
	written.Id = &endpointID
	state, err := o.FromWrite(plan, &written)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the updated service endpoint", err.Error())
		return
	}
	state = o.SetID(state, endpointID.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (o se27Ops[M]) remove(ctx context.Context, c *client.AggregatedClient, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if c == nil {
		se27NotConfigured(&resp.Diagnostics)
		return
	}
	var state M
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, projectID := o.Key(state)
	endpointID, err := uuid.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	projectIDs := []string{projectID}
	if err := c.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ── data source driver ───────────────────────────────────────────────────────

// se27DataAttributes returns the attributes every typed data source has.
func se27DataAttributes(extra map[string]dsschema.Attribute) map[string]dsschema.Attribute {
	attrs := map[string]dsschema.Attribute{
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
	for k, v := range extra {
		attrs[k] = v
	}
	return attrs
}

// se27DataOps carries the type-specific parts of a data source.
type se27DataOps[M any] struct {
	// Type is the endpoint type the data source reads.
	Type string
	// IncludeFailed also finds, by name, endpoints the service flags as not ready.
	IncludeFailed bool
	// Lookup returns the project and the id and name the user configured.
	Lookup func(m M) (project string, id, name types.String)
	// Fill sets the model from the endpoint.
	Fill func(m M, ep *serviceendpoint.ServiceEndpoint) (M, error)
}

func (o se27DataOps[M]) read(ctx context.Context, c *client.AggregatedClient, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if c == nil {
		se27NotConfigured(&resp.Diagnostics)
		return
	}
	var config M
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, id, name := o.Lookup(config)
	ep, err := lookupServiceEndpoint(ctx, c, project, id, name, o.Type, o.IncludeFailed)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	filled, err := o.Fill(config, ep)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &filled)...)
}
