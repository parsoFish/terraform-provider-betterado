//go:build all || resource_elastic_pool || data_elastic_pool

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// elasticPoolTestEnv holds the Azure prerequisites of the elastic pool tests.
type elasticPoolTestEnv struct {
	spnID, spnSecret, tenantID, subID, subName, vmssID string
}

func elasticPoolTestEnvFromOS() elasticPoolTestEnv {
	return elasticPoolTestEnv{
		spnID:     os.Getenv("TEST_SPN_ID"),
		spnSecret: os.Getenv("TEST_SPN_SECRET"),
		tenantID:  os.Getenv("TEST_TENANT_ID"),
		subID:     os.Getenv("TEST_SUB_ID"),
		subName:   os.Getenv("TEST_SUB_NAME"),
		vmssID:    os.Getenv("TEST_AZURE_VMSS_ID"),
	}
}

// elasticPoolPreCheck skips the test unless a real Azure subscription, service
// principal and virtual machine scale set are configured. The Azure DevOps
// Elastic Pool API calls ARM to validate the VMSS, so absent or placeholder
// credentials fail at apply time; there is nothing to test without them.
func elasticPoolPreCheck(t *testing.T) {
	t.Helper()
	testutils.PreCheck(t, nil)
	for _, name := range []string{"TEST_SPN_ID", "TEST_SPN_SECRET", "TEST_TENANT_ID", "TEST_SUB_ID", "TEST_SUB_NAME", "TEST_AZURE_VMSS_ID"} {
		if os.Getenv(name) == "" {
			t.Skipf("Skipping elastic pool acceptance test: %s not set (an Azure subscription, service principal and VMSS are needed)", name)
		}
	}
	// The project's secrets.env placeholder uses "fake-spn-secret-for-elastic-pool-acc-test"
	// as the SPN secret, signalling that no real Azure VMSS infrastructure exists.
	if strings.Contains(os.Getenv("TEST_SPN_SECRET"), "fake") {
		t.Skip("Skipping elastic pool acceptance test: TEST_SPN_SECRET contains 'fake' — configure a real Azure VMSS + SPN to run this test")
	}
}

// checkElasticPoolDestroyedMux verifies that every elastic pool referenced in the
// state is gone after destroy. Uses GetDirectClient since we're using ProtoV6ProviderFactories.
// The service can serve a deleted pool for a few seconds, so the lookup is retried.
func checkElasticPoolDestroyedMux(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_elastic_pool" {
			continue
		}

		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Elastic Pool ID=%s cannot be parsed! Error=%v", res.Primary.ID, err)
		}

		if err := testutils.EventuallyGone(func() error {
			if _, err := clients.ElasticClient.GetElasticPool(context.Background(), elastic.GetElasticPoolArgs{PoolId: &id}); err == nil {
				return fmt.Errorf("Elastic Pool ID %d should not exist", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureElasticPoolEvidence performs a live API GET of the elastic pool and writes
// forge demo live-evidence to .forge/live-evidence/acceptance-resource-elastic-pool.json (AC3).
// Best-effort: a capture failure never fails the test.
func captureElasticPoolEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		poolIDStr := res.Primary.ID

		poolID, parseErr := strconv.Atoi(poolIDStr)
		if parseErr != nil {
			return nil //nolint:nilerr // best-effort: parse failure must not fail the test
		}

		clients, clientErr := testutils.GetDirectClient()
		if clientErr != nil {
			return nil //nolint:nilerr // best-effort: client failure must not fail the test
		}

		ep, readErr := clients.ElasticClient.GetElasticPool(context.Background(), elastic.GetElasticPoolArgs{PoolId: &poolID})
		if readErr != nil || ep == nil {
			return nil //nolint:nilerr // best-effort: API failure must not fail the test
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/distributedtask/elasticpools/%s?api-version=7.1-preview.1", orgURL, poolIDStr)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-elastic-pool", url, ep)
		return nil
	}
}

// hclElasticPoolTemplate builds the shared ADO infrastructure for elastic pool tests.
// It uses data "betterado_project" to look up the standing fixture project instead of
// creating a new one — the ADO org is at the 1000-project cap so project creates fail.
func hclElasticPoolTemplate(name string, env elasticPoolTestEnv) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[7]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                             = data.betterado_project.fixture.id
  service_endpoint_name                  = %[1]q
  description                            = "Managed by Terraform"
  service_endpoint_authentication_scheme = "ServicePrincipal"
  credentials {
    serviceprincipalid  = %[2]q
    serviceprincipalkey = %[3]q
  }
  azurerm_spn_tenantid      = %[4]q
  azurerm_subscription_id   = %[5]q
  azurerm_subscription_name = %[6]q
}
`, name, env.spnID, env.spnSecret, env.tenantID, env.subID, env.subName, SharedFixtureProjectName)
}

// elasticPoolOptions are the optional attributes of the elastic pool "test" as
// HCL literals; an empty one is written as null, which leaves it to the provider.
type elasticPoolOptions struct {
	osType, orchestrationType, maxSavedNodeCount string
	projectID, authorizeAllPipelines             string
	recycleAfterEachUse, agentInteractiveUI      string
	timeToLiveMinutes                            string
	autoProvision, autoUpdate, autoSize          string
}

func elasticPoolLiteral(v string) string {
	if v == "" {
		return "null"
	}
	return v
}

// hclElasticPoolConfig is the elastic pool "test" with the given options.
func hclElasticPoolConfig(name string, env elasticPoolTestEnv, o elasticPoolOptions) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_elastic_pool" "test" {
  name                    = %[2]q
  service_endpoint_id     = betterado_serviceendpoint_azurerm.test.id
  service_endpoint_scope  = data.betterado_project.fixture.id
  desired_idle            = 3
  max_capacity            = 3
  azure_resource_id       = %[3]q
  os_type                 = %[4]s
  orchestration_type      = %[5]s
  max_saved_node_count    = %[6]s
  project_id              = %[7]s
  authorize_all_pipelines = %[8]s
  recycle_after_each_use  = %[9]s
  agent_interactive_ui    = %[10]s
  time_to_live_minutes    = %[11]s
  auto_provision          = %[12]s
  auto_update             = %[13]s
  auto_size               = %[14]s
}
`, hclElasticPoolTemplate(name, env), name, env.vmssID,
		elasticPoolLiteral(o.osType), elasticPoolLiteral(o.orchestrationType), elasticPoolLiteral(o.maxSavedNodeCount),
		elasticPoolLiteral(o.projectID), elasticPoolLiteral(o.authorizeAllPipelines),
		elasticPoolLiteral(o.recycleAfterEachUse), elasticPoolLiteral(o.agentInteractiveUI),
		elasticPoolLiteral(o.timeToLiveMinutes),
		elasticPoolLiteral(o.autoProvision), elasticPoolLiteral(o.autoUpdate), elasticPoolLiteral(o.autoSize))
}

func hclElasticPoolBasic(name string, env elasticPoolTestEnv) string {
	return hclElasticPoolConfig(name, env, elasticPoolOptions{})
}

// elasticPoolVolatileAttributes are the attributes the service changes on its own,
// so an import read can differ from the apply read.
var elasticPoolVolatileAttributes = []string{
	"desired_size", "offline_since", "sizing_attempts", "state", "size", "target_size", "properties",
}
