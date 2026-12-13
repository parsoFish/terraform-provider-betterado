package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointArgoCDType is the endpoint type contributed by the ArgoCD
// marketplace extension; betterado_serviceendpoint_argocd creates it.
const serviceEndpointArgoCDType = "argocd"

// NewServiceEndpointArgoCDResource returns the betterado_serviceendpoint_argocd resource.
func NewServiceEndpointArgoCDResource() resource.Resource {
	return newEndpointResource(serviceEndpointArgoCDSpec())
}

// NewServiceEndpointArgoCDDataSource returns the betterado_serviceendpoint_argocd data source.
func NewServiceEndpointArgoCDDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointArgoCDSpec())
}

func serviceEndpointArgoCDSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "argocd",
		EndpointType:    serviceEndpointArgoCDType,
		Description:     "Manages an ArgoCD Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing ArgoCD Service Connection within Azure DevOps. The token and password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": requiredString("Url for the ArgoCD Server."),
			"authentication_token": rschema.ListNestedAttribute{
				Optional:    true,
				Description: "An authentication_token block as documented below.",
				NestedObject: rschema.NestedAttributeObject{Attributes: map[string]rschema.Attribute{
					"token": requiredSecret("The ArgoCD access token."),
				}},
			},
			"authentication_basic": rschema.ListNestedAttribute{
				Optional:    true,
				Description: "An authentication_basic block as documented below.",
				NestedObject: rschema.NestedAttributeObject{Attributes: map[string]rschema.Attribute{
					"username": requiredSecret("The ArgoCD user name."),
					"password": requiredSecret("The ArgoCD password."),
				}},
			},
		},
		DataAttributes: map[string]dschema.Attribute{"url": dataString("Url for the ArgoCD Server.")},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire := endpointWire{Scheme: "Token", Params: map[string]string{}, URL: converter.String(plan.str("url").ValueString())}
			if token, ok := plan.first("authentication_token"); ok {
				wire.Params["apitoken"] = token.str("token").ValueString()
				return wire, nil
			}
			if basic, ok := plan.first("authentication_basic"); ok {
				wire.Scheme = "UsernamePassword"
				wire.Params["username"] = basic.str("username").ValueString()
				wire.Params["password"] = basic.str("password").ValueString()
			}
			return wire, nil
		},
	}
}
