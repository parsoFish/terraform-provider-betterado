package serviceendpoint

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointDockerhostResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointDockerhostResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointDockerhostResource)(nil)
)

const (
	// serviceEndpointDockerhostType is the endpoint type of a Docker Host service connection.
	serviceEndpointDockerhostType = "dockerhost"
	// serviceEndpointDockerhostScheme is the authorization scheme Docker Host connections use.
	serviceEndpointDockerhostScheme = "Certificate"
)

// ServiceEndpointDockerhostResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_dockerhost.
type ServiceEndpointDockerhostResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointDockerhostResource returns a new resource.Resource.
func NewServiceEndpointDockerhostResource() resource.Resource {
	return &ServiceEndpointDockerhostResource{}
}

type serviceEndpointDockerhostModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	CACertificate       types.String `tfsdk:"ca_certificate"`
	ClientCertificate   types.String `tfsdk:"client_certificate"`
	ClientKey           types.String `tfsdk:"client_key"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointDockerhostResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_dockerhost"
}

func (r *ServiceEndpointDockerhostResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Docker Host Service Connection within Azure DevOps.",
		Attributes: se28Merge(se28ResourceBase(), map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Required:    true,
				Description: "The URL of the Docker host.",
				Validators:  se28NonEmpty(),
			},
			"ca_certificate": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The CA certificate, the contents of ca.pem. The service never returns it.",
				Validators:  se28NonEmpty(),
			},
			"client_certificate": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The client certificate, the contents of cert.pem. The service never returns it.",
				Validators:  se28NonEmpty(),
			},
			"client_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The client key, the contents of key.pem. The service never returns it.",
				Validators:  se28NonEmpty(),
			},
		}),
	}
}

func (r *ServiceEndpointDockerhostResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := se28ConfigureResource(req, resp); c != nil {
		r.client = c
	}
}

// expand builds the wire shape from a plan.
func (m serviceEndpointDockerhostModel) expand() (se28Endpoint, error) {
	projectID, err := se28ParseProjectID(m.ProjectID)
	if err != nil {
		return se28Endpoint{}, err
	}
	return se28Endpoint{
		ProjectID:   projectID,
		Type:        serviceEndpointDockerhostType,
		Scheme:      serviceEndpointDockerhostScheme,
		Name:        m.ServiceEndpointName.ValueString(),
		Description: m.Description.ValueString(),
		URL:         m.URL.ValueString(),
		AuthParams: map[string]string{
			"cacert": m.CACertificate.ValueString(),
			"cert":   m.ClientCertificate.ValueString(),
			"key":    m.ClientKey.ValueString(),
		},
	}, nil
}

func (r *ServiceEndpointDockerhostResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointDockerhostModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := plan.expand()
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint", err.Error())
		return
	}
	id, err := se28Create(ctx, r.client, e)
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}
	// State is built from the plan and the write's own response, not from a read.
	plan.ID = id
	plan.Authorization = se28AuthMap(ctx, e.Scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointDockerhostResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointDockerhostModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ep, err := se28Read(ctx, r.client, state.ID, state.ProjectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	if ep == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ServiceEndpointName = se28KeepOrString(state.ServiceEndpointName, ep.Name)
	state.Description = se28KeepOrString(state.Description, ep.Description)
	state.URL = se28KeepOrString(state.URL, ep.Url)
	// ca_certificate, client_certificate and client_key are never returned: the state values stay.
	state.Authorization = se28AuthMap(ctx, se28SchemeOf(ep))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointDockerhostResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointDockerhostModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	e, err := plan.expand()
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint", err.Error())
		return
	}
	if err := se28Update(ctx, r.client, id, e); err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}
	plan.ID = state.ID
	plan.Authorization = se28AuthMap(ctx, e.Scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointDockerhostResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointDockerhostModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := se28Delete(ctx, r.client, state.ID, state.ProjectID); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name). The certificates and key are never returned by the service.
func (r *ServiceEndpointDockerhostResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
