package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointCargoResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointCargoResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointCargoResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointCargoResource)(nil)
)

const (
	// serviceEndpointCargoType is the endpoint type of a Cargo registry connection.
	serviceEndpointCargoType        = "externalcargorepository"
	serviceEndpointCargoSchemeBasic = "UsernamePassword"
	serviceEndpointCargoSchemeToken = "Token"
)

// serviceEndpointCargoURLRegexp accepts an http or https registry URL, with the
// "sparse+" prefix Cargo uses for a sparse index.
var serviceEndpointCargoURLRegexp = regexp.MustCompile(`^(sparse\+)?https?://\S+$`)

// ServiceEndpointCargoResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_cargo.
type ServiceEndpointCargoResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointCargoResource is the constructor for the framework provider.
func NewServiceEndpointCargoResource() resource.Resource {
	return &ServiceEndpointCargoResource{}
}

type serviceEndpointCargoModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	Token               types.String `tfsdk:"token"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointCargoResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_cargo"
}

func (r *ServiceEndpointCargoResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Cargo Service Connection within Azure DevOps. Authenticate with either a token (`token`) or a user name and password (`username` and `password`), not both.",
		Attributes: map[string]schema.Attribute{
			"id":                    se27IDAttribute(),
			"project_id":            se27ProjectIDAttribute(),
			"service_endpoint_name": se27NameAttribute(),
			"description":           se27DescriptionAttribute(),
			"url": schema.StringAttribute{
				Required:    true,
				Description: "The URL of the Cargo registry.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointCargoURLRegexp, "must be an http or https URL, optionally prefixed with sparse+"),
				},
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "The user name (UsernamePassword scheme); arbitrary when a personal access token is the password. Requires password. Conflicts with token.",
				Validators:  se27NonBlankValidators(),
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password or personal access token (UsernamePassword scheme). Requires username. Never returned by the service, so it is not read back or set on import.",
				Validators:  se27NonBlankValidators(),
			},
			"token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The authorization token, for registries that support one, such as crates.io (Token scheme). Conflicts with username and password. Never returned by the service, so it is not read back or set on import.",
				Validators:  se27NonBlankValidators(),
			},
			"authorization": se27AuthorizationAttribute(),
		},
	}
}

// ConfigValidators requires exactly one authentication method: a token, or a
// user name together with a password.
func (r *ServiceEndpointCargoResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("token"), path.MatchRoot("username")),
		resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
	}
}

func (r *ServiceEndpointCargoResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = se27ConfigureResource(req, resp)
}

// serviceEndpointCargoScheme returns the authorization scheme the plan selects.
func serviceEndpointCargoScheme(m serviceEndpointCargoModel) (string, error) {
	switch {
	case !m.Token.IsNull() && m.Token.ValueString() != "":
		return serviceEndpointCargoSchemeToken, nil
	case !m.Username.IsNull() && m.Username.ValueString() != "":
		return serviceEndpointCargoSchemeBasic, nil
	default:
		return "", fmt.Errorf("one of token or username and password must be set")
	}
}

func serviceEndpointCargoOps() se27Ops[serviceEndpointCargoModel] {
	return se27Ops[serviceEndpointCargoModel]{
		Build: func(m serviceEndpointCargoModel, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
			scheme, err := serviceEndpointCargoScheme(m)
			if err != nil {
				return nil, err
			}
			params := map[string]string{}
			if scheme == serviceEndpointCargoSchemeToken {
				params["apitoken"] = m.Token.ValueString()
			} else {
				params["username"] = m.Username.ValueString()
				params["password"] = m.Password.ValueString()
			}
			return se27BuildEndpoint(se27EndpointSpec{
				ProjectID:   m.ProjectID.ValueString(),
				Name:        m.ServiceEndpointName.ValueString(),
				Description: m.Description.ValueString(),
				Type:        serviceEndpointCargoType,
				URL:         m.URL.ValueString(),
				Scheme:      scheme,
				AuthParams:  params,
			}, id)
		},
		FromWrite: func(plan serviceEndpointCargoModel, _ *serviceendpoint.ServiceEndpoint) (serviceEndpointCargoModel, error) {
			state := plan
			scheme, err := serviceEndpointCargoScheme(plan)
			if err != nil {
				return state, err
			}
			state.Authorization = se27AuthMap(scheme)
			return state, nil
		},
		Refresh: func(state serviceEndpointCargoModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointCargoModel, error) {
			if ep.Name != nil {
				state.ServiceEndpointName = types.StringValue(*ep.Name)
			}
			if ep.Description != nil {
				state.Description = types.StringValue(*ep.Description)
			}
			if ep.Url != nil {
				state.URL = types.StringValue(*ep.Url)
			}
			// The user name is not confidential and comes back; the password and the
			// token never do.
			if v, ok := se27ResponseParam(ep, "username"); ok && v != "" {
				state.Username = types.StringValue(v)
			}
			state.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return state, nil
		},
		Key: func(m serviceEndpointCargoModel) (string, string) {
			return m.ID.ValueString(), m.ProjectID.ValueString()
		},
		SetID: func(m serviceEndpointCargoModel, id string) serviceEndpointCargoModel {
			m.ID = types.StringValue(id)
			return m
		},
	}
}

func (r *ServiceEndpointCargoResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	serviceEndpointCargoOps().create(ctx, r.client, req, resp)
}

func (r *ServiceEndpointCargoResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	serviceEndpointCargoOps().read(ctx, r.client, req, resp)
}

func (r *ServiceEndpointCargoResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	serviceEndpointCargoOps().update(ctx, r.client, req, resp)
}

func (r *ServiceEndpointCargoResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	serviceEndpointCargoOps().remove(ctx, r.client, req, resp)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The password and the token are never returned, so they stay null after import and the
// first plan shows them as an in-place change.
func (r *ServiceEndpointCargoResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
