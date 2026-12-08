package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// NewServiceEndpointDockerRegistryResource returns the betterado_serviceendpoint_dockerregistry resource.
func NewServiceEndpointDockerRegistryResource() resource.Resource {
	return newEndpointResource(serviceEndpointDockerRegistrySpec())
}

func serviceEndpointDockerRegistrySpec() endpointSpec {
	return endpointSpec{
		TypeName:     "dockerregistry",
		EndpointType: "dockerregistry",
		Description:  "Manages a Docker Registry Service Connection within Azure DevOps.",
		Style:        endpointStyle{Subject: "docker registry service endpoint"},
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
	}
}
