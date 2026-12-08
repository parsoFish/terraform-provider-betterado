package serviceendpoint

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// serviceEndpointVisualStudioMarketplaceType is the endpoint type contributed by the Visual Studio Marketplace publishing extension.
const serviceEndpointVisualStudioMarketplaceType = "TFSMarketplacePublishing"

// NewServiceEndpointVisualStudioMarketplaceResource returns the betterado_serviceendpoint_visualstudiomarketplace resource.
func NewServiceEndpointVisualStudioMarketplaceResource() resource.Resource {
	return newEndpointResource(serviceEndpointVisualStudioMarketplaceSpec())
}

// NewServiceEndpointVisualStudioMarketplaceDataSource returns the betterado_serviceendpoint_visualstudiomarketplace data source.
func NewServiceEndpointVisualStudioMarketplaceDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointVisualStudioMarketplaceSpec())
}

func serviceEndpointVisualStudioMarketplaceSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "visualstudiomarketplace",
		EndpointType:    serviceEndpointVisualStudioMarketplaceType,
		Description:     "Manages a Visual Studio Marketplace Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Visual Studio Marketplace Service Connection within Azure DevOps. The token and the password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The Visual Studio Marketplace URL.",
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
							Description: "The access token.",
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
							Description: "The username.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The password.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The Visual Studio Marketplace URL.",
			},
		},
		Expand:           expandTokenOrBasic,
		ImportEmptyLists: []string{"authentication_token", "authentication_basic"},
	}
}
