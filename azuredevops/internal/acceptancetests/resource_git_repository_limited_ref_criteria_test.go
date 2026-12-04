//go:build (all || resource_git_repository_limited_ref_criteria) && !exclude_resource_git_repository_limited_ref_criteria

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gitextras"
)

func gitLimitedRefAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// hclGitLimitedRefCriteria creates a repository in the shared fixture project and sets its ref
// visibility. exact and namespaces are HCL attribute lines (or empty to leave the attribute out).
func hclGitLimitedRefCriteria(repoName, exact, namespaces string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_limited_ref_criteria" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  %[3]s
  %[4]s
}
`, repoName, SharedFixtureProjectName, exact, namespaces)
}

// checkGitLimitedRefCriteriaLive compares the settings the API holds with the expected lists.
func checkGitLimitedRefCriteriaLive(tfNode string, wantExact, wantNamespaces []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := gitLimitedRefAccClient()
		if err != nil {
			return err
		}
		got, err := clients.GitExtrasClient.GetLimitedRefCriteria(clients.Ctx, gitextras.GetLimitedRefCriteriaArgs{
			Project:      converter.String(rs.Primary.Attributes["project_id"]),
			RepositoryID: converter.String(rs.Primary.Attributes["repository_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the limited ref criteria: %w", err)
		}
		if !gitLimitedRefSameStrings(got.RefExactMatches, wantExact) {
			return fmt.Errorf("the API holds ref_exact_matches %v, want %v", got.RefExactMatches, wantExact)
		}
		if !gitLimitedRefSameStrings(got.RefNamespaces, wantNamespaces) {
			return fmt.Errorf("the API holds ref_namespaces %v, want %v", got.RefNamespaces, wantNamespaces)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/git/repositories/%s/limitedRefCriteria?api-version=7.2-preview.1", orgURL, rs.Primary.Attributes["repository_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git-repository-limited-ref-criteria", url, got)
		return nil
	}
}

func gitLimitedRefSameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string{}, a...), append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// checkGitLimitedRefCriteriaDestroyed asserts the settings are gone: the repository no longer
// answers, or answers with both lists cleared.
func checkGitLimitedRefCriteriaDestroyed(s *terraform.State) error {
	clients, err := gitLimitedRefAccClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_repository_limited_ref_criteria" {
			continue
		}
		repositoryID := res.Primary.Attributes["repository_id"]
		if err := testutils.EventuallyGone(func() error {
			got, getErr := clients.GitExtrasClient.GetLimitedRefCriteria(clients.Ctx, gitextras.GetLimitedRefCriteriaArgs{
				RepositoryID: converter.String(repositoryID),
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return getErr
			}
			if len(got.RefExactMatches) > 0 || len(got.RefNamespaces) > 0 {
				return fmt.Errorf("repository %s still holds ref visibility settings: %v %v", repositoryID, got.RefExactMatches, got.RefNamespaces)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func gitLimitedRefImportID(useProjectName bool) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources["betterado_git_repository_limited_ref_criteria.test"]
		if !ok {
			return "", fmt.Errorf("resource not found in state")
		}
		if useProjectName {
			return SharedFixtureProjectName + "/" + rs.Primary.Attributes["repository_id"], nil
		}
		return rs.Primary.Attributes["repository_id"], nil
	}
}

func TestAccGitRepositoryLimitedRefCriteria_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tf := "betterado_git_repository_limited_ref_criteria.test"

	exactTwo := `ref_exact_matches = ["refs/heads/master", "refs/heads/release"]`
	exactOne := `ref_exact_matches = ["refs/heads/master"]`
	nsOne := `ref_namespaces = ["refs/heads/feature/"]`
	nsTwo := `ref_namespaces = ["refs/heads/feature/", "refs/tags/v/"]`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitLimitedRefCriteriaDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitLimitedRefCriteria(repoName, exactTwo, nsOne),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrSet(tf, "project_id"),
					resource.TestCheckResourceAttr(tf, "ref_exact_matches.#", "2"),
					resource.TestCheckTypeSetElemAttr(tf, "ref_exact_matches.*", "refs/heads/master"),
					resource.TestCheckTypeSetElemAttr(tf, "ref_exact_matches.*", "refs/heads/release"),
					resource.TestCheckResourceAttr(tf, "ref_namespaces.#", "1"),
					resource.TestCheckTypeSetElemAttr(tf, "ref_namespaces.*", "refs/heads/feature/"),
					checkGitLimitedRefCriteriaLive(tf, []string{"refs/heads/master", "refs/heads/release"}, []string{"refs/heads/feature/"}),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclGitLimitedRefCriteria(repoName, exactTwo, nsOne),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update both lists in place.
			{
				Config: hclGitLimitedRefCriteria(repoName, exactOne, nsTwo),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "ref_exact_matches.#", "1"),
					resource.TestCheckResourceAttr(tf, "ref_namespaces.#", "2"),
					resource.TestCheckTypeSetElemAttr(tf, "ref_namespaces.*", "refs/tags/v/"),
					checkGitLimitedRefCriteriaLive(tf, []string{"refs/heads/master"}, []string{"refs/heads/feature/", "refs/tags/v/"}),
				),
			},
			// Import by "<project>/<repository>" and by the bare repository ID.
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: gitLimitedRefImportID(true),
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: gitLimitedRefImportID(false),
			},
			// Dropping an attribute from the configuration clears that list.
			{
				Config: hclGitLimitedRefCriteria(repoName, "", nsTwo),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(tf, "ref_exact_matches.#"),
					resource.TestCheckResourceAttr(tf, "ref_namespaces.#", "2"),
					checkGitLimitedRefCriteriaLive(tf, nil, []string{"refs/heads/feature/", "refs/tags/v/"}),
				),
			},
		},
	})
}

// A namespace the service would store with another spelling is rejected before any request is made.
func TestAccGitRepositoryLimitedRefCriteria_namespaceWithoutTrailingSlash(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclGitLimitedRefCriteria(testutils.GenerateResourceName(), "", `ref_namespaces = ["refs/heads/feature"]`),
				ExpectError: regexp.MustCompile(`must\s+end\s+with`),
			},
		},
	})
}
