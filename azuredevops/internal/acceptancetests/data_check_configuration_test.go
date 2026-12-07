//go:build (all || data_check_configuration) && !exclude_data_check_configuration

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// checkConfigAccTaskCheckTypeID is the check type shared by branch control, business hours and Invoke REST API.
const checkConfigAccTaskCheckTypeID = "fe1de3ee-a436-41b4-bb20-f6eb4cb879a7"

// checkConfigAccExclusiveLockTypeID is the exclusive lock check type.
const checkConfigAccExclusiveLockTypeID = "2ef31ad6-baa0-403a-8b45-2cbc9b4e5563"

func hclCheckConfigAccEndpointChecks(projectID, endpointName, branchCheckName string, branches string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %[1]q
  service_endpoint_name = %[2]q
  description           = "check configuration data source test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_branch_control" "branch" {
  project_id           = %[1]q
  display_name         = %[3]q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  allowed_branches     = %[4]q
}

resource "betterado_check_exclusive_lock" "lock" {
  project_id           = %[1]q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  timeout              = 43200
}
`, projectID, endpointName, branchCheckName, branches)
}

func hclCheckConfigAccByID(projectID, endpointName, checkName, branches string) string {
	return hclCheckConfigAccEndpointChecks(projectID, endpointName, checkName, branches) + fmt.Sprintf(`
data "betterado_check_configuration" "branch" {
  project_id = %[1]q
  id         = betterado_check_branch_control.branch.id
}

data "betterado_check_configuration" "lock" {
  project_id = %[1]q
  id         = betterado_check_exclusive_lock.lock.id
}
`, projectID)
}

func TestAccDataCheckConfiguration_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	checkName := testutils.GenerateResourceName()
	branches := "refs/heads/release"
	config := hclCheckConfigAccByID(projectID, endpointName, checkName, branches)

	branch, lock := "data.betterado_check_configuration.branch", "data.betterado_check_configuration.lock"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkConfigAccCheckDestroyed("betterado_check_branch_control", "betterado_check_exclusive_lock"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(branch, "id", "betterado_check_branch_control.branch", "id"),
					resource.TestCheckResourceAttr(branch, "project_id", projectID),
					resource.TestCheckResourceAttr(branch, "check_type_id", checkConfigAccTaskCheckTypeID),
					resource.TestCheckResourceAttrSet(branch, "check_type_name"),
					resource.TestCheckResourceAttrPair(branch, "target_resource_id", "betterado_serviceendpoint_generic.test", "id"),
					resource.TestCheckResourceAttr(branch, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttr(branch, "display_name", checkName),
					resource.TestCheckResourceAttrPair(branch, "timeout", "betterado_check_branch_control.branch", "timeout"),
					resource.TestCheckResourceAttrSet(branch, "version"),
					resource.TestCheckResourceAttrWith(branch, "settings_json", func(v string) error {
						if !strings.Contains(v, branches) || !strings.Contains(v, checkName) {
							return fmt.Errorf("settings_json %q does not carry the allowed branches %q and the display name %q", v, branches, checkName)
						}
						return nil
					}),
					resource.TestCheckResourceAttrSet(branch, "created_by"),
					resource.TestCheckResourceAttrSet(branch, "created_on"),
					resource.TestCheckResourceAttr(lock, "check_type_id", checkConfigAccExclusiveLockTypeID),
					resource.TestCheckResourceAttr(lock, "timeout", "43200"),
					resource.TestCheckResourceAttrPair(lock, "id", "betterado_check_exclusive_lock.lock", "id"),
					checkConfigAccEvidence("acceptance-data-check-configuration", "betterado_check_branch_control.branch"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDataCheckConfigurations_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	checkName := testutils.GenerateResourceName()
	config := hclCheckConfigAccEndpointChecks(projectID, endpointName, checkName, "refs/heads/main") + fmt.Sprintf(`
data "betterado_check_configurations" "test" {
  project_id           = %q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  depends_on           = [betterado_check_branch_control.branch, betterado_check_exclusive_lock.lock]
}
`, projectID)

	ds := "data.betterado_check_configurations.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkConfigAccCheckDestroyed("betterado_check_branch_control", "betterado_check_exclusive_lock"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttr(ds, "checks.#", "2"),
					resource.TestCheckResourceAttr(ds, "checks.0.target_resource_type", "endpoint"),
					resource.TestCheckResourceAttrPair(ds, "checks.0.target_resource_id", "betterado_serviceendpoint_generic.test", "id"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "checks.*", map[string]string{
						"check_type_id": checkConfigAccTaskCheckTypeID,
						"display_name":  checkName,
					}),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "checks.*", map[string]string{
						"check_type_id": checkConfigAccExclusiveLockTypeID,
						"timeout":       "43200",
					}),
					resource.TestCheckTypeSetElemAttrPair(ds, "checks.*.id", "betterado_check_branch_control.branch", "id"),
					resource.TestCheckTypeSetElemAttrPair(ds, "checks.*.id", "betterado_check_exclusive_lock.lock", "id"),
					checkConfigAccEvidence("acceptance-data-check-configurations", "betterado_check_branch_control.branch"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDataCheckConfigurationsQuery_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	checkName := testutils.GenerateResourceName()
	envName := testutils.GenerateResourceName()
	envCheckName := testutils.GenerateResourceName()
	config := hclCheckConfigAccEndpointChecks(projectID, endpointName, checkName, "refs/heads/main") + fmt.Sprintf(`
resource "betterado_environment" "env" {
  project_id = %[1]q
  name       = %[2]q
}

resource "betterado_check_branch_control" "env" {
  project_id           = %[1]q
  display_name         = %[3]q
  target_resource_id   = betterado_environment.env.id
  target_resource_type = "environment"
  allowed_branches     = "refs/heads/main"
}

data "betterado_check_configurations_query" "test" {
  project_id = %[1]q
  resources = [
    {
      id   = betterado_serviceendpoint_generic.test.id
      type = "endpoint"
    },
    {
      id   = betterado_environment.env.id
      type = "environment"
    },
  ]
  depends_on = [
    betterado_check_branch_control.branch,
    betterado_check_exclusive_lock.lock,
    betterado_check_branch_control.env,
  ]
}
`, projectID, envName, envCheckName)

	ds := "data.betterado_check_configurations_query.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkConfigAccCheckDestroyed("betterado_check_branch_control", "betterado_check_exclusive_lock"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttr(ds, "resources.#", "2"),
					resource.TestCheckResourceAttr(ds, "checks.#", "3"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "checks.*", map[string]string{
						"target_resource_type": "environment",
						"display_name":         envCheckName,
					}),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "checks.*", map[string]string{
						"target_resource_type": "endpoint",
						"display_name":         checkName,
					}),
					resource.TestCheckTypeSetElemAttrPair(ds, "checks.*.id", "betterado_check_branch_control.env", "id"),
					resource.TestCheckTypeSetElemAttrPair(ds, "checks.*.id", "betterado_check_exclusive_lock.lock", "id"),
					checkConfigAccEvidence("acceptance-data-check-configurations-query", "betterado_check_branch_control.env"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
