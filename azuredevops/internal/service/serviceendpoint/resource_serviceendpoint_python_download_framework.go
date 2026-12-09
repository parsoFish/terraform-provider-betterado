package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// serviceEndpointPythonDownloadType is the endpoint type of a Python package
// download connection.
const serviceEndpointPythonDownloadType = "externalPythonDownloadFeed"

// NewServiceEndpointPythonDownloadResource returns the betterado_serviceendpoint_python_download resource.
func NewServiceEndpointPythonDownloadResource() resource.Resource {
	return newEndpointResource(serviceEndpointPythonDownloadSpec())
}

// NewServiceEndpointPythonDownloadDataSource returns the betterado_serviceendpoint_python_download data source.
func NewServiceEndpointPythonDownloadDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointPythonDownloadSpec())
}

func serviceEndpointPythonDownloadSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "python_download",
		EndpointType:    serviceEndpointPythonDownloadType,
		DataType:        serviceEndpointPythonDownloadType,
		Description:     "Manages a Python package download Service Connection (a Python feed pipelines install packages from) within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Python package download Service Connection within Azure DevOps. The password and token are never returned by the API and are not exposed.",
		Common:          sePythonFeedCommon(),
		Style:           feedRepoStyle(),
		Attributes:      sePythonFeedAttributes("The download URL of the Python feed.", nil),
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The download URL of the Python feed.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication; empty for a personal access token.",
			},
			"authorization": dschema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme (`UsernamePassword` or `Token`).",
			},
		},
		ConfigValidators: sePythonFeedConfigValidators,
		Expand:           sePythonFeedExpand(nil),
		WriteState:       feedRepoWriteState,
		Refresh:          sePythonFeedRefresh(nil),
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
