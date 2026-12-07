package serviceendpoint

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointAppCenterResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointAppCenterResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointAppCenterResource)(nil)
)

const (
	// serviceEndpointAppCenterType is the endpoint type of a Visual Studio App Center connection.
	serviceEndpointAppCenterType = "vsmobilecenter"
	// serviceEndpointAppCenterDefaultURL is the App Center API address the service connection targets.
	serviceEndpointAppCenterDefaultURL = "https://api.appcenter.ms/v0.1"
	serviceEndpointAppCenterScheme     = "Token"
	serviceEndpointAppCenterTokenParam = "apitoken"
)

// ServiceEndpointAppCenterResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_appcenter.
type ServiceEndpointAppCenterResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAppCenterResource is the constructor for the framework provider.
func NewServiceEndpointAppCenterResource() resource.Resource {
	return &ServiceEndpointAppCenterResource{}
}

type serviceEndpointAppCenterModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	APIToken            types.String `tfsdk:"api_token"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointAppCenterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_appcenter"
}

func (r *ServiceEndpointAppCenterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Visual Studio App Center Service Connection within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id":                    se27IDAttribute(),
			"project_id":            se27ProjectIDAttribute(),
			"service_endpoint_name": se27NameAttribute(),
			"description":           se27DescriptionAttribute(),
			"url": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointAppCenterDefaultURL),
				Description: "The App Center API URL. Defaults to " + serviceEndpointAppCenterDefaultURL + ".",
				Validators: []validator.String{
					stringvalidator.RegexMatches(se27HTTPURLRegexp, "must be an http or https URL"),
				},
			},
			"api_token": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The App Center API token. Never returned by the service, so it is not read back or set on import.",
				Validators:  se27NonBlankValidators(),
			},
			"authorization": se27AuthorizationAttribute(),
		},
	}
}

func (r *ServiceEndpointAppCenterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = se27ConfigureResource(req, resp)
}

func serviceEndpointAppCenterOps() se27Ops[serviceEndpointAppCenterModel] {
	return se27Ops[serviceEndpointAppCenterModel]{
		Build: func(m serviceEndpointAppCenterModel, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
			return se27BuildEndpoint(se27EndpointSpec{
				ProjectID:   m.ProjectID.ValueString(),
				Name:        m.ServiceEndpointName.ValueString(),
				Description: m.Description.ValueString(),
				Type:        serviceEndpointAppCenterType,
				URL:         m.URL.ValueString(),
				Scheme:      serviceEndpointAppCenterScheme,
				AuthParams:  map[string]string{serviceEndpointAppCenterTokenParam: m.APIToken.ValueString()},
			}, id)
		},
		FromWrite: func(plan serviceEndpointAppCenterModel, _ *serviceendpoint.ServiceEndpoint) (serviceEndpointAppCenterModel, error) {
			// Every writable attribute is known in the plan; the token is never in a response.
			state := plan
			state.Authorization = se27AuthMap(serviceEndpointAppCenterScheme)
			return state, nil
		},
		Refresh: func(state serviceEndpointAppCenterModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointAppCenterModel, error) {
			if ep.Name != nil {
				state.ServiceEndpointName = types.StringValue(*ep.Name)
			}
			if ep.Description != nil {
				state.Description = types.StringValue(*ep.Description)
			}
			if ep.Url != nil {
				state.URL = types.StringValue(*ep.Url)
			}
			state.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return state, nil
		},
		Key: func(m serviceEndpointAppCenterModel) (string, string) {
			return m.ID.ValueString(), m.ProjectID.ValueString()
		},
		SetID: func(m serviceEndpointAppCenterModel, id string) serviceEndpointAppCenterModel {
			m.ID = types.StringValue(id)
			return m
		},
	}
}

func (r *ServiceEndpointAppCenterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	serviceEndpointAppCenterOps().create(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAppCenterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	serviceEndpointAppCenterOps().read(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAppCenterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	serviceEndpointAppCenterOps().update(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAppCenterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	serviceEndpointAppCenterOps().remove(ctx, r.client, req, resp)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The API token is never returned, so it stays null after import and the first plan
// shows it as an in-place change.
func (r *ServiceEndpointAppCenterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
