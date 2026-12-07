//go:build (all || data_agent) && !exclude_data_agent

package acceptancetests

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"fmt"
	"math/big"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccAgentDataSource_byIDAndName(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	agentName := testutils.GenerateResourceName()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating RSA key: %v", err)
	}
	exponent := base64.StdEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())
	modulus := base64.StdEncoding.EncodeToString(key.N.Bytes())

	config := fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name = "%[1]s"
}

resource "betterado_agent" "test" {
  pool_id = betterado_agent_pool.test.id
  name    = "%[2]s"
  authorization_public_key = {
    exponent = "%[3]s"
    modulus  = "%[4]s"
  }
  enabled           = false
  max_parallelism   = 2
  version           = "3.225.0"
  os_description    = "Linux data source acceptance"
  user_capabilities = { team = "blue" }
}

data "betterado_agent" "by_id" {
  pool_id  = betterado_agent_pool.test.id
  agent_id = betterado_agent.test.agent_id
}

data "betterado_agent" "by_name" {
  pool_id = betterado_agent_pool.test.id
  name    = betterado_agent.test.name
}
`, poolName, agentName, exponent, modulus)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkPoolAgentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_agent.by_id", "id", "betterado_agent.test", "id"),
					resource.TestCheckResourceAttr("data.betterado_agent.by_id", "name", agentName),
					resource.TestCheckResourceAttr("data.betterado_agent.by_id", "enabled", "false"),
					resource.TestCheckResourceAttr("data.betterado_agent.by_id", "max_parallelism", "2"),
					resource.TestCheckResourceAttr("data.betterado_agent.by_id", "version", "3.225.0"),
					resource.TestCheckResourceAttr("data.betterado_agent.by_id", "os_description", "Linux data source acceptance"),
					resource.TestCheckResourceAttr("data.betterado_agent.by_id", "user_capabilities.team", "blue"),
					resource.TestCheckResourceAttr("data.betterado_agent.by_id", "system_capabilities.Agent.Name", agentName),
					resource.TestCheckResourceAttrPair("data.betterado_agent.by_id", "authorization_client_id", "betterado_agent.test", "authorization_client_id"),
					resource.TestCheckResourceAttrPair("data.betterado_agent.by_id", "created_on", "betterado_agent.test", "created_on"),
					resource.TestCheckResourceAttrSet("data.betterado_agent.by_id", "status"),
					resource.TestCheckResourceAttrSet("data.betterado_agent.by_id", "provisioning_state"),
					resource.TestCheckResourceAttrPair("data.betterado_agent.by_name", "agent_id", "betterado_agent.test", "agent_id"),
					resource.TestCheckResourceAttrPair("data.betterado_agent.by_name", "id", "betterado_agent.test", "id"),
					resource.TestCheckResourceAttr("data.betterado_agent.by_name", "max_parallelism", "2"),
				),
			},
		},
	})
}

func TestAccAgentDataSource_invalidConfig(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_agent" "test" {
  pool_id = 1
}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`one \(and only one\) of \[agent_id\]`),
			},
			{
				Config: `data "betterado_agent" "test" {
  pool_id  = 1
  agent_id = 1
  name     = "x"
}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`one \(and only one\) of \[agent_id\]`),
			},
		},
	})
}
