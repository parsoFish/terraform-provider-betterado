package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointAzureClassicResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointAzureClassicResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointAzureClassicResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointAzureClassicResource)(nil)
)

const (
	// serviceEndpointAzureClassicType is the endpoint type of an Azure Classic connection.
	serviceEndpointAzureClassicType          = "azure"
	serviceEndpointAzureClassicSchemeBasic   = "UsernamePassword"
	serviceEndpointAzureClassicSchemeCert    = "Certificate"
	serviceEndpointAzureClassicDefaultEnv    = "AzureCloud"
	serviceEndpointAzureClassicDataEnv       = "environment"
	serviceEndpointAzureClassicDataSubID     = "subscriptionId"
	serviceEndpointAzureClassicDataSubName   = "subscriptionName"
	serviceEndpointAzureClassicParamUsername = "username"
	serviceEndpointAzureClassicParamPassword = "password"
	serviceEndpointAzureClassicParamCert     = "certificate"
)

// serviceEndpointAzureClassicURLs maps each Azure environment to the
// management endpoint the service connection targets; the endpoint URL is
// derived from the environment.
var serviceEndpointAzureClassicURLs = map[string]string{
	"AzureCloud":        "https://management.core.windows.net/",
	"AzureChinaCloud":   "https://management.core.chinacloudapi.cn/",
	"AzureUSGovernment": "https://management.core.usgovcloudapi.net/",
	"AzureGermanCloud":  "https://management.core.cloudapi.de/",
}

// serviceEndpointAzureClassicEnvironments lists the environments in a stable order.
var serviceEndpointAzureClassicEnvironments = []string{"AzureCloud", "AzureChinaCloud", "AzureUSGovernment", "AzureGermanCloud"}

// ServiceEndpointAzureClassicResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_azure_classic.
type ServiceEndpointAzureClassicResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAzureClassicResource is the constructor for the framework provider.
func NewServiceEndpointAzureClassicResource() resource.Resource {
	return &ServiceEndpointAzureClassicResource{}
}

type serviceEndpointAzureClassicModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	Environment         types.String `tfsdk:"environment"`
	URL                 types.String `tfsdk:"url"`
	SubscriptionID      types.String `tfsdk:"subscription_id"`
	SubscriptionName    types.String `tfsdk:"subscription_name"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	Certificate         types.String `tfsdk:"certificate"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointAzureClassicResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_azure_classic"
}

func (r *ServiceEndpointAzureClassicResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure Classic Service Connection within Azure DevOps. Authenticate with either a user name and password (`username` and `password`) or a management certificate (`certificate`), not both. The service does not validate the credentials on create.",
		Attributes: map[string]schema.Attribute{
			"id":                    se27IDAttribute(),
			"project_id":            se27ProjectIDAttribute(),
			"service_endpoint_name": se27NameAttribute(),
			"description":           se27DescriptionAttribute(),
			"environment": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointAzureClassicDefaultEnv),
				Description: "The Azure environment of the subscription: one of AzureCloud, AzureChinaCloud, AzureUSGovernment or AzureGermanCloud. Defaults to AzureCloud.",
				Validators:  []validator.String{stringvalidator.OneOf(serviceEndpointAzureClassicEnvironments...)},
			},
			// No UseStateForUnknown: the URL follows the environment, which can change.
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The management endpoint URL, derived from the environment.",
			},
			"subscription_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Azure subscription, from the publish settings file.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"subscription_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the Azure subscription, from the publish settings file.",
				Validators:  se27NonBlankValidators(),
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "The work or school account user name (UsernamePassword scheme). Requires password. Conflicts with certificate.",
				Validators:  se27NonBlankValidators(),
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password (UsernamePassword scheme). Requires username. Never returned by the service, so it is not read back or set on import.",
				Validators:  se27NonBlankValidators(),
			},
			"certificate": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The management certificate from the publish settings file (Certificate scheme). Conflicts with username and password. Never returned by the service, so it is not read back or set on import.",
				Validators:  se27NonBlankValidators(),
			},
			"authorization": se27AuthorizationAttribute(),
		},
	}
}

// ConfigValidators requires exactly one authentication method: a user name
// with its password, or a certificate.
func (r *ServiceEndpointAzureClassicResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("username"), path.MatchRoot("certificate")),
		resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
	}
}

func (r *ServiceEndpointAzureClassicResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = se27ConfigureResource(req, resp)
}

// serviceEndpointAzureClassicScheme returns the authorization scheme the plan selects.
func serviceEndpointAzureClassicScheme(m serviceEndpointAzureClassicModel) (string, error) {
	switch {
	case !m.Certificate.IsNull() && m.Certificate.ValueString() != "":
		return serviceEndpointAzureClassicSchemeCert, nil
	case !m.Username.IsNull() && m.Username.ValueString() != "":
		return serviceEndpointAzureClassicSchemeBasic, nil
	default:
		return "", fmt.Errorf("one of certificate or username and password must be set")
	}
}

// serviceEndpointAzureClassicURL derives the endpoint URL from the environment.
func serviceEndpointAzureClassicURL(environment string) (string, error) {
	u, ok := serviceEndpointAzureClassicURLs[environment]
	if !ok {
		return "", fmt.Errorf("unknown Azure environment %q", environment)
	}
	return u, nil
}

func serviceEndpointAzureClassicOps() se27Ops[serviceEndpointAzureClassicModel] {
	return se27Ops[serviceEndpointAzureClassicModel]{
		Build: func(m serviceEndpointAzureClassicModel, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
			scheme, err := serviceEndpointAzureClassicScheme(m)
			if err != nil {
				return nil, err
			}
			endpointURL, err := serviceEndpointAzureClassicURL(m.Environment.ValueString())
			if err != nil {
				return nil, err
			}
			params := map[string]string{}
			if scheme == serviceEndpointAzureClassicSchemeCert {
				params[serviceEndpointAzureClassicParamCert] = m.Certificate.ValueString()
			} else {
				params[serviceEndpointAzureClassicParamUsername] = m.Username.ValueString()
				params[serviceEndpointAzureClassicParamPassword] = m.Password.ValueString()
			}
			return se27BuildEndpoint(se27EndpointSpec{
				ProjectID:   m.ProjectID.ValueString(),
				Name:        m.ServiceEndpointName.ValueString(),
				Description: m.Description.ValueString(),
				Type:        serviceEndpointAzureClassicType,
				URL:         endpointURL,
				Scheme:      scheme,
				AuthParams:  params,
				Data: map[string]string{
					serviceEndpointAzureClassicDataEnv:     m.Environment.ValueString(),
					serviceEndpointAzureClassicDataSubID:   m.SubscriptionID.ValueString(),
					serviceEndpointAzureClassicDataSubName: m.SubscriptionName.ValueString(),
				},
			}, id)
		},
		FromWrite: func(plan serviceEndpointAzureClassicModel, _ *serviceendpoint.ServiceEndpoint) (serviceEndpointAzureClassicModel, error) {
			state := plan
			scheme, err := serviceEndpointAzureClassicScheme(plan)
			if err != nil {
				return state, err
			}
			endpointURL, err := serviceEndpointAzureClassicURL(plan.Environment.ValueString())
			if err != nil {
				return state, err
			}
			state.URL = types.StringValue(endpointURL)
			state.Authorization = se27AuthMap(scheme)
			return state, nil
		},
		Refresh: func(state serviceEndpointAzureClassicModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointAzureClassicModel, error) {
			if ep.Name != nil {
				state.ServiceEndpointName = types.StringValue(*ep.Name)
			}
			if ep.Description != nil {
				state.Description = types.StringValue(*ep.Description)
			}
			if ep.Url != nil {
				state.URL = types.StringValue(*ep.Url)
			}
			v, ok := se27ResponseData(ep, serviceEndpointAzureClassicDataEnv)
			state.Environment = se27ReadString(state.Environment, v, ok)
			v, ok = se27ResponseData(ep, serviceEndpointAzureClassicDataSubID)
			state.SubscriptionID = se27ReadString(state.SubscriptionID, v, ok)
			v, ok = se27ResponseData(ep, serviceEndpointAzureClassicDataSubName)
			state.SubscriptionName = se27ReadString(state.SubscriptionName, v, ok)
			// The user name is not confidential and comes back; the password and the
			// certificate never do.
			if v, ok := se27ResponseParam(ep, serviceEndpointAzureClassicParamUsername); ok && v != "" {
				state.Username = types.StringValue(v)
			}
			state.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return state, nil
		},
		Key: func(m serviceEndpointAzureClassicModel) (string, string) {
			return m.ID.ValueString(), m.ProjectID.ValueString()
		},
		SetID: func(m serviceEndpointAzureClassicModel, id string) serviceEndpointAzureClassicModel {
			m.ID = types.StringValue(id)
			return m
		},
	}
}

func (r *ServiceEndpointAzureClassicResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	serviceEndpointAzureClassicOps().create(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAzureClassicResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	serviceEndpointAzureClassicOps().read(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAzureClassicResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	serviceEndpointAzureClassicOps().update(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAzureClassicResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	serviceEndpointAzureClassicOps().remove(ctx, r.client, req, resp)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The password and the certificate are never returned, so they stay null after import
// and the first plan shows them as an in-place change.
func (r *ServiceEndpointAzureClassicResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
