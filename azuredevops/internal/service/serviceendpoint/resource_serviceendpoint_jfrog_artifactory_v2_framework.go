package serviceendpoint

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// serviceEndpointJFrogArtifactoryV2Type is the endpoint type contributed by the JFrog
// marketplace extension; the resource writes the same type.
const serviceEndpointJFrogArtifactoryV2Type = "jfrogArtifactoryService"

// NewServiceEndpointJFrogArtifactoryV2Resource returns the betterado_serviceendpoint_jfrog_artifactory_v2 resource.
func NewServiceEndpointJFrogArtifactoryV2Resource() resource.Resource {
	return newEndpointResource(serviceEndpointJFrogArtifactoryV2Spec())
}

// NewServiceEndpointJFrogArtifactoryV2DataSource returns the betterado_serviceendpoint_jfrog_artifactory_v2 data source.
func NewServiceEndpointJFrogArtifactoryV2DataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointJFrogArtifactoryV2Spec())
}

func serviceEndpointJFrogArtifactoryV2Spec() endpointSpec {
	return endpointSpec{
		TypeName:        "jfrog_artifactory_v2",
		EndpointType:    serviceEndpointJFrogArtifactoryV2Type,
		Description:     "Manages a JFrog Artifactory V2 Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing JFrog Artifactory V2 Service Connection within Azure DevOps. The token and password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the JFrog Artifactory Server.",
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
							Description: "The JFrog Artifactory access token.",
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
							Description: "The JFrog Artifactory user name.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The JFrog Artifactory password.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "Url for the JFrog Artifactory Server.",
			},
		},
		Expand: expandTokenOrBasic,
	}
}
