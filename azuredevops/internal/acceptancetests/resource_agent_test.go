//go:build (all || resource_agent) && !exclude_resource_agent

package acceptancetests

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"fmt"
	"math/big"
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

// poolAgentPublicKey generates a throwaway RSA public key (exponent and
// modulus, base64) to register with an agent. Only the public half exists.
func poolAgentPublicKey(t *testing.T) (exponent, modulus string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating RSA key: %v", err)
	}
	e := big.NewInt(int64(key.E)).Bytes()
	return base64.StdEncoding.EncodeToString(e), base64.StdEncoding.EncodeToString(key.N.Bytes())
}

func TestAccAgent_basic(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	agentName := testutils.GenerateResourceName()
	exponent, modulus := poolAgentPublicKey(t)
	tfNode := "betterado_agent.test"

	first := hclPoolAgent(poolName, agentName, exponent, modulus, `
  enabled             = false
  max_parallelism     = 2
  version             = "3.225.0"
  os_description      = "Linux 6.1 acceptance"
  user_capabilities   = { team = "blue" }
  system_capabilities = { "Agent.OS" = "Linux" }`)
	second := hclPoolAgent(poolName, agentName+"-renamed", exponent, modulus, `
  enabled             = true
  max_parallelism     = 3
  version             = "3.226.0"
  os_description      = "Linux 6.2 acceptance"
  user_capabilities   = { team = "green", tier = "gold" }
  system_capabilities = { "Agent.OS" = "Linux" }`)
	third := hclPoolAgent(poolName, agentName+"-renamed", exponent, modulus, `
  enabled             = true
  max_parallelism     = 3
  version             = "3.226.0"
  os_description      = "Linux 6.2 acceptance"
  user_capabilities   = { team = "green", tier = "gold" }
  system_capabilities = { "Agent.OS" = "Windows_NT", python3 = "3.12" }`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkPoolAgentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", agentName),
					resource.TestCheckResourceAttr(tfNode, "enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "max_parallelism", "2"),
					resource.TestCheckResourceAttr(tfNode, "version", "3.225.0"),
					resource.TestCheckResourceAttr(tfNode, "os_description", "Linux 6.1 acceptance"),
					resource.TestCheckResourceAttr(tfNode, "user_capabilities.team", "blue"),
					resource.TestCheckResourceAttr(tfNode, "system_capabilities.Agent.OS", "Linux"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "agent_id"),
					resource.TestCheckResourceAttrSet(tfNode, "authorization_client_id"),
					// the service returns neither for an agent registered through the API
					resource.TestCheckNoResourceAttr(tfNode, "authorization_url"),
					resource.TestCheckNoResourceAttr(tfNode, "access_point"),
					resource.TestCheckNoResourceAttr(tfNode, "pending_update"),
					resource.TestCheckResourceAttr(tfNode, "authorization_public_key.exponent", exponent),
					resource.TestCheckResourceAttrSet(tfNode, "provisioning_state"),
					resource.TestCheckResourceAttrSet(tfNode, "status"),
					resource.TestCheckResourceAttrSet(tfNode, "status_changed_on"),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfNode, "properties.%"),
					checkPoolAgentAPI(tfNode, "3.225.0", false, 2, map[string]string{"team": "blue"}),
					capturePoolAgentEvidence(tfNode),
				),
			},
			// Idempotency: no perpetual diff
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// every updatable attribute changes
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", agentName+"-renamed"),
					resource.TestCheckResourceAttr(tfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "max_parallelism", "3"),
					resource.TestCheckResourceAttr(tfNode, "version", "3.226.0"),
					resource.TestCheckResourceAttr(tfNode, "os_description", "Linux 6.2 acceptance"),
					resource.TestCheckResourceAttr(tfNode, "user_capabilities.team", "green"),
					resource.TestCheckResourceAttr(tfNode, "user_capabilities.tier", "gold"),
					checkPoolAgentAPI(tfNode, "3.226.0", true, 3, map[string]string{"team": "green", "tier": "gold"}),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
			// the system capabilities cannot change in place: a new agent is registered
			{
				Config: third,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "system_capabilities.Agent.OS", "Windows_NT"),
					resource.TestCheckResourceAttr(tfNode, "system_capabilities.python3", "3.12"),
					resource.TestCheckResourceAttr(tfNode, "user_capabilities.tier", "gold"),
				),
			},
			{Config: third, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccAgent_invalidConfig(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclPoolAgentRaw(`pool_id = 1` + "\n  name = \"   \"\n  version = \"3.225.0\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be empty or whitespace`),
			},
			{
				Config:      hclPoolAgentRaw(`pool_id = 1` + "\n  name = \"x\"\n  version = \"3.225.0\"\n  max_parallelism = -1"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)max_parallelism.*at least 0`),
			},
			{
				Config:      hclPoolAgentRaw(`pool_id = 1` + "\n  name = \"x\"\n  version = \"2.101.0\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`not supported`),
			},
			{
				Config:      hclPoolAgentRaw(`pool_id = 1` + "\n  name = \"x\"\n  version = \"3.225.0\"\n  authorization_public_key = { exponent = \"!!\", modulus = \"AQAB\" }"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must be base64`),
			},
		},
	})
}

func hclPoolAgent(poolName, agentName, exponent, modulus, extra string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name = "%s"
}

resource "betterado_agent" "test" {
  pool_id = betterado_agent_pool.test.id
  name    = "%s"
  authorization_public_key = {
    exponent = "%s"
    modulus  = "%s"
  }
%s
}`, poolName, agentName, exponent, modulus, extra)
}

func hclPoolAgentRaw(body string) string {
	return fmt.Sprintf(`
resource "betterado_agent" "test" {
  %s
}`, body)
}

// checkPoolAgentAPI reads the agent straight from the API.
func checkPoolAgentAPI(tfNode, wantVersion string, wantEnabled bool, wantParallelism int, wantUserCaps map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		poolID, agentID, err := poolAgentIDsFromState(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		include := true
		agent, err := clients.TaskAgentClient.GetAgent(context.Background(), taskagent.GetAgentArgs{PoolId: &poolID, AgentId: &agentID, IncludeCapabilities: &include})
		if err != nil {
			return fmt.Errorf("reading agent %d/%d: %v", poolID, agentID, err)
		}
		if agent.Version == nil || *agent.Version != wantVersion {
			return fmt.Errorf("API version = %v, want %q", agent.Version, wantVersion)
		}
		if agent.Enabled == nil || *agent.Enabled != wantEnabled {
			return fmt.Errorf("API enabled = %v, want %v", agent.Enabled, wantEnabled)
		}
		if agent.MaxParallelism == nil || *agent.MaxParallelism != wantParallelism {
			return fmt.Errorf("API maxParallelism = %v, want %d", agent.MaxParallelism, wantParallelism)
		}
		got := map[string]string{}
		if agent.UserCapabilities != nil {
			got = *agent.UserCapabilities
		}
		if len(got) != len(wantUserCaps) {
			return fmt.Errorf("API userCapabilities = %v, want %v", got, wantUserCaps)
		}
		for k, v := range wantUserCaps {
			if got[k] != v {
				return fmt.Errorf("API userCapabilities = %v, want %v", got, wantUserCaps)
			}
		}
		return nil
	}
}

func poolAgentIDsFromState(s *terraform.State, tfNode string) (poolID, agentID int, err error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return 0, 0, fmt.Errorf("%s not found in state", tfNode)
	}
	parts := strings.Split(res.Primary.ID, "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("agent ID %q is not <pool_id>/<agent_id>", res.Primary.ID)
	}
	if poolID, err = strconv.Atoi(parts[0]); err != nil {
		return 0, 0, fmt.Errorf("parsing pool id in %q: %v", res.Primary.ID, err)
	}
	if agentID, err = strconv.Atoi(parts[1]); err != nil {
		return 0, 0, fmt.Errorf("parsing agent id in %q: %v", res.Primary.ID, err)
	}
	return poolID, agentID, nil
}

// checkPoolAgentDestroyed verifies every agent in state no longer exists; the
// destroy of the pool in the same config also removes its agents, so a pool that
// is gone counts as gone.
func checkPoolAgentDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client for destroy check: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_agent" {
			continue
		}
		parts := strings.Split(res.Primary.ID, "/")
		if len(parts) != 2 {
			return fmt.Errorf("agent ID %q is not <pool_id>/<agent_id>", res.Primary.ID)
		}
		poolID, err := strconv.Atoi(parts[0])
		if err != nil {
			return fmt.Errorf("parsing pool id in %q: %v", res.Primary.ID, err)
		}
		agentID, err := strconv.Atoi(parts[1])
		if err != nil {
			return fmt.Errorf("parsing agent id in %q: %v", res.Primary.ID, err)
		}
		err = testutils.EventuallyGone(func() error {
			_, err := clients.TaskAgentClient.GetAgent(context.Background(), taskagent.GetAgentArgs{PoolId: &poolID, AgentId: &agentID})
			if err == nil {
				return fmt.Errorf("agent %d in pool %d should not exist", agentID, poolID)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up agent %d in pool %d: %v", agentID, poolID, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// capturePoolAgentEvidence performs a real live API GET of the created agent
// and persists the response as live evidence. Best-effort.
func capturePoolAgentEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		poolID, agentID, err := poolAgentIDsFromState(s, tfNode)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		include := true
		agent, err := clients.TaskAgentClient.GetAgent(context.Background(), taskagent.GetAgentArgs{PoolId: &poolID, AgentId: &agentID, IncludeCapabilities: &include})
		if err != nil || agent == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/distributedtask/pools/%d/agents/%d?includeCapabilities=true&api-version=7.1", orgURL, poolID, agentID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-agent", url, agent)
		return nil
	}
}
