package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// serviceEndpointOCITerraformType is the endpoint type of an OCI for Terraform service connection.
	serviceEndpointOCITerraformType = "OracleCloudInfrastructureServiceEndpoint"
	// serviceEndpointOCITerraformScheme is the authorization scheme OCI connections use (none: the credentials are endpoint data).
	serviceEndpointOCITerraformScheme = "None"
	// serviceEndpointOCITerraformFixedURL is the fixed server URL the type declares.
	serviceEndpointOCITerraformFixedURL = "https://www.oracle.com/cloud/sign-in.html"
)

// NewServiceEndpointOCITerraformResource returns the betterado_serviceendpoint_oci_terraform resource.
func NewServiceEndpointOCITerraformResource() resource.Resource {
	return newEndpointResource(serviceEndpointOCITerraformSpec())
}

// NewServiceEndpointOCITerraformDataSource returns the betterado_serviceendpoint_oci_terraform data source.
func NewServiceEndpointOCITerraformDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointOCITerraformSpec())
}

func serviceEndpointOCITerraformSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "oci_terraform",
		EndpointType:    serviceEndpointOCITerraformType,
		DataType:        serviceEndpointOCITerraformType,
		Description:     "Manages an OCI for Terraform (Oracle Cloud Infrastructure) Service Connection within Azure DevOps. The endpoint type is contributed by a marketplace extension that must be installed in the organisation.",
		DataDescription: "Use this data source to access information about an existing OCI for Terraform Service Connection within Azure DevOps. The private key is never returned by the service and is not exposed.",
		Common:          endpointCommon{NameValidators: []validator.String{stringvalidator.LengthAtLeast(1)}, AuthorizationDescription: "Specifies the authorization scheme."},
		Style: endpointStyle{
			ParseProject:        projectForEveryOp(parseProjectAsProjectID("Invalid service endpoint")),
			ParseID:             parseIDWithOperation,
			NoIDDetail:          "creating service endpoint: the service returned no endpoint ID",
			DeleteToleratesGone: true,
			WrapAPIErrors:       true,
		},
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Computed:      true,
				Description:   "The server URL. The endpoint type declares a fixed value, which the service assigns.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"user": rschema.StringAttribute{
				Required:    true,
				Description: "The OCID of the OCI user.",
				Validators:  nonEmptyValidators(),
			},
			"tenancy": rschema.StringAttribute{
				Required:    true,
				Description: "The OCID of the OCI tenancy.",
				Validators:  nonEmptyValidators(),
			},
			"region": rschema.StringAttribute{
				Required:    true,
				Description: "The OCI region, for example `us-ashburn-1`.",
				Validators:  nonEmptyValidators(),
			},
			"fingerprint": rschema.StringAttribute{
				Required:    true,
				Description: "The fingerprint of the OCI API signing key.",
				Validators:  nonEmptyValidators(),
			},
			"private_key": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The OCI API signing private key. The service never returns it.",
				Validators:  nonEmptyValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The server URL.",
			},
			"user": dschema.StringAttribute{
				Computed:    true,
				Description: "The OCID of the OCI user.",
			},
			"tenancy": dschema.StringAttribute{
				Computed:    true,
				Description: "The OCID of the OCI tenancy.",
			},
			"region": dschema.StringAttribute{
				Computed:    true,
				Description: "The OCI region.",
			},
			"fingerprint": dschema.StringAttribute{
				Computed:    true,
				Description: "The fingerprint of the OCI API signing key.",
			},
		},
		WriteState: func(ctx context.Context, plan, _ endpointValues, _ *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error) {
			return plan.with("url", types.StringValue(serviceEndpointOCITerraformFixedURL)).with(attrEndpointAuth, authorizationMap(ctx, wire.Scheme)), nil
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				Scheme: serviceEndpointOCITerraformScheme,
				Data: map[string]string{
					"user":        plan.str("user").ValueString(),
					"tenancy":     plan.str("tenancy").ValueString(),
					"region":      plan.str("region").ValueString(),
					"fingerprint": plan.str("fingerprint").ValueString(),
					"privatekey":  plan.str("private_key").ValueString(),
				},
				URL:    converter.String(serviceEndpointOCITerraformFixedURL),
				Params: map[string]string{},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedData(ep, "user", "user")
			state = state.refreshedData(ep, "tenancy", "tenancy")
			state = state.refreshedData(ep, "region", "region")
			state = state.refreshedData(ep, "fingerprint", "fingerprint")

			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("user", endpointDataValue(ep, "user")).with("tenancy", endpointDataValue(ep, "tenancy")).with("region", endpointDataValue(ep, "region")).with("fingerprint", endpointDataValue(ep, "fingerprint")), nil
		},
	}
}
