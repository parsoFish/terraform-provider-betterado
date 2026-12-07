//go:build (all || resource_elastic_pool) && !exclude_resource_elastic_pool

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// elasticPoolBackingChecks assert the attributes of the backing agent pool the
// service always reports.
func elasticPoolBackingChecks(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(tfNode, "state"),
		resource.TestCheckResourceAttrSet(tfNode, "options"),
		resource.TestCheckResourceAttrSet(tfNode, "size"),
		resource.TestCheckResourceAttrSet(tfNode, "created_on"),
		resource.TestCheckResourceAttrSet(tfNode, "created_by.id"),
		resource.TestCheckResourceAttrSet(tfNode, "owner.id"),
		resource.TestCheckResourceAttrSet(tfNode, "scope"),
		resource.TestCheckResourceAttr(tfNode, "is_hosted", "false"),
		resource.TestCheckResourceAttr(tfNode, "is_legacy", "false"),
	)
}

func TestAccElasticPool_basic(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_elastic_pool.test"
	env := elasticPoolTestEnvFromOS()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { elasticPoolPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkElasticPoolDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclElasticPoolBasic(poolName, env),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttr(tfNode, "desired_idle", "3"),
					resource.TestCheckResourceAttr(tfNode, "max_capacity", "3"),
					resource.TestCheckResourceAttr(tfNode, "recycle_after_each_use", "false"),
					resource.TestCheckResourceAttr(tfNode, "agent_interactive_ui", "false"),
					resource.TestCheckResourceAttr(tfNode, "project_id", ""),
					resource.TestCheckResourceAttr(tfNode, "authorize_all_pipelines", "false"),
					resource.TestCheckNoResourceAttr(tfNode, "agent_queue_id"),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_scope"),
					resource.TestCheckResourceAttrSet(tfNode, "os_type"),
					resource.TestCheckResourceAttrSet(tfNode, "orchestration_type"),
					elasticPoolBackingChecks(tfNode),
					captureElasticPoolEvidence(tfNode),
				),
			},
			{
				Config:             hclElasticPoolBasic(poolName, env),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: elasticPoolVolatileAttributes,
			},
		},
	})
}

func TestAccElasticPool_update(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_elastic_pool.test"
	env := elasticPoolTestEnvFromOS()
	// os_type and orchestration_type must match the scale set in TEST_AZURE_VMSS_ID.
	initial := elasticPoolOptions{osType: `"linux"`, orchestrationType: `"uniform"`, maxSavedNodeCount: "1"}
	updated := elasticPoolOptions{
		osType: `"linux"`, orchestrationType: `"uniform"`, maxSavedNodeCount: "2",
		recycleAfterEachUse: "true", agentInteractiveUI: "true", timeToLiveMinutes: "40",
		autoProvision: "true", autoUpdate: "false", autoSize: "false",
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { elasticPoolPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkElasticPoolDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclElasticPoolConfig(poolName, env, initial),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttr(tfNode, "os_type", "linux"),
					resource.TestCheckResourceAttr(tfNode, "orchestration_type", "uniform"),
					resource.TestCheckResourceAttr(tfNode, "max_saved_node_count", "1"),
					elasticPoolBackingChecks(tfNode),
				),
			},
			{
				Config:             hclElasticPoolConfig(poolName, env, initial),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: elasticPoolVolatileAttributes,
			},
			{
				Config: hclElasticPoolConfig(poolName, env, updated),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttr(tfNode, "max_saved_node_count", "2"),
					resource.TestCheckResourceAttr(tfNode, "recycle_after_each_use", "true"),
					resource.TestCheckResourceAttr(tfNode, "agent_interactive_ui", "true"),
					resource.TestCheckResourceAttr(tfNode, "time_to_live_minutes", "40"),
					resource.TestCheckResourceAttr(tfNode, "auto_provision", "true"),
					resource.TestCheckResourceAttr(tfNode, "auto_update", "false"),
					resource.TestCheckResourceAttr(tfNode, "auto_size", "false"),
				),
			},
			{
				Config:             hclElasticPoolConfig(poolName, env, updated),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: elasticPoolVolatileAttributes,
			},
		},
	})
}

// TestAccElasticPool_withProject creates the pool with a queue in the fixture
// project (project_id) and with every pipeline authorized, then checks that the
// create-only attributes replace the pool and that the pool imports with its project.
func TestAccElasticPool_withProject(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_elastic_pool.test"
	env := elasticPoolTestEnvFromOS()
	withProject := elasticPoolOptions{projectID: "data.betterado_project.fixture.id", authorizeAllPipelines: "true"}
	otherFlag := elasticPoolOptions{projectID: "data.betterado_project.fixture.id", authorizeAllPipelines: "false"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { elasticPoolPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkElasticPoolDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclElasticPoolConfig(poolName, env, withProject),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttr(tfNode, "authorize_all_pipelines", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "agent_queue_id"),
				),
			},
			{
				Config:             hclElasticPoolConfig(poolName, env, withProject),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName: tfNode,
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("resource not found: %s", tfNode)
					}
					return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.ID, nil
				},
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: elasticPoolVolatileAttributes,
			},
			{
				Config: hclElasticPoolConfig(poolName, env, otherFlag),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(tfNode, "authorize_all_pipelines", "false"),
			},
		},
	})
}

func TestAccElasticPool_requiresImportErrorStep(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_elastic_pool.test"
	env := elasticPoolTestEnvFromOS()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { elasticPoolPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkElasticPoolDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclElasticPoolBasic(poolName, env),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
				),
			},
			{
				Config: hclElasticPoolResourceRequiresImport(poolName, env),
				// With ProtoV6ProviderFactories (framework), error is in exit status not stderr.
				ExpectError: regexp.MustCompile(`exit status 1`),
			},
		},
	})
}

// TestAccElasticPool_validation needs no Azure subscription: every step is rejected
// while the configuration is validated, before any call to the service.
func TestAccElasticPool_validation(t *testing.T) {
	name := testutils.GenerateResourceName()
	const goodUUID = "11111111-1111-1111-1111-111111111111"

	cases := []struct {
		label string
		attr  string // the attribute set to value, replacing the valid default of the same name
		value string // an HCL literal
		want  string
	}{
		{"name is whitespace", "name", `"   "`, `must\s+not\s+be\s+empty\s+or\s+whitespace`},
		{"name is empty", "name", `""`, `must\s+not\s+be\s+empty\s+or\s+whitespace`},
		{"service_endpoint_id is not a uuid", "service_endpoint_id", `"not-a-uuid"`, `Invalid\s+UUID`},
		{"service_endpoint_scope is not a uuid", "service_endpoint_scope", `"the-project"`, `Invalid\s+UUID`},
		{"desired_idle is negative", "desired_idle", `-1`, `must\s+be\s+at\s+least\s+0`},
		{"max_capacity is negative", "max_capacity", `-2`, `must\s+be\s+at\s+least\s+0`},
		{"time_to_live_minutes is negative", "time_to_live_minutes", `-5`, `must\s+be\s+at\s+least\s+0`},
		{"max_saved_node_count is negative", "max_saved_node_count", `-1`, `must\s+be\s+at\s+least\s+0`},
		{"os_type is unknown", "os_type", `"macos"`, `must\s+be\s+one\s+of`},
		{"orchestration_type is unknown", "orchestration_type", `"scaleset"`, `must\s+be\s+one\s+of`},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      hclElasticPoolValidation(name, goodUUID, c.attr, c.value),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)` + c.want),
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

// hclElasticPoolValidation is an elastic pool whose attributes are valid except
// for the one named, which is set to the HCL literal value.
func hclElasticPoolValidation(name, id, attr, value string) string {
	attrs := map[string]string{
		"name":                   fmt.Sprintf("%q", name),
		"service_endpoint_id":    fmt.Sprintf("%q", id),
		"service_endpoint_scope": fmt.Sprintf("%q", id),
		"desired_idle":           "1",
		"max_capacity":           "3",
		"time_to_live_minutes":   "null",
		"max_saved_node_count":   "null",
		"os_type":                "null",
		"orchestration_type":     "null",
	}
	attrs[attr] = value
	return fmt.Sprintf(`
resource "betterado_elastic_pool" "test" {
  name                   = %[1]s
  service_endpoint_id    = %[2]s
  service_endpoint_scope = %[3]s
  desired_idle           = %[4]s
  max_capacity           = %[5]s
  time_to_live_minutes   = %[6]s
  max_saved_node_count   = %[7]s
  os_type                = %[8]s
  orchestration_type     = %[9]s
  azure_resource_id      = "/subscriptions/placeholder/resourceGroups/rg/providers/Microsoft.Compute/virtualMachineScaleSets/vmss"
}
`, attrs["name"], attrs["service_endpoint_id"], attrs["service_endpoint_scope"], attrs["desired_idle"], attrs["max_capacity"],
		attrs["time_to_live_minutes"], attrs["max_saved_node_count"], attrs["os_type"], attrs["orchestration_type"])
}

func hclElasticPoolResourceRequiresImport(name string, env elasticPoolTestEnv) string {
	return fmt.Sprintf(`
%s

resource "betterado_elastic_pool" "import" {
  name                   = betterado_elastic_pool.test.name
  service_endpoint_id    = betterado_elastic_pool.test.service_endpoint_id
  service_endpoint_scope = betterado_elastic_pool.test.service_endpoint_scope
  desired_idle           = betterado_elastic_pool.test.desired_idle
  max_capacity           = betterado_elastic_pool.test.max_capacity
  recycle_after_each_use = betterado_elastic_pool.test.recycle_after_each_use
  agent_interactive_ui   = betterado_elastic_pool.test.agent_interactive_ui
  time_to_live_minutes   = betterado_elastic_pool.test.time_to_live_minutes
  auto_provision         = betterado_elastic_pool.test.auto_provision
  auto_update            = betterado_elastic_pool.test.auto_update
  azure_resource_id      = betterado_elastic_pool.test.azure_resource_id
}`, hclElasticPoolBasic(name, env))
}
