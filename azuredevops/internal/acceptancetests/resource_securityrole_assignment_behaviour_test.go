//go:build (all || resource_securityrole_assignment) && !exclude_resource_securityrole_assignment

package acceptancetests

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
)

// sraGroupHCL declares a throwaway project group in the standing fixture project.
func sraGroupHCL(label, name string) string {
	return fmt.Sprintf(`
resource "betterado_group" %[1]q {
  scope        = data.betterado_project.fixture.id
  display_name = %[2]q
}
`, label, name)
}

const sraFixtureProjectHCL = `
data "betterado_project" "fixture" {
  name = "betterado-standing-demo"
}
`

// explicitAssignment returns the live assignment of an identity, or nil when
// the identity has no explicit (non-inherited) assignment.
func explicitAssignment(scope, resourceID, identityID string) (*sdkroles.SecurityRoleAssignment, error) {
	clients, err := sraDirectClient()
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(identityID)
	if err != nil {
		return nil, err
	}
	a, err := clients.SecurityRolesClient.GetSecurityRoleAssignment(context.Background(), &sdkroles.GetSecurityRoleAssignmentArgs{
		Scope: &scope, ResourceId: &resourceID, IdentityId: &id,
	})
	if err != nil {
		if errors.Is(err, sdkroles.ErrAssignmentNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if a == nil || a.Access == nil || strings.EqualFold(*a.Access, "inherited") {
		return nil, nil
	}
	return a, nil
}

const (
	sraGonePollInterval = 5 * time.Second
	sraGonePollTimeout  = 2 * time.Minute
	sraGoneConsecutive  = 2
)

// waitExplicitAssignmentGone polls until the identity has no explicit
// assignment on consecutive reads, or the timeout elapses.
func waitExplicitAssignmentGone(scope, resourceID, identityID string) error {
	deadline := time.Now().Add(sraGonePollTimeout)
	consecutive := 0
	var lastErr error
	for {
		a, err := explicitAssignment(scope, resourceID, identityID)
		switch {
		case err != nil:
			lastErr, consecutive = err, 0
		case a != nil:
			lastErr, consecutive = fmt.Errorf("explicit assignment still reported (access=%v)", a.Access), 0
		default:
			lastErr = nil
			consecutive++
			if consecutive >= sraGoneConsecutive {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for explicit assignment on %s/%s to disappear: %v", scope, resourceID, lastErr)
		}
		time.Sleep(sraGonePollInterval)
	}
}

// checkNoExplicitAssignment asserts the group in groupNode holds no explicit
// assignment on scope/resourceID (the replaced assignment left nothing behind).
func checkNoExplicitAssignment(scope, resourceIDAttrNode, groupNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		g, ok := s.RootModule().Resources[groupNode]
		if !ok {
			return fmt.Errorf("group %s not in state", groupNode)
		}
		p, ok := s.RootModule().Resources[resourceIDAttrNode]
		if !ok {
			return fmt.Errorf("project data %s not in state", resourceIDAttrNode)
		}
		a, err := explicitAssignment(scope, p.Primary.Attributes["id"], g.Primary.Attributes["origin_id"])
		if err != nil {
			return err
		}
		if a != nil {
			return fmt.Errorf("explicit assignment left behind on scope %s for %s", scope, groupNode)
		}
		return nil
	}
}

// An upper-case identity_id produces no diff: the API returns the UUID in
// lower case and Read must not overwrite the configured value.
func TestAccSecurityRoleAssignmentResource_identityCaseInsensitive(t *testing.T) {
	c := sraScopeCase{
		scope:          "distributedtask.project.serviceendpointrole",
		resourceIDExpr: sraProjectIDExpr,
	}
	group := testutils.GenerateResourceName()
	upper := sraBaseHCL(group, "") + sraAssignmentHCL(c, "upper(betterado_group.sra.origin_id)", "Reader")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityRoleAssignmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: upper,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(sraNode, "identity_id", regexp.MustCompile(`^[0-9A-F-]{36}$`)),
					resource.TestCheckResourceAttr(sraNode, "access", "assigned"),
				),
			},
			{
				Config:             upper,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// The API matches the role name case-sensitively, so a wrongly-cased role_name
// fails at apply with the API's message instead of drifting afterwards.
func TestAccSecurityRoleAssignmentResource_roleNameIsCaseSensitive(t *testing.T) {
	c := sraScopeCase{
		scope:          "distributedtask.project.serviceendpointrole",
		resourceIDExpr: sraProjectIDExpr,
	}
	group := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityRoleAssignmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      sraConfig(c, group, "READER"),
				ExpectError: regexp.MustCompile(`does not exist in the current scope`),
			},
		},
	})
}

// Changing scope replaces the assignment and removes the one on the old scope.
func TestAccSecurityRoleAssignmentResource_scopeChangeReplaces(t *testing.T) {
	group := testutils.GenerateResourceName()
	first := sraScopeCase{scope: "distributedtask.project.serviceendpointrole", resourceIDExpr: sraProjectIDExpr}
	second := sraScopeCase{scope: "distributedtask.library", resourceIDExpr: sraProjectIDExpr}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityRoleAssignmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: sraConfig(first, group, "Reader"),
				Check:  resource.TestCheckResourceAttr(sraNode, "scope", first.scope),
			},
			{
				Config: sraConfig(second, group, "Reader"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sraNode, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(sraNode, "scope", second.scope),
					checkNoExplicitAssignment(first.scope, "data.betterado_project.fixture", "betterado_group.sra"),
				),
			},
		},
	})
}

// Changing identity_id replaces the assignment and removes the previous
// identity's assignment.
func TestAccSecurityRoleAssignmentResource_identityChangeReplaces(t *testing.T) {
	g1, g2 := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	c := sraScopeCase{scope: "distributedtask.project.serviceendpointrole", resourceIDExpr: sraProjectIDExpr}
	cfg := func(identity string) string {
		return sraFixtureProjectHCL + sraGroupHCL("g1", g1) + sraGroupHCL("g2", g2) + sraAssignmentHCL(c, identity, "Reader")
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityRoleAssignmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg("betterado_group.g1.origin_id"),
				Check:  resource.TestCheckResourceAttrPair(sraNode, "identity_id", "betterado_group.g1", "origin_id"),
			},
			{
				Config: cfg("betterado_group.g2.origin_id"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sraNode, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(sraNode, "identity_id", "betterado_group.g2", "origin_id"),
					checkNoExplicitAssignment(c.scope, "data.betterado_project.fixture", "betterado_group.g1"),
				),
			},
		},
	})
}

// An explicit assignment removed out of band while the same role is still
// inherited from the parent scope is detected as drift and re-created.
func TestAccSecurityRoleAssignmentResource_inheritedDrift(t *testing.T) {
	group := testutils.GenerateResourceName()
	cfg := sraFixtureProjectHCL + sraGroupHCL("sra", group) + sraAgentQueueFixture() + `
resource "betterado_securityrole_assignment" "parent" {
  scope       = "distributedtask.agentqueuerole"
  resource_id = data.betterado_project.fixture.id
  identity_id = betterado_group.sra.origin_id
  role_name   = "Reader"
}

resource "betterado_securityrole_assignment" "test" {
  depends_on  = [betterado_securityrole_assignment.parent]
  scope       = "distributedtask.agentqueuerole"
  resource_id = "${data.betterado_project.fixture.id}_${betterado_agent_queue.sra.id}"
  identity_id = betterado_group.sra.origin_id
  role_name   = "Reader"
}
`
	removeOutOfBand := func(s *terraform.State) error {
		rs := s.RootModule().Resources[sraNode]
		if rs == nil {
			return fmt.Errorf("%s not in state", sraNode)
		}
		clients, err := sraDirectClient()
		if err != nil {
			return err
		}
		scope, resourceID := rs.Primary.Attributes["scope"], rs.Primary.Attributes["resource_id"]
		id, err := uuid.Parse(rs.Primary.Attributes["identity_id"])
		if err != nil {
			return err
		}
		if err := clients.SecurityRolesClient.DeleteSecurityRoleAssignment(context.Background(), &sdkroles.DeleteSecurityRoleAssignmentArgs{
			Scope: &scope, ResourceId: &resourceID, IdentityId: &id,
		}); err != nil {
			return err
		}
		// The list endpoint is eventually consistent: a read right after the
		// delete still returns the explicit row. Wait until the removal is
		// visible on consecutive reads so the refresh that follows sees it.
		return waitExplicitAssignmentGone(scope, resourceID, id.String())
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityRoleAssignmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr(sraNode, "access", "assigned"),
			},
			{
				// No-op apply; the check removes the explicit assignment, and the
				// plan that follows must see the drift although the role is
				// still inherited from the project-level assignment.
				Config:             cfg,
				Check:              removeOutOfBand,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr(sraNode, "access", "assigned"),
			},
		},
	})
}

// The timeouts block is accepted and stored.
func TestAccSecurityRoleAssignmentResource_timeouts(t *testing.T) {
	group := testutils.GenerateResourceName()
	cfg := sraBaseHCL(group, "") + `
resource "betterado_securityrole_assignment" "test" {
  scope       = "distributedtask.project.serviceendpointrole"
  resource_id = data.betterado_project.fixture.id
  identity_id = betterado_group.sra.origin_id
  role_name   = "Reader"

  timeouts = {
    create = "20m"
    update = "20m"
    delete = "20m"
  }
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityRoleAssignmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(sraNode, "timeouts.create", "20m"),
					resource.TestCheckResourceAttr(sraNode, "timeouts.delete", "20m"),
					resource.TestCheckResourceAttr(sraNode, "access", "assigned"),
				),
			},
			{
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
