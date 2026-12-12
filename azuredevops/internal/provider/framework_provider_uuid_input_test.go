//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

const providerUUIDInputGood = "6c1f1c3e-6b2a-4a43-9f0e-2f5d3f8f2d11"

// providerUUIDInputCase names an attribute the provider parses as a UUID when it applies or reads it (found by
// handing every unvalidated string attribute a name and keeping those that failed with a UUID parse error).
// emptyOK is for an optional attribute the code treats "" as unset: the validator must let "" through.
type providerUUIDInputCase struct {
	typeName string
	attr     string
	emptyOK  bool
	data     bool
}

func providerUUIDInputCases() []providerUUIDInputCase {
	return []providerUUIDInputCase{
		{"betterado_build_folder", "project_id", false, false},
		{"betterado_elastic_pool", "project_id", true, false},
		{"betterado_git_repository", "project_id", false, false},
		{"betterado_serviceendpoint_azurecr", "project_id", false, false},
		{"betterado_serviceendpoint_bitbucket", "project_id", false, false},
		{"betterado_serviceendpoint_chef", "project_id", false, false},
		{"betterado_serviceendpoint_dockerhost", "project_id", false, false},
		{"betterado_serviceendpoint_externaltfs", "project_id", false, false},
		{"betterado_serviceendpoint_github", "project_id", false, false},
		{"betterado_serviceendpoint_github_enterprise_cloud", "project_id", false, false},
		{"betterado_serviceendpoint_oci_terraform", "project_id", false, false},
		{"betterado_serviceendpoint_python_download", "project_id", false, false},
		{"betterado_serviceendpoint_python_upload", "project_id", false, false},
		{"betterado_serviceendpoint_subversion", "project_id", false, false},
		{"betterado_dashboard_widget", "dashboard_id", false, true},
		{"betterado_dashboard_widget", "id", false, true},
		{"betterado_dashboard_widgets", "dashboard_id", false, true},
		{"betterado_group_entitlement", "id", false, true},
		{"betterado_group_entitlement_members", "group_id", false, true},
		{"betterado_groups", "project_id", true, true},
		{"betterado_licensing_account_entitlement", "user_id", false, true},
		{"betterado_pipeline_approval", "approval_id", false, true},
		{"betterado_secure_file", "id", true, true},
		{"betterado_serviceendpoint_appcenter", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_argocd", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_artifactory", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_aws", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_aws_terraform", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_azure_classic", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_azure_service_bus", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_azurecr", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_azuredevops_workload_identity", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_azurerm", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_bitbucket", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_black_duck", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_cargo", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_checkmarx_one", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_checkmarx_sast", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_checkmarx_sca", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_chef", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_dockerhost", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_dockerregistry", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_dynamics_lifecycle_services", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_externaltfs", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_gcp_terraform", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_generic", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_generic_git", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_generic_v2", "id", true, true},
		{"betterado_serviceendpoint_github", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_github_enterprise", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_github_enterprise_cloud", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_gitlab", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_incomingwebhook", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_jenkins", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_jfrog_artifactory_v2", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_jfrog_distribution_v2", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_jfrog_platform_v2", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_jfrog_xray_v2", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_kubernetes", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_maven", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_nexus", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_npm", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_nuget", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_oauth_configuration", "id", true, true},
		{"betterado_serviceendpoint_oci_terraform", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_octopusdeploy", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_openshift", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_python_download", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_python_upload", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_runpipeline", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_servicefabric", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_snyk", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_sonarcloud", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_sonarqube", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_ssh", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_subversion", "service_endpoint_id", true, true},
		{"betterado_serviceendpoint_visualstudiomarketplace", "service_endpoint_id", true, true},
	}
}

func providerUUIDInputValidators(t *testing.T, p provider.Provider, c providerUUIDInputCase) []validator.String {
	t.Helper()
	ctx := context.Background()
	if c.data {
		for _, f := range p.DataSources(ctx) {
			d := f()
			var m datasource.MetadataResponse
			d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, &m)
			if m.TypeName != c.typeName {
				continue
			}
			var s datasource.SchemaResponse
			d.Schema(ctx, datasource.SchemaRequest{}, &s)
			a, ok := s.Schema.Attributes[c.attr].(dschema.StringAttribute)
			require.True(t, ok, "%s.%s is not a string attribute", c.typeName, c.attr)
			return a.Validators
		}
	} else {
		for _, f := range p.Resources(ctx) {
			r := f()
			var m resource.MetadataResponse
			r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &m)
			if m.TypeName != c.typeName {
				continue
			}
			var s resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &s)
			a, ok := s.Schema.Attributes[c.attr].(rschema.StringAttribute)
			require.True(t, ok, "%s.%s is not a string attribute", c.typeName, c.attr)
			return a.Validators
		}
	}
	require.Failf(t, "type not registered", "%s", c.typeName)
	return nil
}

func providerUUIDInputRun(t *testing.T, vs []validator.String, attr string, v types.String) bool {
	t.Helper()
	failed := false
	for _, val := range vs {
		resp := &validator.StringResponse{}
		val.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: v}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

// An attribute the provider parses as a UUID is rejected at plan time when it is not one, and a value that is
// unknown at plan time is never rejected.
func TestFrameworkProvider_UUIDAttributesAreValidatedAtPlan(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	for _, c := range providerUUIDInputCases() {
		t.Run(c.typeName+"/"+c.attr, func(t *testing.T) {
			vs := providerUUIDInputValidators(t, p, c)
			require.NotEmpty(t, vs, "no validator: a name is only found at apply")
			require.False(t, providerUUIDInputRun(t, vs, c.attr, types.StringValue(providerUUIDInputGood)))
			require.False(t, providerUUIDInputRun(t, vs, c.attr, types.StringUnknown()), "unknown must pass")
			require.False(t, providerUUIDInputRun(t, vs, c.attr, types.StringNull()), "null must pass")
			require.True(t, providerUUIDInputRun(t, vs, c.attr, types.StringValue("Fabrikam Agile")), "a name must be rejected")
			require.Equal(t, !c.emptyOK, providerUUIDInputRun(t, vs, c.attr, types.StringValue("")), "empty string")
		})
	}
}
