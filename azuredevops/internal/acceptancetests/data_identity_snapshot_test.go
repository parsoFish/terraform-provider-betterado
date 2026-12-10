//go:build (all || data_identity_snapshot) && !exclude_data_identity_snapshot

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// identitySnapshotAccFixture is the identity scope of the shared fixture
// project, looked up through the API: a project's identity scope is not its
// project ID.
type identitySnapshotAccFixture struct {
	projectID   string
	projectName string
	scope       *identity.IdentityScope
	clients     *client.AggregatedClient
}

func identitySnapshotAccResolve(t *testing.T) identitySnapshotAccFixture {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("identity snapshot: building the API client: %v", err)
	}
	name := SharedFixtureProjectName
	project, err := clients.CoreClient.GetProject(context.Background(), adocore.GetProjectArgs{ProjectId: &name})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("identity snapshot: looking up the shared fixture project: %v", err)
	}
	scope, err := clients.IdentityClient.GetScopeById(context.Background(), identity.GetScopeByIdArgs{ScopeId: project.Id})
	if err != nil || scope == nil || scope.Id == nil {
		t.Fatalf("identity snapshot: looking up the identity scope of project %s: %v", project.Id, err)
	}
	return identitySnapshotAccFixture{projectID: project.Id.String(), projectName: name, scope: scope, clients: clients}
}

// TestAccIdentitySnapshotDataSource_basic reads the snapshot of the shared
// fixture project's identity scope and checks it against the scope the API
// reports. The snapshot is the whole scope, and other tests add and remove
// groups in it at the same time, so group and membership counts are only
// checked for being non-empty and the default project groups for being present.
func TestAccIdentitySnapshotDataSource_basic(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("acceptance tests skipped unless env '" + resource.EnvTfAcc + "' set")
	}
	testutils.PreCheck(t, nil)
	fixture := identitySnapshotAccResolve(t)
	scopeID := fixture.scope.Id.String()
	node := "data.betterado_identity_snapshot.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentitySnapshotDataSource(scopeID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", scopeID),
					resource.TestCheckResourceAttr(node, "scope_id", scopeID),
					resource.TestCheckResourceAttr(node, "scopes.#", "1"),
					resource.TestCheckResourceAttr(node, "scopes.0.id", scopeID),
					resource.TestCheckResourceAttr(node, "scopes.0.name", fixture.projectName),
					resource.TestCheckResourceAttr(node, "scopes.0.scope_type", "teamProject"),
					resource.TestCheckResourceAttr(node, "scopes.0.local_scope_id", fixture.projectID),
					resource.TestCheckResourceAttr(node, "scopes.0.is_active", "true"),
					resource.TestCheckResourceAttrSet(node, "scopes.0.securing_host_id"),
					resource.TestCheckResourceAttrSet(node, "scopes.0.subject_descriptor"),
					testutils.TestCheckAttrGreaterThan(node, "groups.#", 0),
					testutils.TestCheckAttrGreaterThan(node, "identity_ids.#", 0),
					testutils.TestCheckAttrGreaterThan(node, "memberships.#", 0),
					resource.TestCheckResourceAttrSet(node, "groups.0.id"),
					resource.TestCheckResourceAttrSet(node, "groups.0.descriptor"),
					resource.TestCheckResourceAttrSet(node, "memberships.0.queried_id"),
					resource.TestCheckResourceAttrSet(node, "memberships.0.id"),
					identitySnapshotAccCheckMatchesAPI(node, fixture),
				),
			},
			// Idempotency: re-planning must produce no diff.
			{
				Config:             hclIdentitySnapshotDataSource(scopeID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// identitySnapshotAccCheckMatchesAPI checks the scope and the default project
// groups in state against the live API and records the scope as live evidence.
func identitySnapshotAccCheckMatchesAPI(node string, fixture identitySnapshotAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("data source %s not found in state", node)
		}
		attrs := rs.Primary.Attributes
		if got := attrs["scopes.0.administrators"]; fixture.scope.Administrators == nil || got != *fixture.scope.Administrators {
			return fmt.Errorf("scopes.0.administrators is %q in state, the scope API reports %v", got, fixture.scope.Administrators)
		}

		// The default project groups exist in every project; a snapshot without
		// them is not the snapshot of this scope.
		want := fmt.Sprintf("[%s]\\Project Administrators", fixture.projectName)
		found := false
		for key, value := range attrs {
			if strings.HasPrefix(key, "groups.") && strings.HasSuffix(key, ".name") && value == want {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("the snapshot holds no group named %q", want)
		}

		scopeID := fixture.scope.Id.String()
		snapshot, err := fixture.clients.IdentityClient.GetIdentitySnapshot(context.Background(),
			identity.GetIdentitySnapshotArgs{ScopeId: &scopeID})
		if err != nil || snapshot == nil {
			return fmt.Errorf("reading the snapshot of scope %s from the API: %v", scopeID, err)
		}
		if snapshot.Groups == nil || len(*snapshot.Groups) == 0 {
			return fmt.Errorf("the API reports no groups in scope %s", scopeID)
		}
		apiURL := fmt.Sprintf("https://vssps.dev.azure.com/_apis/IdentitySnapshot/%s?api-version=7.1-preview.1", scopeID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-identity-snapshot", apiURL, snapshot.Scopes)
		return nil
	}
}

func hclIdentitySnapshotDataSource(scopeID string) string {
	return fmt.Sprintf(`
data "betterado_identity_snapshot" "test" {
  scope_id = "%s"
}
`, scopeID)
}
