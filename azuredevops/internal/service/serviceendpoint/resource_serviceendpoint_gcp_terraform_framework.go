package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointGcpTerraformType is the Azure DevOps endpoint type of a GCP Terraform service connection.
const serviceEndpointGcpTerraformType = "GoogleCloudServiceEndpoint"

// NewServiceEndpointGcpTerraformResource returns the betterado_serviceendpoint_gcp_terraform resource.
func NewServiceEndpointGcpTerraformResource() resource.Resource {
	return newEndpointResource(serviceEndpointGcpTerraformSpec())
}

// NewServiceEndpointGcpTerraformDataSource returns the betterado_serviceendpoint_gcp_terraform data source.
func NewServiceEndpointGcpTerraformDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointGcpTerraformSpec())
}

func serviceEndpointGcpTerraformSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "gcp_terraform",
		EndpointType:    serviceEndpointGcpTerraformType,
		Description:     "Manages a GCP Terraform service endpoint within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing GCP Terraform Service Connection within Azure DevOps. The private key is never returned by the API and is not exposed.",
		Common:          endpointCommon{Undescribed: true},
		Style:           endpointStyle{WriteFromResponse: true, ProviderDataSummary: "Unexpected provider data type"},
		Attributes: map[string]rschema.Attribute{
			"private_key": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "Private Key for connecting to the endpoint.",
			},
			"token_uri": rschema.StringAttribute{
				Required:    true,
				Description: "The token uri field in the JSON key file for creating the JSON Web Token.",
			},
			"gcp_project_id": rschema.StringAttribute{
				Required:    true,
				Description: "GCP project ID.",
			},
			"client_email": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The client email field in the JSON key file for creating the JSON Web Token.",
			},
			"scope": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "Scope to be provided.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"token_uri": dschema.StringAttribute{
				Computed:    true,
				Description: "The token uri field in the JSON key file used for creating the JSON Web Token.",
			},
			"gcp_project_id": dschema.StringAttribute{
				Computed:    true,
				Description: "GCP project ID.",
			},
			"client_email": dschema.StringAttribute{
				Computed:    true,
				Description: "The client email field in the JSON key file used for creating the JSON Web Token.",
			},
			"scope": dschema.StringAttribute{
				Computed:    true,
				Description: "Scope provided to the connection.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				Scheme: "JWT",
				Params: map[string]string{
					"Issuer":     plan.str("client_email").ValueString(),
					"Audience":   plan.str("token_uri").ValueString(),
					"Scope":      plan.str("scope").ValueString(),
					"PrivateKey": plan.str("private_key").ValueString(),
				},
				Data: map[string]string{
					"project": plan.str("gcp_project_id").ValueString(),
				},
				URL: converter.String("https://www.googleapis.com/"),
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "client_email", "Issuer")
			state = state.refreshedParam(ep, "token_uri", "Audience")
			state = state.refreshedParam(ep, "scope", "Scope")
			state = state.refreshedData(ep, "gcp_project_id", "project")

			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"client_email": types.StringValue(""),
			"scope":        types.StringValue(""),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("token_uri", endpointAuthParam(ep, "Audience")).with("gcp_project_id", endpointDataValue(ep, "project")).with("client_email", endpointAuthParam(ep, "Issuer")).with("scope", endpointAuthParam(ep, "Scope")), nil
		},
	}
}
