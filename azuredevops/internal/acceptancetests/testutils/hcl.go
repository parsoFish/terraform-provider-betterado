package testutils

import (
	"fmt"
	"strings"
)

// HclProjectResource HCL describing an AzDO project
func HclProjectResource(projectName string) string {
	if strings.EqualFold(projectName, "") {
		return ""
	}
	return fmt.Sprintf(`
resource "betterado_project" "project" {
	name       = "%[1]s"
	description        = "%[1]s-description"
	visibility         = "private"
	version_control    = "Git"
	work_item_template = "Agile"
}`, projectName)
}

// HclServicePrincipleEntitlementResource HCL describing an AzDO service principal entitlement
func HclServicePrincipleEntitlementResource(servicePrincipalObjectId string) string {
	if servicePrincipalObjectId == "" {
		panic("Parameter: servicePrincipalObjectId cannot be empty")
	}
	return fmt.Sprintf(`
resource "betterado_service_principal_entitlement" "test" {
	origin_id = "%[1]s"
	origin	  = "aad"
}`, servicePrincipalObjectId)
}

// HclSecurityroleDefinitionsDataSource HCL describing a data source for securityrole definitions
func HclSecurityroleDefinitionsDataSource() string {
	return `
data "betterado_securityrole_definitions" "definitions-list" {
	scope = "distributedtask.environmentreferencerole"
}`
}

// HclServiceEndpointGitHubResource HCL describing an AzDO service endpoint
func HclServiceEndpointGitHubResource(projectName string, serviceEndpointName string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_github" "serviceendpoint" {
	project_id             = betterado_project.project.id
	service_endpoint_name  = "%s"
	auth_personal {
	}
}`, serviceEndpointName)

	projectResource := HclProjectResource(projectName)
	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

// HclServiceEndpointGitHubDataSourceWithServiceEndpointID HCL describing a data source for an AzDO service endpoint
func HclServiceEndpointGitHubDataSourceWithServiceEndpointID() string {
	return `
data "betterado_serviceendpoint_github" "serviceendpoint" {
  project_id = betterado_project.project.id
  service_endpoint_id         = betterado_serviceendpoint_github.serviceendpoint.id
}`
}

// HclServiceEndpointGitHubDataSourceWithServiceEndpointName HCL describing a data source for an AzDO service endpoint
func HclServiceEndpointGitHubDataSourceWithServiceEndpointName(serviceEndpointName string) string {
	return fmt.Sprintf(`
data "betterado_serviceendpoint_github" "serviceendpoint" {
  project_id            = betterado_project.project.id
  service_endpoint_name = "%s"
  depends_on            = [betterado_serviceendpoint_github.serviceendpoint]
}
`, serviceEndpointName)
}

// HclAgentPoolResource HCL describing an AzDO Agent Pool
func HclAgentPoolResource(poolName string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "pool" {
	name           = "%s"
	auto_provision = false
	auto_update    = false
	pool_type      = "automation"
	}`, poolName)
}

// HclAgentPoolResourceAppendPoolNameToResourceName HCL describing an AzDO Agent Pool with agent pool name appended to resource name
func HclAgentPoolResourceAppendPoolNameToResourceName(poolName string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "pool_%[1]s" {
	name           = "%[1]s"
	auto_provision = false
	auto_update    = false
	pool_type      = "automation"
	}`, poolName)
}

// HclAgentPoolsDataSource HCL describing a data source for an AzDO Agent Pools
func HclAgentPoolsDataSource() string {
	return `
data "betterado_agent_pools" "pools" {
}`
}

// HclBuildFolder creates HCL for testing Build Folders
func HclBuildFolder(projectName string, path string, description string) string {
	projectResource := HclProjectResource(projectName)

	escapedBuildPath := strings.ReplaceAll(path, `\`, `\\`)
	return fmt.Sprintf(`
%s

resource "betterado_build_folder" "test_folder" {
	project_id  = betterado_project.project.id
	path        = "%s"
	description = "%s"
}
`, projectResource, escapedBuildPath, description)
}

