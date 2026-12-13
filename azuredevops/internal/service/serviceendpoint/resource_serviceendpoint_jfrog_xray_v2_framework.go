package serviceendpoint

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// serviceEndpointJFrogXRayV2Type is the endpoint type contributed by the JFrog
// marketplace extension; the resource writes the same type.
const serviceEndpointJFrogXRayV2Type = "jfrogXrayService"

// NewServiceEndpointJFrogXRayV2Resource returns the betterado_serviceendpoint_jfrog_xray_v2 resource.
func NewServiceEndpointJFrogXRayV2Resource() resource.Resource {
	return newEndpointResource(serviceEndpointJFrogXRayV2Spec())
}

// NewServiceEndpointJFrogXRayV2DataSource returns the betterado_serviceendpoint_jfrog_xray_v2 data source.
func NewServiceEndpointJFrogXRayV2DataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointJFrogXRayV2Spec())
}

func serviceEndpointJFrogXRayV2Spec() endpointSpec {
	return endpointSpec{
		TypeName:        "jfrog_xray_v2",
		EndpointType:    serviceEndpointJFrogXRayV2Type,
		Description:     "Manages a JFrog XRay V2 Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing JFrog XRay V2 Service Connection within Azure DevOps. The token and password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the JFrog XRay Server.",
			},
		},
		Blocks: map[string]rschema.Block{
			"authentication_token": rschema.ListNestedBlock{
				Description: "Token authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"token": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The JFrog XRay access token.",
						},
					},
				},
			},
			"authentication_basic": rschema.ListNestedBlock{
				Description: "Username/password authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"username": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The JFrog XRay user name.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The JFrog XRay password.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "Url for the JFrog XRay Server.",
			},
		},
		Expand: expandTokenOrBasic,
	}
}
