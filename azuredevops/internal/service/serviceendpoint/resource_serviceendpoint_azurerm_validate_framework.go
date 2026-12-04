package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// azureRMTestConnectionDataSource is the data source the service executes to test an endpoint.
const azureRMTestConnectionDataSource = "TestConnection"

// azureRMConfigAttrs holds the configured values ValidateConfig looks at. A value that is
// unknown at validation time (it comes from another resource) is reported as unknown and
// every rule that needs it is skipped.
type azureRMConfigAttrs struct {
	scheme, publishProfile, resourceID, role, accessToken, fetchingMethod types.String
	mlName, mlLocation, subscriptionID, resourceGroup                     types.String
	managementGroupID, subscriptionName, managementGroupName              types.String
	credentials                                                           types.List
}

func readAzureRMConfigAttrs(ctx context.Context, config interface {
	GetAttribute(context.Context, path.Path, interface{}) diag.Diagnostics
},
) (azureRMConfigAttrs, diag.Diagnostics) {
	var attrs azureRMConfigAttrs
	var diags diag.Diagnostics
	for name, target := range map[string]interface{}{
		"service_endpoint_authentication_scheme": &attrs.scheme,
		"publish_profile":                        &attrs.publishProfile,
		"resource_id":                            &attrs.resourceID,
		"role":                                   &attrs.role,
		"access_token":                           &attrs.accessToken,
		"access_token_fetching_method":           &attrs.fetchingMethod,
		"azurerm_ml_workspace_name":              &attrs.mlName,
		"azurerm_ml_workspace_location":          &attrs.mlLocation,
		"azurerm_subscription_id":                &attrs.subscriptionID,
		"resource_group":                         &attrs.resourceGroup,
		"azurerm_management_group_id":            &attrs.managementGroupID,
		"azurerm_subscription_name":              &attrs.subscriptionName,
		"azurerm_management_group_name":          &attrs.managementGroupName,
		"credentials":                            &attrs.credentials,
	} {
		diags.Append(config.GetAttribute(ctx, path.Root(name), target)...)
	}
	return attrs, diags
}

// configured reports whether v is known and holds a non-empty value.
func configured(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// ValidateConfig rejects combinations of attributes the service cannot honour, at plan time.
func (r *ServiceEndpointAzureRMResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	attrs, diags := readAzureRMConfigAttrs(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, d := range validateAzureRMConfig(attrs) {
		resp.Diagnostics.AddAttributeError(d.path, d.summary, d.detail)
	}
}

type azureRMConfigProblem struct {
	path            path.Path
	summary, detail string
}

func validateAzureRMConfig(a azureRMConfigAttrs) []azureRMConfigProblem {
	var problems []azureRMConfigProblem
	add := func(attr, summary, detail string) {
		problems = append(problems, azureRMConfigProblem{path: path.Root(attr), summary: summary, detail: detail})
	}

	// A scheme left out of the configuration is the schema default, ServicePrincipal.
	scheme := ServicePrincipal
	schemeKnown := true
	switch {
	case a.scheme.IsUnknown():
		schemeKnown = false
	case !a.scheme.IsNull():
		scheme = EndpointAuthenticationScheme(a.scheme.ValueString())
	}
	hasCredentials := !a.credentials.IsNull() && !a.credentials.IsUnknown() && len(a.credentials.Elements()) > 0

	if schemeKnown {
		if scheme == PublishProfile && !a.publishProfile.IsUnknown() && !configured(a.publishProfile) {
			add("publish_profile", "Missing publish profile", "`publish_profile` is required when `service_endpoint_authentication_scheme` is `PublishProfile`.")
		}
		if scheme == PublishProfile && !a.resourceID.IsUnknown() && !configured(a.resourceID) {
			add("resource_id", "Missing resource ID", "`resource_id` is required when `service_endpoint_authentication_scheme` is `PublishProfile`.")
		}
		if scheme == PublishProfile {
			if !a.subscriptionName.IsUnknown() && !configured(a.subscriptionName) {
				add("azurerm_subscription_name", "Missing subscription name", "`azurerm_subscription_name` is required when `service_endpoint_authentication_scheme` is `PublishProfile`.")
			}
			for attr, v := range map[string]types.String{
				"azurerm_subscription_id":     a.subscriptionID,
				"azurerm_management_group_id": a.managementGroupID, "azurerm_management_group_name": a.managementGroupName,
				"azurerm_ml_workspace_name": a.mlName, "azurerm_ml_workspace_location": a.mlLocation, "resource_group": a.resourceGroup,
			} {
				if configured(v) {
					add(attr, "Attribute not used here", fmt.Sprintf("`%s` cannot be set when `service_endpoint_authentication_scheme` is `PublishProfile`: the connection is scoped by `resource_id`.", attr))
				}
			}
		}
		if scheme != PublishProfile && configured(a.publishProfile) {
			add("publish_profile", "Unexpected publish profile", "`publish_profile` can only be set when `service_endpoint_authentication_scheme` is `PublishProfile`.")
		}
		automaticOrFetch := scheme == PublishProfile || ((scheme == ServicePrincipal || scheme == WorkloadIdentityFederation) && !hasCredentials)
		if !automaticOrFetch && !a.credentials.IsUnknown() {
			for attr, v := range map[string]types.String{
				"role":                         a.role,
				"access_token":                 a.accessToken,
				"access_token_fetching_method": a.fetchingMethod,
			} {
				if configured(v) {
					add(attr, "Attribute not used here", fmt.Sprintf("`%s` applies only to an automatically created service principal (no `credentials` block) or to the `PublishProfile` scheme.", attr))
				}
			}
		}
	}

	nameSet, locationSet := configured(a.mlName), configured(a.mlLocation)
	if (nameSet && !a.mlLocation.IsUnknown() && !locationSet) || (locationSet && !a.mlName.IsUnknown() && !nameSet) {
		add("azurerm_ml_workspace_name", "Incomplete Machine Learning workspace scope", "`azurerm_ml_workspace_name` and `azurerm_ml_workspace_location` must both be provided.")
	}
	if nameSet || locationSet {
		if !a.subscriptionID.IsUnknown() && !configured(a.subscriptionID) || !a.resourceGroup.IsUnknown() && !configured(a.resourceGroup) {
			add("azurerm_ml_workspace_name", "Incomplete Machine Learning workspace scope", "An Azure Machine Learning workspace scope requires `azurerm_subscription_id` and `resource_group`.")
		}
		if configured(a.managementGroupID) {
			add("azurerm_management_group_id", "Conflicting scope", "An Azure Machine Learning workspace scope cannot be combined with `azurerm_management_group_id`.")
		}
	}
	return problems
}

// validateConnectionIfRequested tests the connection when the configuration asks for it with
// `features { validate = true }`. The endpoint was already written; a failure is reported as an
// error diagnostic and leaves it in state.
func (r *ServiceEndpointAzureRMResource) validateConnectionIfRequested(ctx context.Context, plan *serviceEndpointAzureRMModel, ep *serviceendpoint.ServiceEndpoint, diags *diag.Diagnostics) {
	if len(plan.Features) == 0 || plan.Features[0].Validate.IsNull() || plan.Features[0].Validate.IsUnknown() || !plan.Features[0].Validate.ValueBool() {
		return
	}
	if err := r.testConnection(ctx, plan.ProjectID.ValueString(), plan.ID.ValueString(), ep); err != nil {
		diags.AddError("Service endpoint validation failed",
			fmt.Sprintf("The service endpoint was saved, but testing its connection failed (`features.validate = true`): %s", err))
	}
}

// testConnection asks the service to test the endpoint the way the web UI's "Verify" does.
func (r *ServiceEndpointAzureRMResource) testConnection(ctx context.Context, projectID, endpointID string, ep *serviceendpoint.ServiceEndpoint) error {
	result, err := r.client.ServiceEndpointClient.ExecuteServiceEndpointRequest(ctx, serviceendpoint.ExecuteServiceEndpointRequestArgs{
		ServiceEndpointRequest: &serviceendpoint.ServiceEndpointRequest{
			DataSourceDetails: &serviceendpoint.DataSourceDetails{
				DataSourceName: converter.String(azureRMTestConnectionDataSource),
			},
			ResultTransformationDetails: &serviceendpoint.ResultTransformationDetails{},
			ServiceEndpointDetails: &serviceendpoint.ServiceEndpointDetails{
				Authorization: ep.Authorization,
				Data:          ep.Data,
				Type:          ep.Type,
				Url:           ep.Url,
			},
		},
		Project:    &projectID,
		EndpointId: &endpointID,
	})
	if err != nil {
		return fmt.Errorf("requesting the connection test: %w", err)
	}
	if result == nil || result.StatusCode == nil {
		return fmt.Errorf("the service returned no result for the connection test")
	}
	if *result.StatusCode != "ok" {
		message := ""
		if result.ErrorMessage != nil {
			message = *result.ErrorMessage
		}
		return fmt.Errorf("status %q: %s", *result.StatusCode, message)
	}
	return nil
}
