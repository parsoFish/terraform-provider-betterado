//go:build all

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/core"
)

// TestAccProjectFeatures_roundtrip exercises the full lifecycle of
// betterado_project_features on the framework provider:
//
//	apply (disable features) → read-back → idempotency re-plan → update (re-enable) → import → destroy
//
// It uses GetProviderFactories so both betterado_project (framework) and
// betterado_project_features (framework) are available in the same test.
//
// The test resolves the standing-demo fixture project (betterado-standing-demo) so
// no new project is created — the org is at the 1000-project limit. The project UUID
// is injected directly into HCL.
//
// NOTE: testplans is intentionally excluded from this test because it requires a
// Basic+TestPlans or Visual Studio subscription — the ADO API returns HTTP 200 but
// silently leaves the state unchanged when the license is absent. artifacts and
// boards are license-free and reliably toggle on any project type.
func TestAccProjectFeatures_roundtrip(t *testing.T) {
	// Use the standing-demo fixture project so we always run against a controlled
	// project with known feature configuration. Falls back to AZDO_TEST_EXISTING_PROJECT
	// if set (for local dev overrides).
	testutils.PreCheck(t, nil)
	projectID := resolveStandingDemoProjectID(t)
	projectFeaturesAccRequireRestorable(t, projectID)

	tfNode := "betterado_project_features.test"

	// Serial, not parallel: the data source test toggles the same project's features.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             projectFeaturesAccCheckRestored(projectID),
		Steps: []resource.TestStep{
			// Step 1: disable artifacts and boards (license-free features).
			{
				Config: hclProjectFeatureBasic(projectID, "disabled", "disabled"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", projectID),
					resource.TestCheckResourceAttr(tfNode, "features.%", "2"),
					resource.TestCheckResourceAttr(tfNode, "features.artifacts", "disabled"),
					resource.TestCheckResourceAttr(tfNode, "features.boards", "disabled"),
					projectFeaturesAccCheckAPI(tfNode, map[string]string{"artifacts": "disabled", "boards": "disabled"}),
					captureProjectFeaturesEvidence(tfNode),
				),
			},
			// Step 2: idempotency, the same config plans no change.
			{
				Config:             hclProjectFeatureBasic(projectID, "disabled", "disabled"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: re-enable artifacts, keep boards disabled.
			{
				Config: hclProjectFeatureBasic(projectID, "enabled", "disabled"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "features.artifacts", "enabled"),
					resource.TestCheckResourceAttr(tfNode, "features.boards", "disabled"),
					projectFeaturesAccCheckAPI(tfNode, map[string]string{"artifacts": "enabled", "boards": "disabled"}),
				),
				ExpectNonEmptyPlan: false,
			},
			// Step 4: import by project id. Import reads every feature the service
			// reports, while the config manages two, so the features the config
			// does not declare are left out of the comparison.
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"features.%", "features.repositories", "features.pipelines", "features.testplans"},
			},
		},
	})
}

// projectFeaturesAccClientsE builds an API client from the environment the live wrapper provides.
func projectFeaturesAccClientsE() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

func projectFeaturesAccClients(t testing.TB) *client.AggregatedClient {
	t.Helper()
	clients, err := projectFeaturesAccClientsE()
	if err != nil {
		t.Fatalf("GetAzdoClient: %v", err)
	}
	return clients
}

// projectFeaturesAccRequireRestorable skips the test unless boards and artifacts
// are enabled on the project: the resource restores them to "enabled" on destroy,
// so any other prior value could not be put back.
func projectFeaturesAccRequireRestorable(t *testing.T, projectID string) {
	t.Helper()
	states, err := core.GetProjectFeatureStatesForEvidence(projectFeaturesAccClients(t), projectID)
	if err != nil {
		t.Fatalf("reading the prior feature states: %v", err)
	}
	for _, name := range []core.ProjectFeatureType{core.ProjectFeatureTypeValues.Boards, core.ProjectFeatureTypeValues.Artifacts} {
		if string(states[name]) != "enabled" {
			t.Skipf("feature %q is %q on the fixture project; destroy restores it to enabled, so the prior value cannot be restored", name, states[name])
		}
	}
}

// projectFeaturesAccCheckAPI asserts the live API reports the wanted states.
func projectFeaturesAccCheckAPI(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		return projectFeaturesAccExpectStates(rs.Primary.ID, want)
	}
}

func projectFeaturesAccExpectStates(projectID string, want map[string]string) error {
	clients, err := projectFeaturesAccClientsE()
	if err != nil {
		return err
	}
	states, err := core.GetProjectFeatureStatesForEvidence(clients, projectID)
	if err != nil {
		return err
	}
	for name, state := range want {
		if got := string(states[core.ProjectFeatureType(name)]); got != state {
			return fmt.Errorf("feature %q is %q in Azure DevOps, expected %q", name, got, state)
		}
	}
	return nil
}

// projectFeaturesAccCheckRestored is the CheckDestroy: destroying the resource
// puts the managed features back to enabled.
func projectFeaturesAccCheckRestored(projectID string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			return projectFeaturesAccExpectStates(projectID, map[string]string{"artifacts": "enabled", "boards": "enabled"})
		})
	}
}

// captureProjectFeaturesEvidence reads back the feature states via the ADO REST
// API and records live evidence for the forge demo pipeline. Best-effort: never
// fails the test check.
func captureProjectFeaturesEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		projectID := rs.Primary.ID

		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
		if orgURL == "" || pat == "" {
			return nil // not in a live environment — skip evidence capture
		}

		// Build client. Best-effort: ignore errors so evidence capture never
		// fails an assertion.
		clients, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(pat), orgURL)
		if err == nil {
			states, sErr := core.GetProjectFeatureStatesForEvidence(clients, projectID)
			if sErr == nil {
				apiURL := fmt.Sprintf(
					"%s/_apis/FeatureManagement/FeatureStatesForScope/host/project/%s?api-version=7.1",
					orgURL, projectID,
				)
				_ = testutils.CaptureLiveEvidence("acceptance-resource-project_features", apiURL, states)
			}
		}

		return nil
	}
}

// resolveStandingDemoProjectID returns the UUID of the betterado-standing-demo
// fixture project. It honours AZDO_TEST_EXISTING_PROJECT for local dev overrides
// but always defaults to SharedFixtureProjectName (betterado-standing-demo) to
// guarantee a controlled project with known feature subscriptions — avoiding the
// "Provider produced inconsistent result after apply" error that occurs when the
// ADO API silently ignores license-restricted feature-set requests on arbitrary
// projects. Fails loudly if the fixture project is not found.
func resolveStandingDemoProjectID(t *testing.T) string {
	t.Helper()

	if name := os.Getenv("AZDO_TEST_EXISTING_PROJECT"); name != "" {
		// Caller override: look up the specified project and return its UUID.
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
		clients, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(pat), orgURL)
		if err != nil {
			t.Fatalf("resolveStandingDemoProjectID: GetAzdoClient: %v", err)
		}
		p, err := clients.CoreClient.GetProject(clients.Ctx, adocore.GetProjectArgs{
			ProjectId: &name,
		})
		if err != nil || p == nil || p.Id == nil {
			t.Fatalf("resolveStandingDemoProjectID: project %q not found: %v", name, err)
		}
		t.Logf("resolveStandingDemoProjectID: using override project %q (%s)", *p.Name, p.Id)
		return p.Id.String()
	}

	// Default: use the standing-demo shared fixture.
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	clients, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(pat), orgURL)
	if err != nil {
		t.Fatalf("resolveStandingDemoProjectID: GetAzdoClient: %v", err)
	}
	name := SharedFixtureProjectName
	p, err := clients.CoreClient.GetProject(clients.Ctx, adocore.GetProjectArgs{
		ProjectId: &name,
	})
	if err != nil || p == nil || p.Id == nil {
		t.Fatalf("resolveStandingDemoProjectID: fixture project %q not found (%v). "+
			"Restore it from the ADO recycle bin or set AZDO_TEST_EXISTING_PROJECT.",
			name, err)
	}
	t.Logf("resolveStandingDemoProjectID: using standing-demo project %q (%s)", *p.Name, p.Id)
	return p.Id.String()
}

// hclProjectFeatureBasic returns Terraform HCL that manages two license-free
// features (artifacts, boards) on an existing project identified by its UUID.
// testplans is intentionally excluded because it requires a paid license and
// the ADO API silently ignores enable requests when that license is absent,
// which would produce a "Provider produced inconsistent result after apply" error.
//
// artifactState is applied to "artifacts"; boardState is applied to "boards".
func hclProjectFeatureBasic(projectID, artifactState, boardState string) string {
	return fmt.Sprintf(`
resource "betterado_project_features" "test" {
  project_id = %[1]q
  features = {
    "artifacts" = %[2]q
    "boards"    = %[3]q
  }
}`, projectID, artifactState, boardState)
}
