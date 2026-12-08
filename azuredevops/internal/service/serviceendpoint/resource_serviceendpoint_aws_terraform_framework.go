package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

const (
	// serviceEndpointAwsTerraformType is the endpoint type of an AWS for Terraform connection
	// (contributed by a marketplace extension).
	serviceEndpointAwsTerraformType = "AWSServiceEndpoint"
	// serviceEndpointAwsTerraformURL is the fixed address the endpoint type targets.
	serviceEndpointAwsTerraformURL    = "https://s3.amazonaws.com/"
	serviceEndpointAwsTerraformScheme = "UsernamePassword"
)

// NewServiceEndpointAwsTerraformResource returns the betterado_serviceendpoint_aws_terraform resource.
func NewServiceEndpointAwsTerraformResource() resource.Resource {
	return newEndpointResource(serviceEndpointAwsTerraformSpec())
}

// NewServiceEndpointAwsTerraformDataSource returns the betterado_serviceendpoint_aws_terraform data source.
func NewServiceEndpointAwsTerraformDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAwsTerraformSpec())
}

func serviceEndpointAwsTerraformSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "aws_terraform",
		EndpointType:    serviceEndpointAwsTerraformType,
		Description:     "Manages an AWS for Terraform Service Connection within Azure DevOps. The endpoint type is contributed by a marketplace extension (AWS Terraform tasks) and exists in an organisation only once that extension is installed.",
		DataDescription: "Use this data source to access information about an existing AWS for Terraform Service Connection. The secret access key is never returned by the service and is not exposed.",
		Common:          modernCommon(),
		Style:           modernStyle(),
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Computed:      true,
				Description:   "The URL of the endpoint, fixed by the endpoint type.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"access_key_id": rschema.StringAttribute{
				Required:    true,
				Description: "The AWS access key ID for signing programmatic requests.",
				Validators:  nonBlankValidators(),
			},
			"secret_access_key": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The AWS secret access key for signing programmatic requests. Never returned by the service, so it is not read back or set on import.",
				Validators:  nonBlankValidators(),
			},
			"region": rschema.StringAttribute{
				Required:    true,
				Description: "The region of the AWS S3 bucket that stores the state file, for example `us-east-1`. It is used for signing the programmatic requests.",
				Validators:  nonBlankValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url":           dschema.StringAttribute{Computed: true, Description: "The URL of the endpoint."},
			"access_key_id": dschema.StringAttribute{Computed: true, Description: "The AWS access key ID."},
			"region":        dschema.StringAttribute{Computed: true, Description: "The AWS region used for signing requests."},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return modernWire(serviceEndpointAwsTerraformURL, serviceEndpointAwsTerraformScheme, map[string]string{
				"username": plan.str("access_key_id").ValueString(),
				"password": plan.str("secret_access_key").ValueString(),
				"region":   plan.str("region").ValueString(),
			}, nil), nil
		},
		WriteState: func(_ context.Context, plan, _ endpointValues, written *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error) {
			url := types.StringValue(serviceEndpointAwsTerraformURL)
			if written.Url != nil && *written.Url != "" {
				url = types.StringValue(*written.Url)
			}
			return plan.with("url", url).with(attrEndpointAuth, authorizationMap(context.Background(), wire.Scheme)), nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			// The access key ID and region are not confidential and come back; the secret never does.
			v, ok := responseParam(ep, "username")
			state = state.with("access_key_id", keptUnlessReturned(state.str("access_key_id"), v, ok))
			v, ok = responseParam(ep, "region")
			return state.with("region", keptUnlessReturned(state.str("region"), v, ok)), nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("access_key_id", endpointAuthParam(ep, "username")).with("region", endpointAuthParam(ep, "region")), nil
		},
	}
}
