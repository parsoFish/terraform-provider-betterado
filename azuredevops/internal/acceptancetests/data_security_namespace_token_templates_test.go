//go:build all

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Acceptance tests for the token templates of betterado_security_namespace_token
// that were added for security-permissions-161..270. Every token is read back from
// the live organisation: where the shape is served by an existing access control
// list the test asserts that exact token has an ACL (read only; nothing here ever
// writes an ACL).

// secNsTokenNamespaces are the namespace ids the tests read ACLs from.
var secNsTokenNamespaces = map[string]string{
	"AccountAdminSecurity":           "11238e09-49f2-40c7-94d0-8f0307204ce4",
	"BoardsExternalIntegration":      "5ab15bc8-4ea1-d0f3-8344-cab8fe976877",
	"DashboardsPrivileges":           "8adf73b7-389a-4276-b638-fe1653f7efc7",
	"DistributedTask":                "101eae8c-1709-47f9-b228-0e476c35b3ba",
	"Environment":                    "83d4c2e6-e57d-4d6e-892b-b87222b7ad20",
	"Identity":                       "5a27515b-ccd7-42c9-84f1-54c998f03866",
	"Library":                        "b7e84409-6553-448a-bbb2-af228e07cbeb",
	"MetaTask":                       "f6a4de49-dbe2-4704-86dc-f8ec1a294436",
	"Plan":                           "bed337f8-e5f3-4fb9-80da-81e17d06e7a8",
	"ReleaseManagement2":             "c788c23e-1b46-4162-8f5e-d7585343b5de",
	"ServiceEndpoints":               "49b48001-ca20-4adc-8111-5b60c903a50c",
	"VersionControlItems":            "a39371cf-0841-4c16-bbd3-276e341bc052",
	"WorkItemTrackingAdministration": "445d2788-c5fb-4132-bbef-09c4045ad93f",
	"Workspaces":                     "93bafc04-9075-403a-9367-b7164eac6b5c",
}

const secNsTokenTfNode = "data.betterado_security_namespace_token.test"

// secNsTokenProjectHCL reads the shared fixture project.
func secNsTokenProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}
`, SharedFixtureProjectName)
}

// secNsTokenACLExists asserts that the token the data source produced has an access
// control list in the namespace (a read; the service can lag behind a create).
func secNsTokenACLExists(namespace string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[secNsTokenTfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", secNsTokenTfNode)
		}
		token := res.Primary.Attributes["token"]
		nsID, err := uuid.Parse(secNsTokenNamespaces[namespace])
		if err != nil {
			return fmt.Errorf("namespace %s: %w", namespace, err)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		var acls *[]security.AccessControlList
		err = testutils.EventuallyGone(func() error { // polls until the ACL is served
			acls, err = clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
				SecurityNamespaceId: &nsID,
				Token:               converter.String(token),
			})
			if err != nil {
				return fmt.Errorf("querying ACLs of %s: %w", namespace, err)
			}
			if acls != nil {
				for _, acl := range *acls {
					if acl.Token != nil && secNsTokenSame(namespace, *acl.Token, token) {
						return nil
					}
				}
			}
			return fmt.Errorf("no ACL for token %q in namespace %s", token, namespace)
		})
		if err != nil {
			return err
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-security-namespace-token",
			fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&api-version=7.1", orgURL, nsID, token), acls)
		return nil
	}
}

// secNsTokenSame compares a served ACL token with the generated one. The
// Workspaces namespace serves its root ACL under the empty token although "/" is
// the root token (a query for either returns that one ACL).
func secNsTokenSame(namespace, served, generated string) bool {
	if namespace == "Workspaces" && generated == "/" && served == "" {
		return true
	}
	return strings.EqualFold(served, generated)
}

// secNsTokenDestroyAll runs several destroy checks in order.
func secNsTokenDestroyAll(checks ...resource.TestCheckFunc) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, check := range checks {
			if err := check(s); err != nil {
				return err
			}
		}
		return nil
	}
}

// secNsTokenNoDestroy is for tests whose configuration creates nothing.
func secNsTokenNoDestroy(*terraform.State) error { return nil }

// secNsTokenRun runs one config through apply, a no-change plan, and checks.
func secNsTokenRun(t *testing.T, config string, destroy resource.TestCheckFunc, checks ...resource.TestCheckFunc) {
	t.Helper()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             destroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func secNsTokenAttr(value string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttr(secNsTokenTfNode, "token", value)
}

// secNsTokenMatches asserts the config's "token_matches" output (the expected token
// is composed in HCL from the ids of the objects the config creates).
func secNsTokenMatches() resource.TestCheckFunc {
	return resource.TestCheckOutput("token_matches", "true")
}

func TestAccDataSecurityNamespaceToken_accountAdminSecurity(t *testing.T) {
	secNsTokenRun(t, `
data "betterado_security_namespace_token" "test" {
  namespace_name = "AccountAdminSecurity"
}
`, secNsTokenNoDestroy,
		secNsTokenAttr("/Ownership"),
		secNsTokenACLExists("AccountAdminSecurity"))
}

func TestAccDataSecurityNamespaceToken_boardsExternalIntegration(t *testing.T) {
	secNsTokenRun(t, secNsTokenProjectHCL()+`
data "betterado_security_namespace_token" "test" {
  namespace_name = "BoardsExternalIntegration"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "$/${data.betterado_project.project.id}"
}
`, secNsTokenNoDestroy,
		secNsTokenMatches(),
		secNsTokenACLExists("BoardsExternalIntegration"))
}

func TestAccDataSecurityNamespaceToken_dashboardsPrivileges(t *testing.T) {
	name := testutils.GenerateResourceName()
	secNsTokenRun(t, secNsTokenProjectHCL()+fmt.Sprintf(`
resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.project.id
  name       = %q
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "DashboardsPrivileges"
  identifiers = {
    project_id   = data.betterado_project.project.id
    dashboard_id = betterado_dashboard.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "$/${data.betterado_project.project.id}/00000000-0000-0000-0000-000000000000/${betterado_dashboard.test.id}"
}
`, name), checkDashboardDestroyed,
		secNsTokenMatches(),
		secNsTokenACLExists("DashboardsPrivileges"))
}

func TestAccDataSecurityNamespaceToken_distributedTaskAgentPoolAndQueue(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	secNsTokenRun(t, secNsTokenProjectHCL()+testutils.HclAgentPoolResource(poolName)+`
resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.project.id
  agent_pool_id = betterado_agent_pool.pool.id
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "DistributedTask"
  identifiers = {
    agent_pool_id = betterado_agent_pool.pool.id
  }
}

data "betterado_security_namespace_token" "queue" {
  namespace_name = "DistributedTask"
  identifiers = {
    project_id     = data.betterado_project.project.id
    agent_queue_id = betterado_agent_queue.test.id
  }
}

data "betterado_security_namespace_token" "queues" {
  namespace_id = "101eae8c-1709-47f9-b228-0e476c35b3ba"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

output "token_matches" {
  value = (
    data.betterado_security_namespace_token.test.token == "AgentPools/${betterado_agent_pool.pool.id}" &&
    data.betterado_security_namespace_token.queue.token == "AgentQueues/${data.betterado_project.project.id}/${betterado_agent_queue.test.id}" &&
    data.betterado_security_namespace_token.queues.token == "AgentQueues/${data.betterado_project.project.id}"
  )
}
`, secNsTokenDestroyAll(checkAgentQueueDestroyed, checkAgentPoolDestroyedFramework),
		secNsTokenMatches(),
		secNsTokenACLOfNode("data.betterado_security_namespace_token.queues", "DistributedTask"))
}

func TestAccDataSecurityNamespaceToken_environment(t *testing.T) {
	name := testutils.GenerateResourceName()
	secNsTokenRun(t, secNsTokenProjectHCL()+fmt.Sprintf(`
resource "betterado_environment" "test" {
  project_id = data.betterado_project.project.id
  name       = %q
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Environment"
  identifiers = {
    project_id     = data.betterado_project.project.id
    environment_id = betterado_environment.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "Environments/${data.betterado_project.project.id}/${betterado_environment.test.id}"
}
`, name), checkEnvironmentDestroyed,
		secNsTokenMatches(),
		secNsTokenACLExists("Environment"))
}

func TestAccDataSecurityNamespaceToken_identity(t *testing.T) {
	name := testutils.GenerateResourceName()
	secNsTokenRun(t, secNsTokenProjectHCL()+fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.project.id
  display_name = %q
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Identity"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

data "betterado_security_namespace_token" "group" {
  namespace_name = "Identity"
  identifiers = {
    project_id = data.betterado_project.project.id
    group_id   = betterado_group.test.origin_id
  }
}

output "token_matches" {
  value = (
    data.betterado_security_namespace_token.test.token == data.betterado_project.project.id &&
    data.betterado_security_namespace_token.group.token == "${data.betterado_project.project.id}\\${betterado_group.test.origin_id}"
  )
}
`, name), checkGroupDestroyed,
		secNsTokenMatches(),
		secNsTokenACLExists("Identity"))
}

func TestAccDataSecurityNamespaceToken_library(t *testing.T) {
	name := testutils.GenerateResourceName()
	secNsTokenRun(t, secNsTokenProjectHCL()+fmt.Sprintf(`
resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.project.id
  name         = %q
  allow_access = true
  variable {
    name  = "key1"
    value = "value1"
  }
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Library"
  identifiers = {
    project_id        = data.betterado_project.project.id
    variable_group_id = betterado_variable_group.test.id
  }
}

data "betterado_security_namespace_token" "project" {
  namespace_name = "Library"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

output "token_matches" {
  value = (
    data.betterado_security_namespace_token.test.token == "Library/${data.betterado_project.project.id}/VariableGroup/${betterado_variable_group.test.id}" &&
    data.betterado_security_namespace_token.project.token == "Library/${data.betterado_project.project.id}"
  )
}
`, name), checkVariableGroupDestroyedMux,
		secNsTokenMatches(),
		secNsTokenACLOfNode("data.betterado_security_namespace_token.project", "Library"))
}

// secNsTokenACLOfNode is secNsTokenACLExists for a data source other than "test".
func secNsTokenACLOfNode(node, namespace string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		copied := &terraform.State{Modules: []*terraform.ModuleState{{
			Path:      []string{"root"},
			Resources: map[string]*terraform.ResourceState{secNsTokenTfNode: res},
		}}}
		return secNsTokenACLExists(namespace)(copied)
	}
}

func TestAccDataSecurityNamespaceToken_metaTask(t *testing.T) {
	secNsTokenRun(t, secNsTokenProjectHCL()+`
data "betterado_security_namespace_token" "test" {
  namespace_name = "MetaTask"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == data.betterado_project.project.id
}
`, secNsTokenNoDestroy,
		secNsTokenMatches(),
		secNsTokenACLExists("MetaTask"))
}

func TestAccDataSecurityNamespaceToken_plan(t *testing.T) {
	secNsTokenRun(t, `
data "betterado_security_namespace_token" "test" {
  namespace_name = "Plan"
}
`, secNsTokenNoDestroy,
		secNsTokenAttr("Plan"),
		secNsTokenACLExists("Plan"))
}

func TestAccDataSecurityNamespaceToken_releaseManagementProject(t *testing.T) {
	secNsTokenRun(t, secNsTokenProjectHCL()+`
data "betterado_security_namespace_token" "test" {
  namespace_name = "ReleaseManagement"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == data.betterado_project.project.id
}
`, secNsTokenNoDestroy,
		secNsTokenMatches(),
		secNsTokenACLExists("ReleaseManagement2"))
}

func TestAccDataSecurityNamespaceToken_releaseManagementDefinition(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := uuid.New().String()[:8] + "-" + testutils.GenerateResourceName()
	secNsTokenRun(t, hclReleaseDefinitionBasicArraySyntax(name, fixture)+`
data "betterado_security_namespace_token" "test" {
  namespace_name = "ReleaseManagement"
  identifiers = {
    project_id    = betterado_release_definition.test.project_id
    definition_id = betterado_release_definition.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "${betterado_release_definition.test.project_id}/${betterado_release_definition.test.id}"
}
`, checkReleaseDefinitionDestroyed,
		secNsTokenMatches())
}

func TestAccDataSecurityNamespaceToken_serviceEndpoints(t *testing.T) {
	name := testutils.GenerateResourceName()
	secNsTokenRun(t, secNsTokenProjectHCL()+fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = %q
  description           = "token fixture"
  server_url            = "https://example.invalid"
  username              = "token-fixture"
  password              = "token-fixture-password"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "ServiceEndpoints"
  identifiers = {
    project_id          = data.betterado_project.project.id
    service_endpoint_id = betterado_serviceendpoint_generic.test.id
  }
}

data "betterado_security_namespace_token" "project" {
  namespace_name = "ServiceEndpoints"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

output "token_matches" {
  value = (
    data.betterado_security_namespace_token.test.token == "endpoints/${data.betterado_project.project.id}/${betterado_serviceendpoint_generic.test.id}" &&
    data.betterado_security_namespace_token.project.token == "endpoints/${data.betterado_project.project.id}"
  )
}
`, name), secNsTokenDestroyAll(checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_generic")),
		secNsTokenMatches(),
		secNsTokenACLOfNode("data.betterado_security_namespace_token.project", "ServiceEndpoints"))
}

func TestAccDataSecurityNamespaceToken_utilizationPermissions(t *testing.T) {
	secNsTokenRun(t, `
data "betterado_security_namespace_token" "test" {
  namespace_name = "UtilizationPermissions"
}
`, secNsTokenNoDestroy, secNsTokenAttr("/"))
}

func TestAccDataSecurityNamespaceToken_versionControlItems(t *testing.T) {
	secNsTokenRun(t, secNsTokenProjectHCL()+`
data "betterado_security_namespace_token" "test" {
  namespace_name = "VersionControlItems"
  identifiers = {
    project_name = data.betterado_project.project.name
  }
}

data "betterado_security_namespace_token" "root" {
  namespace_name = "VersionControlItems"
}

output "token_matches" {
  value = (
    data.betterado_security_namespace_token.test.token == "$/${data.betterado_project.project.name}" &&
    data.betterado_security_namespace_token.root.token == "$"
  )
}
`, secNsTokenNoDestroy,
		secNsTokenMatches(),
		secNsTokenACLExists("VersionControlItems"),
		secNsTokenACLOfNode("data.betterado_security_namespace_token.root", "VersionControlItems"))
}

func TestAccDataSecurityNamespaceToken_workItemTrackingAdministration(t *testing.T) {
	secNsTokenRun(t, `
data "betterado_security_namespace_token" "test" {
  namespace_name = "WorkItemTrackingAdministration"
}
`, secNsTokenNoDestroy,
		secNsTokenAttr("WorkItemTrackingPrivileges"),
		secNsTokenACLExists("WorkItemTrackingAdministration"))
}

func TestAccDataSecurityNamespaceToken_workItemTrackingProvision(t *testing.T) {
	secNsTokenRun(t, secNsTokenProjectHCL()+`
data "betterado_security_namespace_token" "test" {
  namespace_name = "WorkItemTrackingProvision"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "$/${data.betterado_project.project.id}"
}
`, secNsTokenNoDestroy, secNsTokenMatches())
}

func TestAccDataSecurityNamespaceToken_workspaces(t *testing.T) {
	secNsTokenRun(t, `
data "betterado_security_namespace_token" "test" {
  namespace_name = "Workspaces"
}
`, secNsTokenNoDestroy,
		secNsTokenAttr("/"),
		secNsTokenACLExists("Workspaces"))
}

// ── lookup keys (security-permissions-161) ────────────────────────────────────

func TestAccDataSecurityNamespaceToken_nameIsCaseInsensitive(t *testing.T) {
	secNsTokenRun(t, `
data "betterado_security_namespace_token" "test" {
  namespace_name = "workitemtrackingadministration"
}
`, secNsTokenNoDestroy, secNsTokenAttr("WorkItemTrackingPrivileges"))
}

func TestAccDataSecurityNamespaceToken_bothLookupKeysRejected(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_security_namespace_token" "test" {
  namespace_id   = "11238e09-49f2-40c7-94d0-8f0307204ce4"
  namespace_name = "AccountAdminSecurity"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination|Attribute "namespace_name" cannot be specified`),
			},
			{
				Config: `
data "betterado_security_namespace_token" "test" {
  identifiers = {
    project_id = "00000000-0000-0000-0000-000000000000"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Missing Attribute Configuration|No attribute specified`),
			},
		},
	})
}

// ── identifier info (security-permissions-219) ────────────────────────────────

func TestAccDataSecurityNamespaceToken_returnIdentifierInfo(t *testing.T) {
	secNsTokenRun(t, `
data "betterado_security_namespace_token" "test" {
  namespace_name         = "Environment"
  return_identifier_info = true
}
`, secNsTokenNoDestroy,
		resource.TestCheckResourceAttr(secNsTokenTfNode, "return_identifier_info", "true"),
		resource.TestCheckResourceAttr(secNsTokenTfNode, "token", ""),
		resource.TestCheckResourceAttr(secNsTokenTfNode, "required_identifiers.#", "1"),
		resource.TestCheckResourceAttr(secNsTokenTfNode, "required_identifiers.0", "project_id"),
		resource.TestCheckResourceAttr(secNsTokenTfNode, "optional_identifiers.#", "1"),
		resource.TestCheckResourceAttr(secNsTokenTfNode, "optional_identifiers.0", "environment_id"))
}
