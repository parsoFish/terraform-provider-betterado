package serviceendpoint

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointAwsType is the endpoint type contributed by the AWS Toolkit
// for Azure DevOps extension, as the service lists it.
const serviceEndpointAwsType = "AWS"

// NewServiceEndpointAwsResource returns the betterado_serviceendpoint_aws resource.
func NewServiceEndpointAwsResource() resource.Resource {
	return newEndpointResource(serviceEndpointAwsSpec())
}

// NewServiceEndpointAwsDataSource returns the betterado_serviceendpoint_aws data source.
func NewServiceEndpointAwsDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAwsSpec())
}

func serviceEndpointAwsSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "aws",
		EndpointType:    "aws",
		DataType:        serviceEndpointAwsType,
		Description:     "Manages an AWS service endpoint within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing AWS Service Connection within Azure DevOps. The secret access key and session token are never returned by the API and are not exposed.",
		Common:          endpointCommon{Undescribed: true},
		Style:           endpointStyle{WriteFromResponse: true, ProviderDataSummary: "Unexpected provider data type"},
		Attributes: map[string]rschema.Attribute{
			"access_key_id": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The AWS access key ID for signing programmatic requests.",
			},
			"secret_access_key": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				Default:     stringdefault.StaticString(""),
				Description: "The AWS secret access key for signing programmatic requests.",
			},
			"session_token": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				Default:     stringdefault.StaticString(""),
				Description: "The AWS session token for signing programmatic requests.",
			},
			"role_to_assume": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Amazon Resource Name (ARN) of the role to assume.",
			},
			"role_session_name": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "Optional identifier for the assumed role session.",
			},
			"external_id": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "A unique identifier that is used by third parties when assuming roles in their customers' accounts.",
			},
			"use_oidc": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Enable this to attempt getting credentials with OIDC token from Azure Devops.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"access_key_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The AWS access key ID for signing programmatic requests.",
			},
			"role_to_assume": dschema.StringAttribute{
				Computed:    true,
				Description: "The Amazon Resource Name (ARN) of the role to assume.",
			},
			"role_session_name": dschema.StringAttribute{
				Computed:    true,
				Description: "Identifier for the assumed role session.",
			},
			"external_id": dschema.StringAttribute{
				Computed:    true,
				Description: "A unique identifier that is used by third parties when assuming roles in their customers' accounts.",
			},
			"use_oidc": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether credentials are obtained with an OIDC token from Azure DevOps.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"username":        plan.str("access_key_id").ValueString(),
					"password":        plan.str("secret_access_key").ValueString(),
					"sessionToken":    plan.str("session_token").ValueString(),
					"assumeRoleArn":   plan.str("role_to_assume").ValueString(),
					"roleSessionName": plan.str("role_session_name").ValueString(),
					"externalId":      plan.str("external_id").ValueString(),
					"useOIDC":         strconv.FormatBool(plan.boolean("use_oidc").ValueBool()),
				},
				URL: converter.String("https://aws.amazon.com/"),
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "access_key_id", "username")
			state = state.refreshedParam(ep, "role_to_assume", "assumeRoleArn")
			state = state.refreshedParam(ep, "role_session_name", "roleSessionName")
			state = state.refreshedParam(ep, "external_id", "externalId")
			if raw, ok := responseParam(ep, "useOIDC"); ok && raw != "" {
				if b, err := strconv.ParseBool(raw); err == nil {
					state = state.with("use_oidc", types.BoolValue(b))
				}
			}
			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"access_key_id":     types.StringValue(""),
			"secret_access_key": types.StringValue(""),
			"session_token":     types.StringValue(""),
			"role_to_assume":    types.StringValue(""),
			"role_session_name": types.StringValue(""),
			"external_id":       types.StringValue(""),
			"use_oidc":          types.BoolValue(false),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			// useOIDC is a boolean the service stores as a string; absent or unparsable means false.
			useOIDC, err := strconv.ParseBool(endpointAuthParam(ep, "useOIDC").ValueString())
			return config.
				with("access_key_id", endpointAuthParam(ep, "username")).
				with("role_to_assume", endpointAuthParam(ep, "assumeRoleArn")).
				with("role_session_name", endpointAuthParam(ep, "roleSessionName")).
				with("external_id", endpointAuthParam(ep, "externalId")).
				with("use_oidc", types.BoolValue(err == nil && useOIDC)), nil
		},
	}
}
