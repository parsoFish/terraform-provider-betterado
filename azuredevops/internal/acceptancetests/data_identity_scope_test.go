//go:build (all || data_identity_scope) && !exclude_data_identity_scope

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclIdentityScopeDataByName() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

data "betterado_identity_scope" "by_id" {
  id = data.betterado_project.project.id
}

data "betterado_identity_scope" "by_name" {
  name = data.betterado_project.project.name
}
`, SharedFixtureProjectName)
}

// TestAccIdentityScopeDataSource looks the shared fixture project's own scope
// up by ID and by name and asserts the two lookups agree and match the identity
// API. A lookup by ID accepts the project ID (the scope's local ID). Read-only.
func TestAccIdentityScopeDataSource(t *testing.T) {
	byID := "data.betterado_identity_scope.by_id"
	byName := "data.betterado_identity_scope.by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityScopeDataByName(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "name", SharedFixtureProjectName),
					resource.TestCheckResourceAttrPair(byID, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(byID, "scope_type", "teamProject"),
					resource.TestCheckResourceAttrSet(byID, "parent_id"),
					resource.TestCheckResourceAttrSet(byID, "local_scope_id"),
					resource.TestCheckResourceAttrSet(byID, "securing_host_id"),
					resource.TestCheckResourceAttrSet(byID, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(byID, "administrators"),
					resource.TestCheckResourceAttrSet(byID, "is_active"),
					resource.TestCheckResourceAttr(byID, "is_global", "false"),
					// A project's ID is the local ID of its scope; the scope's own ID
					// is the one a lookup by name returns.
					resource.TestCheckResourceAttrPair(byID, "local_scope_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(byName, "id"),
					resource.TestCheckResourceAttrPair(byName, "local_scope_id", byID, "local_scope_id"),
					resource.TestCheckResourceAttrPair(byName, "subject_descriptor", byID, "subject_descriptor"),
					checkIdentityScopeDataLive(byID),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityScopeDataByName(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIdentityScopeDataSource_notFound asserts a lookup of an unknown name
// fails with the service's message rather than returning an empty scope.
func TestAccIdentityScopeDataSource_notFound(t *testing.T) {
	missing := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_identity_scope" "missing" {
  name = "%s"
}
`, missing),
				ExpectError: regexp.MustCompile(`Identity scope not found`),
			},
		},
	})
}

func checkIdentityScopeDataLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		id, err := uuid.Parse(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("scope id %q is not a UUID: %w", rs.Primary.ID, err)
		}
		clients, err := identityScopeDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		scope, err := clients.IdentityClient.GetScopeById(context.Background(), identity.GetScopeByIdArgs{ScopeId: &id})
		if err != nil {
			return fmt.Errorf("reading scope %s: %w", id, err)
		}
		if scope.SubjectDescriptor == nil || *scope.SubjectDescriptor != rs.Primary.Attributes["subject_descriptor"] {
			return fmt.Errorf("scope %s subject descriptor %v differs from state %q", id, scope.SubjectDescriptor, rs.Primary.Attributes["subject_descriptor"])
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-identity-scope", identityScopeRESTURL(id.String()), scope)
		return nil
	}
}
