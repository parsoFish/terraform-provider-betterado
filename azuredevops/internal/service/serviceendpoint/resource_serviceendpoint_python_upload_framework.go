package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

const (
	// serviceEndpointPythonUploadType is the endpoint type of a Python package
	// upload connection.
	serviceEndpointPythonUploadType = "externalPythonUploadFeed"
	// serviceEndpointPythonUploadNameKey is the data entry that holds the
	// repository name twine uploads to.
	serviceEndpointPythonUploadNameKey = "EndpointName"
	// serviceEndpointPythonUploadMaxNameLength is the longest repository name
	// the service accepts.
	serviceEndpointPythonUploadMaxNameLength = 50
)

// NewServiceEndpointPythonUploadResource returns the betterado_serviceendpoint_python_upload resource.
func NewServiceEndpointPythonUploadResource() resource.Resource {
	return newEndpointResource(serviceEndpointPythonUploadSpec())
}

// NewServiceEndpointPythonUploadDataSource returns the betterado_serviceendpoint_python_upload data source.
func NewServiceEndpointPythonUploadDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointPythonUploadSpec())
}

func serviceEndpointPythonUploadSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "python_upload",
		EndpointType:    serviceEndpointPythonUploadType,
		DataType:        serviceEndpointPythonUploadType,
		Description:     "Manages a Python package upload Service Connection (a Python feed pipelines publish packages to) within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Python package upload Service Connection within Azure DevOps. The password and token are never returned by the API and are not exposed.",
		Common:          sePythonFeedCommon(),
		Style:           feedRepoStyle(),
		Attributes: sePythonFeedAttributes("The upload URL of the Python feed, `https://upload.pypi.org/legacy` for pypi.org.", map[string]rschema.Attribute{
			"repository_name": requiredString(
				"The unique repository name used for `twine upload`, at most 50 characters without spaces.",
				stringvalidator.LengthBetween(1, serviceEndpointPythonUploadMaxNameLength),
				stringvalidator.RegexMatches(sePythonFeedRepositoryNamePattern, "must not contain whitespace"),
			),
		}),
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The upload URL of the Python feed.",
			},
			"repository_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The repository name used for `twine upload`.",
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
		Expand: sePythonFeedExpand(func(plan endpointValues) map[string]string {
			return map[string]string{serviceEndpointPythonUploadNameKey: plan.str("repository_name").ValueString()}
		}),
		WriteState: feedRepoWriteState,
		Refresh: sePythonFeedRefresh(func(state endpointValues, ep *serviceendpoint.ServiceEndpoint) endpointValues {
			return state.with("repository_name", seFeedRepoReadData(ep, serviceEndpointPythonUploadNameKey))
		}),
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.
				with("repository_name", endpointDataValue(ep, serviceEndpointPythonUploadNameKey)).
				with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
