//go:build (all || resource_agent_pool_permissions) && !exclude_resource_agent_pool_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccAgentPoolPermissions_poolScope sets a group's permissions on one
// organisation agent pool (a pool object without agents), asserts them on the
// live ACL, updates them, imports the resource and checks the destroy.
func TestAccAgentPoolPermissions_poolScope(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tf := "betterado_agent_pool_permissions.test"
	legacy := ""

	initial := map[string]string{"View": "allow", "Listen": "allow", "Manage": "deny"}
	updated := map[string]string{"View": "deny", "Listen": "notset", "Manage": "deny", "Use": "allow"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20DistributedTaskNS, sp20AccTokenFromResource("betterado_agent_pool_permissions"), &legacy),
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolPermissionsPool(poolName, groupName, initial),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					resource.TestCheckResourceAttrPair(tf, "agent_pool_id", "betterado_agent_pool.test", "id"),
					resource.TestCheckNoResourceAttr(tf, "project_id"),
					resource.TestCheckNoResourceAttr(tf, "queue_id"),
					resource.TestCheckResourceAttrPair(tf, "principal", "betterado_group.principal", "descriptor"),
					resource.TestCheckResourceAttr(tf, "permissions.%", "3"),
					resource.TestCheckResourceAttr(tf, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Listen", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Manage", "deny"),
					sp20AccCheckServerPermissions(tf, sp20DistributedTaskNS, "acceptance-resource-agent-pool-permissions", initial),
				),
			},
			{
				Config:             hclAgentPoolPermissionsPool(poolName, groupName, initial),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclAgentPoolPermissionsPool(poolName, groupName, updated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "permissions.View", "deny"),
					resource.TestCheckResourceAttr(tf, "permissions.Listen", "notset"),
					resource.TestCheckResourceAttr(tf, "permissions.Use", "allow"),
					sp20AccCheckServerPermissions(tf, sp20DistributedTaskNS, "acceptance-resource-agent-pool-permissions", updated),
				),
			},
			{
				Config:             hclAgentPoolPermissionsPool(poolName, groupName, updated),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccAgentPoolPermissions_replace proves what replace does: with replace = false a permission the
// configuration stops naming is kept, with replace = true it is cleared from the principal's entry.
func TestAccAgentPoolPermissions_replace(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tf := "betterado_agent_pool_permissions.test"
	legacy := ""
	const evidence = "acceptance-resource-agent-pool-permissions"
	replaced := hclAgentPoolPermissionsPoolExtra(poolName, groupName, "replace = true", map[string]string{"View": "allow"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20DistributedTaskNS, sp20AccTokenFromResource("betterado_agent_pool_permissions"), &legacy),
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolPermissionsPoolExtra(poolName, groupName, "replace = false", map[string]string{"View": "allow", "Listen": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					resource.TestCheckResourceAttr(tf, "replace", "false"),
					sp20AccCheckServerPermissions(tf, sp20DistributedTaskNS, evidence, map[string]string{"View": "allow", "Listen": "deny"}),
				),
			},
			{
				// Merge: Listen is no longer named and is left as it is.
				Config: hclAgentPoolPermissionsPoolExtra(poolName, groupName, "replace = false", map[string]string{"View": "allow"}),
				Check:  sp20AccCheckServerPermissions(tf, sp20DistributedTaskNS, evidence, map[string]string{"View": "allow", "Listen": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared from the entry.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "replace", "true"),
					sp20AccCheckServerPermissions(tf, sp20DistributedTaskNS, evidence, map[string]string{"View": "allow", "Listen": "notset"}),
				),
			},
			{
				Config:             replaced,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccAgentPoolPermissions_queueScope sets a group's permissions on one
// agent queue of the standing fixture project.
func TestAccAgentPoolPermissions_queueScope(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tf := "betterado_agent_pool_permissions.test"
	legacy := ""
	perms := map[string]string{"View": "allow", "Use": "allow", "Manage": "deny"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20DistributedTaskNS, sp20AccTokenFromResource("betterado_agent_pool_permissions"), &legacy),
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolPermissionsQueue(poolName, groupName, perms),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttrPair(tf, "queue_id", "betterado_agent_queue.test", "id"),
					resource.TestCheckNoResourceAttr(tf, "agent_pool_id"),
					resource.TestCheckResourceAttr(tf, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Use", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Manage", "deny"),
					sp20AccCheckServerPermissions(tf, sp20DistributedTaskNS, "acceptance-resource-agent-pool-permissions-queue", perms),
				),
			},
			{
				Config:             hclAgentPoolPermissionsQueue(poolName, groupName, perms),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclAgentPoolPermissionsPool(poolName, groupName string, perms map[string]string) string {
	return hclAgentPoolPermissionsPoolExtra(poolName, groupName, "", perms)
}

// hclAgentPoolPermissionsPoolExtra is hclAgentPoolPermissionsPool with more arguments of the resource, such as replace.
func hclAgentPoolPermissionsPoolExtra(poolName, groupName, extra string, perms map[string]string) string {
	return hclEnvironmentPermissionsFixture(groupName) + fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

resource "betterado_agent_pool_permissions" "test" {
  agent_pool_id = betterado_agent_pool.test.id
  principal     = betterado_group.principal.descriptor
  %[3]s
  permissions = {
    %[2]s
  }
}
`, poolName, sp20AccHclPermissions(perms), extra)
}

func hclAgentPoolPermissionsQueue(poolName, groupName string, perms map[string]string) string {
	return hclEnvironmentPermissionsFixture(groupName) + fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.fixture.id
  agent_pool_id = betterado_agent_pool.test.id
}

resource "betterado_agent_pool_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  queue_id   = betterado_agent_queue.test.id
  principal  = betterado_group.principal.descriptor
  permissions = {
    %[2]s
  }
}
`, poolName, sp20AccHclPermissions(perms))
}
