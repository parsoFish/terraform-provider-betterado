package serviceendpoint

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointGenericGitType is the Azure DevOps endpoint type of a Generic Git service connection.
const (
	serviceEndpointGenericGitType = "git"
	// serviceEndpointGenericGitAccessKey is the endpoint data key holding enable_pipelines_access.
	serviceEndpointGenericGitAccessKey = "accessExternalGitServer"
)

// NewServiceEndpointGenericGitResource returns the betterado_serviceendpoint_generic_git resource.
func NewServiceEndpointGenericGitResource() resource.Resource {
	return newEndpointResource(serviceEndpointGenericGitSpec())
}

// NewServiceEndpointGenericGitDataSource returns the betterado_serviceendpoint_generic_git data source.
func NewServiceEndpointGenericGitDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointGenericGitSpec())
}

func serviceEndpointGenericGitSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "generic_git",
		EndpointType:    serviceEndpointGenericGitType,
		URLAttr:         "repository_url",
		Description:     "Manages a Generic Git Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Generic Git Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"repository_url": rschema.StringAttribute{
				Required:    true,
				Description: "The server URL of the GenericGit git service connection.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^https?://`),
						"must be a valid URL beginning with http:// or https://",
					),
				},
			},
			"username": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The username to use for the GenericGit service git connection.",
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				Default:     stringdefault.StaticString(""),
				Description: "The password or token key to use for the GenericGit git service connection.",
			},
			"enable_pipelines_access": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "A value indicating whether or not to attempt accessing this git server from Azure Pipelines.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"repository_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The server URL of the Generic Git service connection.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username of the Generic Git service connection.",
			},
			"enable_pipelines_access": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether Azure Pipelines may access this git server.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			enableAccess := "true"
			if !plan.boolean("enable_pipelines_access").ValueBool() {
				enableAccess = "false"
			}
			return endpointWire{
				URL:    converter.String(plan.str("repository_url").ValueString()),
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				},
				Data: map[string]string{
					"accessExternalGitServer": enableAccess,
				},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "username", "username")
			if v, ok := responseData(ep, "accessExternalGitServer"); ok {
				state = state.with("enable_pipelines_access", types.BoolValue(v == "true" || v == "True" || v == "1"))
			}
			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"username": types.StringValue(""),
			"password": types.StringValue(""),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			// An endpoint that never recorded the flag grants access, as the resource's default does.
			access := endpointDataValue(ep, serviceEndpointGenericGitAccessKey).ValueString()
			return config.
				with("username", endpointAuthParam(ep, "username")).
				with("enable_pipelines_access", types.BoolValue(access == "" || access == "true" || access == "True" || access == "1")), nil
		},
	}
}
