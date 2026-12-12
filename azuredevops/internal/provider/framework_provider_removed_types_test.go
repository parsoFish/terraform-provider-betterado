//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_RemovedTypesAreNotServed holds the removal of the
// deprecated and duplicate types: each is gone from the provider and its
// replacement is served.
func TestFrameworkProvider_RemovedTypesAreNotServed(t *testing.T) {
	prov, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		resources[meta.TypeName] = true
	}
	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}

	for _, name := range []string{
		"betterado_resource_authorization", "betterado_serviceendpoint_azuredevops", "betterado_service_definition", "betterado_extension_install",
		"betterado_git_pull_request_iteration_status", "betterado_repository_policy_secrets_scanning_alt",
		// Removed before 3.0.0 because they cannot run in the organisations the provider is tested in.
		"betterado_tenant_policy", "betterado_licensing_extension_assignment", "betterado_collection", "betterado_token_revocation_rule", "betterado_oauth_whitelist_entry", "betterado_organization_policy", "betterado_oauth_app_registration", "betterado_oauth_host_authorization", "betterado_audit_stream", "betterado_check_task",
	} {
		require.False(t, resources[name], "%s is removed and must not be registered in Resources()", name)
	}
	for _, name := range []string{
		"betterado_serviceendpoint_azuredevops", "betterado_service_definition", "betterado_service_definitions", "betterado_task_hub_license",
		"betterado_repository_policy_secrets_scanning_alt", "betterado_check_task",
		"betterado_entra_app_info", "betterado_tenant_policy_information", "betterado_commerce_offer_subscription",
	} {
		require.False(t, dataSources[name], "%s is removed and must not be registered in DataSources()", name)
	}

	// Replacements, and the deprecated type that stays for one more major version.
	for _, name := range []string{"betterado_pipeline_authorization", "betterado_serviceendpoint_runpipeline", "betterado_extension", "betterado_task_hub_license", "betterado_location_service_definition", "betterado_git_pull_request_status", "betterado_repository_policy_secrets_scanning"} {
		require.True(t, resources[name], "%s must be registered in Resources()", name)
	}
	// betterado_tenant_policy stays as a data source: it read live (an organisation with no Entra tenant answers null).
	for _, name := range []string{"betterado_location_service_definition", "betterado_location_service_definitions", "betterado_hub_license", "betterado_tenant_policy", "betterado_repository_policy_secrets_scanning"} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
