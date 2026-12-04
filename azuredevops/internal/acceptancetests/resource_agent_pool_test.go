//go:build (all || resource_agent_pool) && !exclude_resource_agent_pool

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func TestAccAgentPool_basic(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolBasic(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttr(tfNode, "auto_provision", "false"),
					resource.TestCheckResourceAttr(tfNode, "auto_update", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
					// service-computed attributes
					resource.TestCheckResourceAttr(tfNode, "options", "none"),
					resource.TestCheckResourceAttr(tfNode, "is_hosted", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_legacy", "false"),
					resource.TestCheckResourceAttr(tfNode, "size", "0"),
					resource.TestCheckResourceAttrSet(tfNode, "auto_size"),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfNode, "scope"),
					resource.TestCheckResourceAttrSet(tfNode, "owner.id"),
					resource.TestCheckResourceAttrSet(tfNode, "owner.display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by.display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "properties.%"),
					resource.TestCheckNoResourceAttr(tfNode, "agent_cloud_id"),
					resource.TestCheckNoResourceAttr(tfNode, "metadata"),
					captureAgentPoolEvidence(tfNode),
				),
			},
			// Idempotency: no perpetual diff
			{
				Config:             hclAgentPoolBasic(poolName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAgentPool_update(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolBasic(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttr(tfNode, "auto_provision", "false"),
					resource.TestCheckResourceAttr(tfNode, "auto_update", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclAgentPoolUpdate(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttr(tfNode, "auto_provision", "true"),
					resource.TestCheckResourceAttr(tfNode, "auto_update", "true"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
					// non-default values, read back from the API
					resource.TestCheckResourceAttr(tfNode, "auto_size", "false"),
					resource.TestCheckResourceAttr(tfNode, "options", "singleUseAgents"),
					resource.TestCheckResourceAttr(tfNode, "metadata", "first note"),
					checkAgentPoolAPI(tfNode, "singleUseAgents", false, "first note"),
				),
			},
			// Idempotency after update
			{
				Config:             hclAgentPoolUpdate(poolName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// every updatable attribute changes again
			{
				Config: hclAgentPoolUpdateAgain(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "auto_size", "true"),
					resource.TestCheckResourceAttr(tfNode, "options", "singleUseAgents, preserveAgentOnJobFailure"),
					resource.TestCheckResourceAttr(tfNode, "metadata", "second note"),
					checkAgentPoolAPI(tfNode, "singleUseAgents, preserveAgentOnJobFailure", true, "second note"),
				),
			},
			{
				Config:             hclAgentPoolUpdateAgain(poolName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// metadata removed from configuration clears it on the pool
			{
				Config: hclAgentPoolUpdateNoMetadata(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(tfNode, "metadata"),
					checkAgentPoolAPI(tfNode, "singleUseAgents, preserveAgentOnJobFailure", true, ""),
				),
			},
		},
	})
}

// The documented spelling of pool_type ("Automation") used to fail with an
// inconsistent-result error after apply and then plan a replacement forever.
func TestAccAgentPool_poolTypeCase(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolWithType(poolName, "Automation"),
				Check:  resource.TestCheckResourceAttr(tfNode, "pool_type", "Automation"),
			},
			{
				Config:             hclAgentPoolWithType(poolName, "Automation"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// the lower-case spelling is the same type: no replacement, no diff
			{
				Config: hclAgentPoolWithType(poolName, "automation"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
			},
			{
				Config:             hclAgentPoolWithType(poolName, "automation"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccAgentPool_invalidConfig(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:             hclAgentPoolRaw(`name = "   "`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
				ExpectError:        regexp.MustCompile(`must not be empty or whitespace`),
			},
			{
				Config:      hclAgentPoolRaw(`name = "x"` + "\n  pool_type = \"build\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)pool_type.*(automation|deployment)`),
			},
			{
				Config:      hclAgentPoolRaw(`name = "x"` + "\n  options = \"elasticPool\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)options.*singleUseAgents`),
			},
		},
	})
}

// agent_cloud_id needs a registered agent cloud, which the shared organisation
// does not have (only the internal Azure Pipelines cloud exists).
func TestAccAgentPool_agentCloud(t *testing.T) {
	cloudID := os.Getenv("AZDO_TEST_AGENT_CLOUD_ID")
	if cloudID == "" {
		t.Skip("agent_cloud_id needs a registered agent cloud: AZDO_TEST_AGENT_CLOUD_ID not set")
	}
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolRaw(fmt.Sprintf("name = \"%s\"\n  agent_cloud_id = %s", poolName, cloudID)),
				Check:  resource.TestCheckResourceAttr(tfNode, "agent_cloud_id", cloudID),
			},
			{
				Config:             hclAgentPoolRaw(fmt.Sprintf("name = \"%s\"\n  agent_cloud_id = %s", poolName, cloudID)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAgentPool_requiresImportErrorStep(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolBasic(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttr(tfNode, "auto_provision", "false"),
					resource.TestCheckResourceAttr(tfNode, "auto_update", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
				),
			},
			{
				Config:      hclAgentPoolResourceRequiresImport(poolName),
				ExpectError: requiresImportError(poolName),
			},
		},
	})
}

// checkAgentPoolDestroyedFramework verifies all agent pools in state no longer exist.
// Uses getDirectClient() because ProtoV6ProviderFactories does not wire the SDKv2
// provider singleton's Meta, so testutils.GetProvider().Meta() would be nil.
func checkAgentPoolDestroyedFramework(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client for destroy check: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_agent_pool" {
			continue
		}

		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Agent Pool ID=%s cannot be parsed: %v", res.Primary.ID, err)
		}

		// the service can still serve a deleted pool for a few seconds
		err = testutils.EventuallyGone(func() error {
			_, err := clients.TaskAgentClient.GetAgentPool(clients.Ctx, taskagent.GetAgentPoolArgs{PoolId: &id})
			if err == nil {
				return fmt.Errorf("Agent Pool ID %d should not exist", id)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up Agent Pool ID %d: %v", id, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// checkAgentPoolAPI reads the pool and its metadata straight from the API and
// compares them with the expected values.
func checkAgentPoolAPI(tfNode, wantOptions string, wantAutoSize bool, wantMetadata string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		poolID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("parsing pool id %q: %v", res.Primary.ID, err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		pool, err := clients.TaskAgentClient.GetAgentPool(clients.Ctx, taskagent.GetAgentPoolArgs{PoolId: &poolID})
		if err != nil {
			return fmt.Errorf("reading pool %d: %v", poolID, err)
		}
		if pool.Options == nil || string(*pool.Options) != wantOptions {
			return fmt.Errorf("API options = %v, want %q", pool.Options, wantOptions)
		}
		// the single-pool GET never reports autoSize; the pool list does
		pools, err := clients.TaskAgentClient.GetAgentPools(clients.Ctx, taskagent.GetAgentPoolsArgs{PoolName: pool.Name})
		if err != nil {
			return fmt.Errorf("listing pool %d: %v", poolID, err)
		}
		var autoSize *bool
		for _, p := range *pools {
			if p.Id != nil && *p.Id == poolID {
				autoSize = p.AutoSize
			}
		}
		if autoSize == nil || *autoSize != wantAutoSize {
			return fmt.Errorf("API autoSize = %v, want %v", autoSize, wantAutoSize)
		}
		metadata, err := clients.PoolMetadataClient.GetPoolMetadata(clients.Ctx, poolID)
		if err != nil {
			return fmt.Errorf("reading pool %d metadata: %v", poolID, err)
		}
		if metadata != wantMetadata {
			return fmt.Errorf("API metadata = %q, want %q", metadata, wantMetadata)
		}
		return nil
	}
}

// captureAgentPoolEvidence performs a real live API GET of the created agent pool
// and persists the response as forge demo live-evidence (before destroy).
// Best-effort: a capture failure never fails the test.
func captureAgentPoolEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		poolIDStr := res.Primary.ID
		poolID, err := strconv.Atoi(poolIDStr)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort: client build failure does not fail the test
		}
		agentPool, err := clients.TaskAgentClient.GetAgentPool(clients.Ctx, taskagent.GetAgentPoolArgs{PoolId: &poolID})
		if err != nil || agentPool == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/distributedtask/pools/%s?api-version=7.1", orgURL, poolIDStr)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-agent-pool", url, agentPool)
		return nil
	}
}

func requiresImportError(_ string) *regexp.Regexp {
	// With ProtoV6ProviderFactories (terraform-plugin-framework), Terraform CLI
	// writes diagnostic messages to stdout (not to stderr). tfexec captures only
	// stderr in the error string, so err.Error() is "Error running apply:
	// exit status 1". We match on that to confirm the duplicate-name apply fails.
	return regexp.MustCompile(`exit status 1`)
}

func hclAgentPoolBasic(name string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}`, name)
}

func hclAgentPoolUpdate(name string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = true
  auto_update    = true
  pool_type      = "automation"
  auto_size      = false
  options        = "singleUseAgents"
  metadata       = "first note"
}`, name)
}

func hclAgentPoolUpdateAgain(name string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = true
  auto_update    = true
  pool_type      = "automation"
  auto_size      = true
  options        = "singleUseAgents, preserveAgentOnJobFailure"
  metadata       = "second note"
}`, name)
}

func hclAgentPoolUpdateNoMetadata(name string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = true
  auto_update    = true
  pool_type      = "automation"
  auto_size      = true
  options        = "singleUseAgents, preserveAgentOnJobFailure"
}`, name)
}

func hclAgentPoolWithType(name, poolType string) string {
	return hclAgentPoolRaw(fmt.Sprintf("name      = \"%s\"\n  pool_type = \"%s\"", name, poolType))
}

// hclAgentPoolRaw wraps the given attribute lines in a betterado_agent_pool.test resource.
func hclAgentPoolRaw(attributes string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  %s
}`, attributes)
}

func hclAgentPoolResourceRequiresImport(name string) string {
	return fmt.Sprintf(`
%s

resource "betterado_agent_pool" "import" {
  name           = betterado_agent_pool.test.name
  auto_provision = betterado_agent_pool.test.auto_provision
  auto_update    = betterado_agent_pool.test.auto_update
  pool_type      = betterado_agent_pool.test.pool_type
}`, hclAgentPoolBasic(name))
}
