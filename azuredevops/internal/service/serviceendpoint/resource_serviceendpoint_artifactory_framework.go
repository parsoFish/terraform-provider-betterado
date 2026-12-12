package serviceendpoint

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// serviceEndpointArtifactoryType is the endpoint type contributed by the JFrog Artifactory extension.
const serviceEndpointArtifactoryType = "artifactoryService"

// NewServiceEndpointArtifactoryResource returns the betterado_serviceendpoint_artifactory resource.
func NewServiceEndpointArtifactoryResource() resource.Resource {
	return newEndpointResource(serviceEndpointArtifactorySpec())
}

// NewServiceEndpointArtifactoryDataSource returns the betterado_serviceendpoint_artifactory data source.
func NewServiceEndpointArtifactoryDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointArtifactorySpec())
}

func serviceEndpointArtifactorySpec() endpointSpec {
	return endpointSpec{
		TypeName:        "artifactory",
		EndpointType:    serviceEndpointArtifactoryType,
		Description:     "Manages an Artifactory Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Artifactory Service Connection within Azure DevOps. The token and the password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the Artifactory Server.",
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
							Description: "The Artifactory access token.",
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
							Description: "The Artifactory user name.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The Artifactory password.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Artifactory server.",
			},
		},
		Expand:           expandTokenOrBasic,
		ImportEmptyLists: []string{"authentication_token", "authentication_basic"},
	}
}
