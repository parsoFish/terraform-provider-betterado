package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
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

// NewServiceEndpointAzureClassicResource returns the betterado_serviceendpoint_azure_classic resource.
func NewServiceEndpointAzureClassicResource() resource.Resource {
	return newEndpointResource(serviceEndpointAzureClassicSpec())
}

// NewServiceEndpointAzureClassicDataSource returns the betterado_serviceendpoint_azure_classic data source.
func NewServiceEndpointAzureClassicDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAzureClassicSpec())
}

func serviceEndpointAzureClassicSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "azure_classic",
		EndpointType:    serviceEndpointAzureClassicType,
		Description:     "Manages an Azure Classic Service Connection within Azure DevOps. Authenticate with either a user name and password (`username` and `password`) or a management certificate (`certificate`), not both. The service does not validate the credentials on create.",
		DataDescription: "Use this data source to access information about an existing Azure Classic Service Connection. The password and the certificate are never returned by the service and are not exposed.",
		Common:          modernCommon(),
		Style:           modernStyle(),
		Attributes: map[string]rschema.Attribute{
			"environment": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointAzureClassicDefaultEnv),
				Description: "The Azure environment of the subscription: one of AzureCloud, AzureChinaCloud, AzureUSGovernment or AzureGermanCloud. Defaults to AzureCloud.",
				Validators:  []validator.String{stringvalidator.OneOf(serviceEndpointAzureClassicEnvironments...)},
			},
			"url": rschema.StringAttribute{
				Computed:    true,
				Description: "The management endpoint URL, derived from the environment.",
			},
			"subscription_id": rschema.StringAttribute{
				Required:    true,
				Description: "The ID of the Azure subscription, from the publish settings file.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"subscription_name": rschema.StringAttribute{
				Required:    true,
				Description: "The name of the Azure subscription, from the publish settings file.",
				Validators:  nonBlankValidators(),
			},
			"username": rschema.StringAttribute{
				Optional:    true,
				Description: "The work or school account user name (UsernamePassword scheme). Requires password. Conflicts with certificate.",
				Validators:  nonBlankValidators(),
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password (UsernamePassword scheme). Requires username. Never returned by the service, so it is not read back or set on import.",
				Validators:  nonBlankValidators(),
			},
			"certificate": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The management certificate from the publish settings file (Certificate scheme). Conflicts with username and password. Never returned by the service, so it is not read back or set on import.",
				Validators:  nonBlankValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"environment":       dschema.StringAttribute{Computed: true, Description: "The Azure environment of the subscription."},
			"url":               dschema.StringAttribute{Computed: true, Description: "The management endpoint URL."},
			"subscription_id":   dschema.StringAttribute{Computed: true, Description: "The ID of the Azure subscription."},
			"subscription_name": dschema.StringAttribute{Computed: true, Description: "The name of the Azure subscription."},
			"username":          dschema.StringAttribute{Computed: true, Description: "The user name; empty for a certificate based connection."},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{
				resourcevalidator.ExactlyOneOf(path.MatchRoot("username"), path.MatchRoot("certificate")),
				resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
			}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			scheme, err := serviceEndpointAzureClassicScheme(plan)
			if err != nil {
				return endpointWire{}, expandError(err)
			}
			endpointURL, err := serviceEndpointAzureClassicURL(plan.str("environment").ValueString())
			if err != nil {
				return endpointWire{}, expandError(err)
			}
			params := map[string]string{}
			if scheme == serviceEndpointAzureClassicSchemeCert {
				params[serviceEndpointAzureClassicParamCert] = plan.str("certificate").ValueString()
			} else {
				params[serviceEndpointAzureClassicParamUsername] = plan.str("username").ValueString()
				params[serviceEndpointAzureClassicParamPassword] = plan.str("password").ValueString()
			}
			return modernWire(endpointURL, scheme, params, map[string]string{
				serviceEndpointAzureClassicDataEnv:     plan.str("environment").ValueString(),
				serviceEndpointAzureClassicDataSubID:   plan.str("subscription_id").ValueString(),
				serviceEndpointAzureClassicDataSubName: plan.str("subscription_name").ValueString(),
			}), nil
		},
		WriteState: func(ctx context.Context, plan, _ endpointValues, _ *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error) {
			endpointURL, err := serviceEndpointAzureClassicURL(plan.str("environment").ValueString())
			if err != nil {
				return plan, err
			}
			return plan.with("url", types.StringValue(endpointURL)).with(attrEndpointAuth, authorizationMap(ctx, wire.Scheme)), nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			v, ok := responseData(ep, serviceEndpointAzureClassicDataEnv)
			state = state.with("environment", keptUnlessReturned(state.str("environment"), v, ok))
			v, ok = responseData(ep, serviceEndpointAzureClassicDataSubID)
			state = state.with("subscription_id", keptUnlessReturned(state.str("subscription_id"), v, ok))
			v, ok = responseData(ep, serviceEndpointAzureClassicDataSubName)
			state = state.with("subscription_name", keptUnlessReturned(state.str("subscription_name"), v, ok))
			// The user name is not confidential and comes back; the password and the certificate never do.
			return state.refreshedParamNonEmpty(ep, "username", serviceEndpointAzureClassicParamUsername), nil
		},
		// The service does not validate classic credentials on create, and lists an
		// endpoint it could not validate only when asked.
		DataIncludeFailed: true,
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("environment", endpointDataValue(ep, "environment")).with("subscription_id", endpointDataValue(ep, "subscriptionId")).with("subscription_name", endpointDataValue(ep, "subscriptionName")).with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}

// serviceEndpointAzureClassicScheme returns the authorization scheme the plan selects.
func serviceEndpointAzureClassicScheme(plan endpointValues) (string, error) {
	switch {
	case stringSet(plan.str("certificate")):
		return serviceEndpointAzureClassicSchemeCert, nil
	case stringSet(plan.str("username")):
		return serviceEndpointAzureClassicSchemeBasic, nil
	default:
		return "", fmt.Errorf("one of certificate or username and password must be set")
	}
}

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

// serviceEndpointAzureClassicURL derives the endpoint URL from the environment.
func serviceEndpointAzureClassicURL(environment string) (string, error) {
	u, ok := serviceEndpointAzureClassicURLs[environment]
	if !ok {
		return "", fmt.Errorf("unknown Azure environment %q", environment)
	}
	return u, nil
}
