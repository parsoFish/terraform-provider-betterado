package serviceendpoint

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// serviceEndpointJFrogPlatformV2Type is the endpoint type contributed by the JFrog
// marketplace extension; the resource writes the same type.
const serviceEndpointJFrogPlatformV2Type = "jfrogPlatformService"

// NewServiceEndpointJFrogPlatformV2Resource returns the betterado_serviceendpoint_jfrog_platform_v2 resource.
func NewServiceEndpointJFrogPlatformV2Resource() resource.Resource {
	return newEndpointResource(serviceEndpointJFrogPlatformV2Spec())
}

// NewServiceEndpointJFrogPlatformV2DataSource returns the betterado_serviceendpoint_jfrog_platform_v2 data source.
func NewServiceEndpointJFrogPlatformV2DataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointJFrogPlatformV2Spec())
}

func serviceEndpointJFrogPlatformV2Spec() endpointSpec {
	return endpointSpec{
		TypeName:        "jfrog_platform_v2",
		EndpointType:    serviceEndpointJFrogPlatformV2Type,
		Description:     "Manages a JFrog Platform V2 Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing JFrog Platform V2 Service Connection within Azure DevOps. The token and password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the JFrog Platform Server.",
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
							Description: "The JFrog Platform access token.",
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
							Description: "The JFrog Platform user name.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The JFrog Platform password.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "Url for the JFrog Platform Server.",
			},
		},
		Expand: expandTokenOrBasic,
	}
}
