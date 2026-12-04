//go:build (all || resource_check_azure_monitor || data_check_azure_monitor) && !exclude_resource_check_azure_monitor

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const checkAzureMonitorDefinitionID = "99a72e7f-25e4-4576-bf38-22a42b995ed8"

func TestAccCheckAzureMonitor_lifecycle(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	armName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	node := "betterado_check_azure_monitor.test"
	arm := "betterado_serviceendpoint_azurerm.arm"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_azure_monitor"),
		Steps: []resource.TestStep{
			{
				Config: hclCheckAzureMonitor(projectID, endpointName, armName, groupName, displayName, 0),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "display_name", displayName),
					resource.TestCheckResourceAttrPair(node, "azure_service_connection_id", arm, "id"),
					resource.TestCheckResourceAttr(node, "resource_group_name", "rg-contoso"),
					resource.TestCheckResourceAttr(node, "filter_type", "none"),
					resource.TestCheckNoResourceAttr(node, "filter_resource"),
					resource.TestCheckResourceAttr(node, "severity.#", "5"),
					resource.TestCheckResourceAttr(node, "time_range", "1h"),
					resource.TestCheckResourceAttr(node, "alert_state.#", "2"),
					resource.TestCheckResourceAttr(node, "monitor_condition.#", "1"),
					resource.TestCheckResourceAttr(node, "monitor_condition.0", "Fired"),
					resource.TestCheckResourceAttr(node, "retry_interval", "0"),
					resource.TestCheckResourceAttr(node, "timeout", "1440"),
					checkTaskLiveInputs(node, checkAzureMonitorDefinitionID,
						map[string]string{
							"ResourceGroupName": "rg-contoso", "filterType": "none", "severity": "Sev0,Sev1,Sev2,Sev3,Sev4",
							"timeRange": "1h", "alertState": "Acknowledged,New", "monitorCondition": "Fired",
						},
						map[string]interface{}{"displayName": displayName}),
					checkTaskLiveEvidence("acceptance-resource-check-azure-monitor", node),
				),
			},
			{
				Config:             hclCheckAzureMonitor(projectID, endpointName, armName, groupName, displayName, 0),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Filter by resource, with every other writable attribute at a non-default value.
			{
				Config: hclCheckAzureMonitor(projectID, endpointName, armName, groupName, renamed, 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "display_name", renamed),
					resource.TestCheckResourceAttr(node, "resource_group_name", "rg-fabrikam"),
					resource.TestCheckResourceAttr(node, "filter_type", "resource"),
					resource.TestCheckResourceAttr(node, "filter_resource", "vm-contoso-01"),
					resource.TestCheckResourceAttr(node, "severity.#", "2"),
					resource.TestCheckTypeSetElemAttr(node, "severity.*", "Sev0"),
					resource.TestCheckTypeSetElemAttr(node, "severity.*", "Sev1"),
					resource.TestCheckResourceAttr(node, "time_range", "7d"),
					resource.TestCheckResourceAttr(node, "alert_state.#", "3"),
					resource.TestCheckResourceAttr(node, "monitor_condition.#", "2"),
					resource.TestCheckResourceAttr(node, "variable_group_name", groupName),
					resource.TestCheckResourceAttr(node, "retry_interval", "20"),
					resource.TestCheckResourceAttr(node, "timeout", "200"),
					checkTaskLiveTimeout(node, 200),
					checkTaskLiveInputs(node, checkAzureMonitorDefinitionID,
						map[string]string{
							"ResourceGroupName": "rg-fabrikam", "filterType": "resource", "resource": "vm-contoso-01",
							"severity": "Sev0,Sev1", "timeRange": "7d", "alertState": "Acknowledged,Closed,New",
							"monitorCondition": "Fired,Resolved",
						},
						map[string]interface{}{"displayName": renamed, "linkedVariableGroup": groupName, "retryInterval": 20}),
				),
			},
			{
				Config:             hclCheckAzureMonitor(projectID, endpointName, armName, groupName, renamed, 1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Filter by alert rule.
			{
				Config: hclCheckAzureMonitor(projectID, endpointName, armName, groupName, renamed, 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "filter_type", "alertrule"),
					resource.TestCheckResourceAttr(node, "filter_alert_rule", "cpu-high"),
					resource.TestCheckNoResourceAttr(node, "filter_resource"),
					checkTaskLiveInputs(node, checkAzureMonitorDefinitionID,
						map[string]string{"filterType": "alertrule", "alertRule": "cpu-high"}, nil),
				),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: checkTaskImportID(node),
			},
		},
	})
}

// hclCheckAzureMonitor renders the fixture for one of three variants: 0 defaults only,
// 1 filter by resource with non-default values, 2 filter by alert rule.
func hclCheckAzureMonitor(projectID, endpointName, armName, groupName, displayName string, variant int) string {
	group, resourceGroup := "null", "rg-contoso"
	filterType, filterResource, filterRule := "null", "", ""
	severity, timeRange, states, conditions := "null", "", "null", "null"
	retry, timeout := 0, 1440
	if variant >= 1 {
		resourceGroup, filterType = "rg-fabrikam", "resource"
		filterResource = "vm-contoso-01"
		severity, timeRange = `["Sev0", "Sev1"]`, "7d"
		states, conditions = `["New", "Acknowledged", "Closed"]`, `["Fired", "Resolved"]`
		group, retry, timeout = "betterado_variable_group.test.name", 20, 200
	}
	if variant == 2 {
		filterType, filterResource, filterRule = "alertrule", "", "cpu-high"
	}
	return checkTaskEndpointHCL(projectID, endpointName) + checkTaskVariableGroupHCL(projectID, groupName) + fmt.Sprintf(`
resource "betterado_serviceendpoint_azurerm" "arm" {
  project_id                             = %[1]q
  service_endpoint_name                  = %[2]q
  azurerm_spn_tenantid                   = "00000000-0000-0000-0000-000000000001"
  azurerm_subscription_id                = "00000000-0000-0000-0000-000000000002"
  azurerm_subscription_name              = "Contoso Subscription"
  service_endpoint_authentication_scheme = "ServicePrincipal"
  credentials {
    serviceprincipalid  = "00000000-0000-0000-0000-000000000003"
    serviceprincipalkey = "not-a-real-key"
  }
}

resource "betterado_check_azure_monitor" "test" {
  project_id                  = %[1]q
  target_resource_id          = betterado_serviceendpoint_generic.test.id
  target_resource_type        = "endpoint"
  display_name                = %[3]q
  azure_service_connection_id = betterado_serviceendpoint_azurerm.arm.id
  resource_group_name         = %[4]q
  filter_type                 = %[5]s
  filter_resource             = %[6]s
  filter_alert_rule           = %[7]s
  severity                    = %[8]s
  time_range                  = %[9]s
  alert_state                 = %[10]s
  monitor_condition           = %[11]s
  variable_group_name         = %[12]s
  retry_interval              = %[13]d
  timeout                     = %[14]d
}
`, projectID, armName, displayName, resourceGroup,
		checkTaskHCLString(filterType), checkTaskHCLString(filterResource), checkTaskHCLString(filterRule),
		severity, checkTaskHCLString(timeRange), states, conditions, group, retry, timeout)
}
