//go:build (all || resource_securityrole_assignment) && !exclude_resource_securityrole_assignment

package acceptancetests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
)

const sraNode = "betterado_securityrole_assignment.test"

// sraScopeCase describes one role-assignment scope exercised live. Every case
// assigns a throwaway project group (never a real identity) and removes it.
type sraScopeCase struct {
	scope string
	// fixtureHCL creates the object the scope guards. The standing fixture
	// project is available as data.betterado_project.fixture.
	fixtureHCL string
	// resourceIDExpr is the HCL expression for the assignment's resource_id.
	resourceIDExpr string
	// roleA is assigned first, roleB by the update step.
	roleA, roleB string
}

// sraBaseHCL declares the fixture project, a throwaway group and the case's
// fixture objects.
func sraBaseHCL(groupName, fixtureHCL string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_group" "sra" {
  scope        = data.betterado_project.fixture.id
  display_name = %[2]q
}
%[3]s
`, SharedFixtureProjectName, groupName, fixtureHCL)
}

// sraAssignmentHCL declares the assignment under test. identityExpr and roleName
// are literal HCL fragments so a step can vary their casing.
func sraAssignmentHCL(c sraScopeCase, identityExpr, roleName string) string {
	return fmt.Sprintf(`
resource "betterado_securityrole_assignment" "test" {
  scope       = %[1]q
  resource_id = %[2]s
  identity_id = %[3]s
  role_name   = %[4]q
}
`, c.scope, c.resourceIDExpr, identityExpr, roleName)
}

func sraConfig(c sraScopeCase, groupName, roleName string) string {
	return sraBaseHCL(groupName, c.fixtureHCL) + sraAssignmentHCL(c, "betterado_group.sra.origin_id", roleName)
}

// sraDirectClient builds an AggregatedClient from the AZDO env vars, for
// fixtures and CheckDestroy (ProtoV6 factories expose no provider Meta).
func sraDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// sraImportIDFor builds `<scope>/<resource_id>/<identity_id>` from the state of
// the given node.
func sraImportIDFor(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", node)
		}
		a := rs.Primary.Attributes
		return fmt.Sprintf("%s/%s/%s", a["scope"], a["resource_id"], a["identity_id"]), nil
	}
}

// sraAssignedCheck asserts every computed attribute of an explicit assignment.
func sraAssignedCheck(c sraScopeCase, role string) resource.TestCheckFunc {
	return resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(sraNode, "scope", c.scope),
		resource.TestCheckResourceAttrSet(sraNode, "resource_id"),
		resource.TestCheckResourceAttrPair(sraNode, "identity_id", "betterado_group.sra", "origin_id"),
		resource.TestCheckResourceAttr(sraNode, "role_name", role),
		resource.TestCheckResourceAttr(sraNode, "access", "assigned"),
		resource.TestCheckResourceAttrSet(sraNode, "access_display_name"),
		resource.TestCheckResourceAttrSet(sraNode, "identity_display_name"),
		resource.TestCheckResourceAttrSet(sraNode, "identity_unique_name"),
		resource.TestCheckResourceAttrSet(sraNode, "role_display_name"),
		// The API reports the role definition's own scope, which for a per-object
		// assignment is not always the query scope: match the role name only.
		resource.TestMatchResourceAttr(sraNode, "role_identifier", regexp.MustCompile(`\.`+regexp.QuoteMeta(role)+`$`)),
		resource.TestCheckResourceAttrSet(sraNode, "role_allow_permissions"),
		resource.TestCheckResourceAttrSet(sraNode, "role_deny_permissions"),
		resource.TestCheckResourceAttrSet(sraNode, "role_description"),
	)
}

// runSraScopeTest runs apply, idempotency, update and import against a scope.
func runSraScopeTest(t *testing.T, c sraScopeCase, evidence bool) {
	t.Helper()
	groupName := testutils.GenerateResourceName()

	checkA := []resource.TestCheckFunc{sraAssignedCheck(c, c.roleA)}
	if evidence {
		checkA = append(checkA, captureSecurityRoleAssignmentEvidence(sraNode))
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityRoleAssignmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: sraConfig(c, groupName, c.roleA),
				Check:  resource.ComposeAggregateTestCheckFunc(checkA...),
			},
			{
				// Idempotency: re-plan must produce no diff.
				Config:             sraConfig(c, groupName, c.roleA),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Update: the role changes in place and so do the role fields.
				Config: sraConfig(c, groupName, c.roleB),
				Check:  sraAssignedCheck(c, c.roleB),
			},
			{
				ResourceName:      sraNode,
				ImportState:       true,
				ImportStateIdFunc: sraImportIDFor(sraNode),
				ImportStateVerify: true,
			},
		},
	})
}

// checkSecurityRoleAssignmentsDestroyed fails when an explicit assignment made
// by a destroyed betterado_securityrole_assignment still exists. An inherited
// row is ADO's own behaviour and is not a leftover.
func checkSecurityRoleAssignmentsDestroyed(s *terraform.State) error {
	clients, err := sraDirectClient()
	if err != nil {
		return fmt.Errorf("securityrole assignment destroy check: building client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_securityrole_assignment" {
			continue
		}
		scope := rs.Primary.Attributes["scope"]
		resourceID := rs.Primary.Attributes["resource_id"]
		identityID, err := uuid.Parse(rs.Primary.Attributes["identity_id"])
		if err != nil {
			return fmt.Errorf("securityrole assignment destroy check: identity_id: %w", err)
		}
		// The service can keep reporting a deleted assignment for a few seconds.
		err = testutils.EventuallyGone(func() error {
			assignment, err := clients.SecurityRolesClient.GetSecurityRoleAssignment(context.Background(), &sdkroles.GetSecurityRoleAssignmentArgs{
				Scope:      &scope,
				ResourceId: &resourceID,
				IdentityId: &identityID,
			})
			if err != nil {
				// The guarded object (and the project group) are destroyed in the
				// same run, so the route answers 400/403/404 for a gone object.
				if errors.Is(err, sdkroles.ErrAssignmentNotFound) || utils.ResponseWasNotFound(err) ||
					utils.ResponseWasStatusCode(err, http.StatusBadRequest) || utils.ResponseWasStatusCode(err, http.StatusForbidden) {
					return nil
				}
				return fmt.Errorf("securityrole assignment destroy check: %w", err)
			}
			if assignment != nil && assignment.Access != nil && !strings.EqualFold(*assignment.Access, "inherited") {
				return fmt.Errorf("security role assignment still exists after destroy: scope=%s resource_id=%s identity_id=%s", scope, resourceID, identityID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ── fixtures ──────────────────────────────────────────────────────────────────

const (
	sraEnvironmentHCL = `
resource "betterado_environment" "sra" {
  project_id = data.betterado_project.fixture.id
  name       = %q
}
`
	sraProjectIDExpr = "data.betterado_project.fixture.id"
)

func sraEnvironmentFixture() string {
	return fmt.Sprintf(sraEnvironmentHCL, testutils.GenerateResourceName())
}

func sraAgentPoolFixture() string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "sra" {
  name           = %q
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}
`, testutils.GenerateResourceName())
}

func sraAgentQueueFixture() string {
	return sraAgentPoolFixture() + `
resource "betterado_agent_queue" "sra" {
  project_id    = data.betterado_project.fixture.id
  agent_pool_id = betterado_agent_pool.sra.id
}
`
}

func sraVariableGroupFixture() string {
	return fmt.Sprintf(`
resource "betterado_variable_group" "sra" {
  project_id   = data.betterado_project.fixture.id
  name         = %q
  description  = "securityrole assignment acceptance fixture"
  allow_access = false
  variable {
    name  = "key1"
    value = "value1"
  }
}
`, testutils.GenerateResourceName())
}

func sraServiceEndpointFixture() string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "sra" {
  project_id            = data.betterado_project.fixture.id
  service_endpoint_name = %q
  server_url            = "https://some-server.example.com"
}
`, testutils.GenerateResourceName())
}

// ── tests ─────────────────────────────────────────────────────────────────────

// TestAccSecurityRoleAssignmentResource_basic assigns a throwaway project group
// a role on a project-level service connection scope: apply, idempotency,
// update and an import round trip.
func TestAccSecurityRoleAssignmentResource_basic(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.project.serviceendpointrole",
		resourceIDExpr: sraProjectIDExpr,
		roleA:          "Reader",
		roleB:          "User",
	}, true)
}

// TestAccSecurityRoleAssignmentResource_update changes the role of an
// environment assignment in place (the environment scope inherits roles).
func TestAccSecurityRoleAssignmentResource_update(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.environmentreferencerole",
		fixtureHCL:     sraEnvironmentFixture(),
		resourceIDExpr: `"${data.betterado_project.fixture.id}_${betterado_environment.sra.id}"`,
		roleA:          "Administrator",
		roleB:          "User",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_environmentRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.environmentrole",
		fixtureHCL:     sraEnvironmentFixture(),
		resourceIDExpr: "betterado_environment.sra.id",
		roleA:          "Administrator",
		roleB:          "User",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_serviceEndpointRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.serviceendpointrole",
		fixtureHCL:     sraServiceEndpointFixture(),
		resourceIDExpr: `"${data.betterado_project.fixture.id}_${betterado_serviceendpoint_generic.sra.id}"`,
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_libraryRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.library",
		resourceIDExpr: sraProjectIDExpr,
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_variableGroupRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.variablegroup",
		fixtureHCL:     sraVariableGroupFixture(),
		resourceIDExpr: `join("$", [data.betterado_project.fixture.id, betterado_variable_group.sra.id])`,
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_agentPoolRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.agentpoolrole",
		fixtureHCL:     sraAgentPoolFixture(),
		resourceIDExpr: "betterado_agent_pool.sra.id",
		roleA:          "Reader",
		roleB:          "ServiceAccount",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_globalAgentPoolRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.globalagentpoolrole",
		fixtureHCL:     sraAgentPoolFixture(),
		resourceIDExpr: "betterado_agent_pool.sra.id",
		roleA:          "Reader",
		roleB:          "ServiceAccount",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_agentQueueRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.agentqueuerole",
		fixtureHCL:     sraAgentQueueFixture(),
		resourceIDExpr: `"${data.betterado_project.fixture.id}_${betterado_agent_queue.sra.id}"`,
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_globalAgentQueueRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.globalagentqueuerole",
		resourceIDExpr: sraProjectIDExpr,
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}

// sraDeploymentPoolID returns the id of an existing deployment pool, or skips:
// classic pipelines are disabled on the live org, so no deployment pool can be
// created for the test.
func sraDeploymentPoolID(t *testing.T) string {
	t.Helper()
	id := os.Getenv("AZDO_TEST_DEPLOYMENT_POOL_ID")
	if id == "" {
		t.Skip("AZDO_TEST_DEPLOYMENT_POOL_ID not set: needs an existing deployment pool (classic pipelines must be enabled to create one)")
	}
	return id
}

// TestAccSecurityRoleAssignmentResource_deploymentPoolRole assigns a throwaway
// group a role on an existing deployment pool and removes it again.
func TestAccSecurityRoleAssignmentResource_deploymentPoolRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.deploymentpoolrole",
		resourceIDExpr: fmt.Sprintf("%q", sraDeploymentPoolID(t)),
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}

func TestAccSecurityRoleAssignmentResource_globalDeploymentPoolRole(t *testing.T) {
	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.globaldeploymentpoolrole",
		resourceIDExpr: fmt.Sprintf("%q", sraDeploymentPoolID(t)),
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}
