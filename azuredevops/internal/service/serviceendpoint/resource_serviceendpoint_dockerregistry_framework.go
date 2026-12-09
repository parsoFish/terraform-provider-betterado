package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// NewServiceEndpointDockerRegistryResource returns the betterado_serviceendpoint_dockerregistry resource.
func NewServiceEndpointDockerRegistryResource() resource.Resource {
	return newEndpointResource(serviceEndpointDockerRegistrySpec())
}

// NewServiceEndpointDockerRegistryDataSource returns the betterado_serviceendpoint_dockerregistry data source.
func NewServiceEndpointDockerRegistryDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointDockerRegistrySpec())
}

func serviceEndpointDockerRegistrySpec() endpointSpec {
	return endpointSpec{
		TypeName:        "dockerregistry",
		EndpointType:    "dockerregistry",
		Description:     "Manages a Docker Registry Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Docker Registry service endpoint.",
		Style:           endpointStyle{Subject: "docker registry service endpoint", DataLegacyLookup: true, DataNoValidators: true, DataFillsEverything: true, DataNoAuthorization: true},
		Attributes: map[string]rschema.Attribute{
			"docker_registry": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("https://index.docker.io/v1/"),
				Description: "The DockerRegistry registry which should be used.",
			},
			"docker_username": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The DockerRegistry username which should be used.",
			},
			"docker_password": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				Default:     stringdefault.StaticString(""),
				Description: "The DockerRegistry password which should be used.",
			},
			"docker_email": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The DockerRegistry email address which should be used.",
			},
			"registry_type": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("DockerHub"),
				Description: "The registry type. Either 'DockerHub' or 'Others'.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
				Validators: []validator.String{
					stringvalidator.OneOf("DockerHub", "Others"),
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"service_endpoint_id": dschema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{validate.UUIDStringOrEmpty()},
				Computed:    true,
				Description: "The service endpoint ID.",
			},
			"service_endpoint_name": dschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The service endpoint name.",
			},
			"docker_registry": dschema.StringAttribute{
				Computed:    true,
				Description: "The DockerRegistry registry.",
			},
			"docker_username": dschema.StringAttribute{
				Computed:    true,
				Description: "The DockerRegistry username.",
			},
			"docker_password": dschema.StringAttribute{
				Computed:    true,
				Sensitive:   true,
				Description: "The DockerRegistry password. Always empty: the service does not return the password of a service connection.",
			},
			"docker_email": dschema.StringAttribute{
				Computed:    true,
				Description: "The DockerRegistry email address.",
			},
			"registry_type": dschema.StringAttribute{
				Computed:    true,
				Description: "The registry type (DockerHub or Others).",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"registry": plan.str("docker_registry").ValueString(),
					"username": plan.str("docker_username").ValueString(),
					"password": plan.str("docker_password").ValueString(),
					"email":    plan.str("docker_email").ValueString(),
				},
				Data: map[string]string{
					"registrytype": plan.str("registry_type").ValueString(),
				},
				URL: converter.String("https://hub.docker.com/"),
			}, nil
		},
		Refresh: func(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "docker_registry", "registry")
			state = state.refreshedParam(ep, "docker_email", "email")
			state = state.refreshedParam(ep, "docker_username", "username")
			state = state.refreshedData(ep, "registry_type", "registrytype")
			if responseScheme(ep) == "" {
				state = state.with(attrEndpointAuth, authorizationMap(ctx, "UsernamePassword"))
			}
			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"docker_username": types.StringValue(""),
			"docker_password": types.StringValue(""),
			"docker_email":    types.StringValue(""),
		},
		DataFill: func(ctx context.Context, base endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointDockerRegistrySpec().dataAttrTypes()
			config, diags := modelOf[serviceEndpointDockerRegistryDataModel](ctx, attrTypes, base)
			if diags.HasError() {
				return base, diags
			}
			config.ServiceEndpointID = types.StringValue(ep.Id.String())
			if ep.Name != nil {
				config.ServiceEndpointName = types.StringValue(*ep.Name)
			}
			config.Description = endpointString(ep.Description)

			if ep.Authorization != nil && ep.Authorization.Parameters != nil {
				params := *ep.Authorization.Parameters
				if v, ok := params["registry"]; ok {
					config.DockerRegistry = types.StringValue(v)
				}
				if v, ok := params["email"]; ok {
					config.DockerEmail = types.StringValue(v)
				}
				if v, ok := params["username"]; ok {
					config.DockerUsername = types.StringValue(v)
				}
			}

			if ep.Data != nil {
				if v, ok := (*ep.Data)["registrytype"]; ok {
					config.RegistryType = types.StringValue(v)
				}
			}
			values, d := valuesOf(ctx, attrTypes, config)
			diags.Append(d...)
			return values, diags
		},
	}
}

// serviceEndpointDockerRegistryDataModel is the data source state model.
type serviceEndpointDockerRegistryDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	DockerRegistry      types.String `tfsdk:"docker_registry"`
	DockerUsername      types.String `tfsdk:"docker_username"`
	DockerPassword      types.String `tfsdk:"docker_password"`
	DockerEmail         types.String `tfsdk:"docker_email"`
	RegistryType        types.String `tfsdk:"registry_type"`
}
