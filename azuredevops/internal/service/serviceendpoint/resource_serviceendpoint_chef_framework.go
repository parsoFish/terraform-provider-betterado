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
	_ resource.Resource                = (*ServiceEndpointChefResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointChefResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointChefResource)(nil)
)

const (
	// serviceEndpointChefType is the endpoint type of a Chef service connection.
	serviceEndpointChefType = "chef"
	// serviceEndpointChefScheme is the authorization scheme Chef connections use.
	serviceEndpointChefScheme = "UsernamePassword"
)

// ServiceEndpointChefResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_chef.
type ServiceEndpointChefResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointChefResource returns a new resource.Resource.
func NewServiceEndpointChefResource() resource.Resource {
	return &ServiceEndpointChefResource{}
}

type serviceEndpointChefModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointChefResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_chef"
}

func (r *ServiceEndpointChefResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Chef Service Connection within Azure DevOps.",
		Attributes: se28Merge(se28ResourceBase(), map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Required:    true,
				Description: "The URL of the Chef server.",
				Validators:  se28NonEmpty(),
			},
			"username": schema.StringAttribute{
				Required:    true,
				Description: "The Chef node name (username).",
				Validators:  se28NonEmpty(),
			},
			"password": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The Chef client key, the contents of the .pem file. The service never returns it.",
				Validators:  se28NonEmpty(),
			},
		}),
	}
}

func (r *ServiceEndpointChefResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := se28ConfigureResource(req, resp); c != nil {
		r.client = c
	}
}

// expand builds the wire shape from a plan.
func (m serviceEndpointChefModel) expand() (se28Endpoint, error) {
	projectID, err := se28ParseProjectID(m.ProjectID)
	if err != nil {
		return se28Endpoint{}, err
	}
	return se28Endpoint{
		ProjectID:   projectID,
		Type:        serviceEndpointChefType,
		Scheme:      serviceEndpointChefScheme,
		Name:        m.ServiceEndpointName.ValueString(),
		Description: m.Description.ValueString(),
		URL:         m.URL.ValueString(),
		AuthParams: map[string]string{
			"username": m.Username.ValueString(),
			"password": m.Password.ValueString(),
		},
	}, nil
}

func (r *ServiceEndpointChefResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointChefModel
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
	plan.Authorization = se28AuthMap(ctx, serviceEndpointChefScheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointChefResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointChefModel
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
	username, returned := se28ReadParam(ep, "username")
	state.Username = se28KeepOrRead(state.Username, username, returned)
	// password is never returned: the state value stays.
	state.Authorization = se28AuthMap(ctx, se28SchemeOf(ep))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointChefResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointChefModel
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
	plan.Authorization = se28AuthMap(ctx, serviceEndpointChefScheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointChefResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointChefModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := se28Delete(ctx, r.client, state.ID, state.ProjectID); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name). The password is never returned by the service.
func (r *ServiceEndpointChefResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
