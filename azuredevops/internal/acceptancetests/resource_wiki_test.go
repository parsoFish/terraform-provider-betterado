//go:build (all || resource_wiki) && !exclude_resource_wiki

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// getWikiDirectClient builds an AggregatedClient from AZDO env vars.
// Used by CheckDestroy because ProtoV6ProviderFactories does not wire the
// SDKv2 provider singleton's Meta.
func getWikiDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// TestAccWikiResource_projectWiki verifies creating a project wiki resource
// against the standing fixture project (betterado-standing-demo), which avoids
// hitting the org's 1000-project cap. The fixture project has no project wiki
// (a project allows only one), so the test creates a uniquely-named one and
// destroys it after the test.
func TestAccWikiResource_projectWiki(t *testing.T) {
	wikiName := testutils.GenerateResourceName()
	tf := "betterado_wiki.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { lockProjectWiki(t); testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclWikiProjectWiki(wikiName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "project_id"),
					resource.TestCheckResourceAttr(tf, "name", wikiName),
					resource.TestCheckResourceAttr(tf, "type", "projectWiki"),
					resource.TestCheckResourceAttr(tf, "is_disabled", "false"),
					resource.TestCheckResourceAttrSet(tf, "properties.%"),
					resource.TestCheckResourceAttrSet(tf, "remote_url"),
					captureWikiEvidence(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclWikiProjectWiki(wikiName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by wiki ID.
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// A project allows one project wiki: a second one fails with a clear
			// error and must not take over (rename, and later delete) the first.
			{
				Config:      hclWikiTwoProjectWikis(wikiName, testutils.GenerateResourceName()),
				ExpectError: regexp.MustCompile(`Project wiki already exists`),
			},
			{
				Config: hclWikiProjectWiki(wikiName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", wikiName),
					checkWikiNameLive(tf, wikiName),
				),
			},
		},
	})
}

// TestAccWikiResource_codeWiki verifies creating a code wiki resource in the
// standing fixture project using a new repo created within it, renaming it in
// place, and importing it by wiki ID and by "<project>/<name>".
func TestAccWikiResource_codeWiki(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	wikiName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	tf := "betterado_wiki.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclWikiCodeWiki(repoName, wikiName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "project_id"),
					resource.TestCheckResourceAttr(tf, "type", "codeWiki"),
					resource.TestCheckResourceAttr(tf, "name", wikiName),
					resource.TestCheckResourceAttrPair(tf, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(tf, "version", "master"),
					resource.TestCheckResourceAttr(tf, "versions.#", "1"),
					resource.TestCheckResourceAttr(tf, "versions.0", "master"),
					resource.TestCheckResourceAttr(tf, "mapped_path", "/"),
					resource.TestCheckResourceAttr(tf, "is_disabled", "false"),
					resource.TestCheckResourceAttrSet(tf, "properties.%"),
					captureWikiEvidence(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclWikiCodeWiki(repoName, wikiName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by wiki ID.
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Import by "<project name>/<wiki name>".
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[tf]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tf)
					}
					return SharedFixtureProjectName + "/" + rs.Primary.Attributes["name"], nil
				},
			},
			// In-place rename: same wiki ID, new name.
			{
				Config: hclWikiCodeWiki(repoName, renamed),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", renamed),
					checkWikiNameLive(tf, renamed),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config:             hclWikiCodeWiki(repoName, renamed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWikiResource_codeWikiVersions publishes several branches, then
// shrinks and grows the published list through both version and versions.
func TestAccWikiResource_codeWikiVersions(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	wikiName := testutils.GenerateResourceName()
	branch := "wiki-" + strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-")
	tf := "betterado_wiki.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiDestroyedFramework,
		Steps: []resource.TestStep{
			// Create publishes two branches (create takes one, update adds the other).
			{
				Config: hclWikiCodeWikiVersions(repoName, wikiName, branch, `versions = ["master", betterado_git_repository_branch.dev.name]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "version", "master"),
					resource.TestCheckResourceAttr(tf, "versions.#", "2"),
					resource.TestCheckResourceAttr(tf, "versions.0", "master"),
					resource.TestCheckResourceAttr(tf, "versions.1", branch),
					checkWikiVersionsLive(tf, "master", branch),
				),
			},
			{
				Config:             hclWikiCodeWikiVersions(repoName, wikiName, branch, `versions = ["master", betterado_git_repository_branch.dev.name]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Shrink to a single branch through version (a changed version is sent on update).
			{
				Config: hclWikiCodeWikiVersions(repoName, wikiName, branch, `version = betterado_git_repository_branch.dev.name`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "version", branch),
					resource.TestCheckResourceAttr(tf, "versions.#", "1"),
					checkWikiVersionsLive(tf, branch),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
			},
			// Grow again through versions.
			{
				Config: hclWikiCodeWikiVersions(repoName, wikiName, branch, `versions = [betterado_git_repository_branch.dev.name, "master"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "version", branch),
					resource.TestCheckResourceAttr(tf, "versions.#", "2"),
					checkWikiVersionsLive(tf, branch, "master"),
				),
			},
			{
				Config:             hclWikiCodeWikiVersions(repoName, wikiName, branch, `versions = [betterado_git_repository_branch.dev.name, "master"]`),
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

// TestAccWikiResource_codeWikiForceNew proves that mapped_path and
// repository_id, which the update API cannot change, replace the wiki.
func TestAccWikiResource_codeWikiForceNew(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	otherRepoName := testutils.GenerateResourceName()
	wikiName := testutils.GenerateResourceName()
	tf := "betterado_wiki.test"

	replaced := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionDestroyBeforeCreate)},
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclWikiCodeWikiForceNew(repoName, otherRepoName, wikiName, "test", "/"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(tf, "mapped_path", "/"),
				),
			},
			// mapped_path cannot be updated: the wiki is replaced.
			{
				Config:           hclWikiCodeWikiForceNew(repoName, otherRepoName, wikiName, "test", "/docs"),
				ConfigPlanChecks: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "mapped_path", "/docs"),
				),
			},
			{
				Config:             hclWikiCodeWikiForceNew(repoName, otherRepoName, wikiName, "test", "/docs"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// repository_id cannot be updated: the wiki is replaced.
			{
				Config:           hclWikiCodeWikiForceNew(repoName, otherRepoName, wikiName, "other", "/docs"),
				ConfigPlanChecks: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "repository_id", "betterado_git_repository.other", "id"),
				),
			},
		},
	})
}

// TestAccWikiResource_validation covers the plan-time validators: nothing is
// created because every step fails before apply.
func TestAccWikiResource_validation(t *testing.T) {
	const zeroUUID = "00000000-0000-0000-0000-000000000000"
	cfg := func(body string) string {
		return fmt.Sprintf("resource \"betterado_wiki\" \"test\" {\n%s\n}\n", body)
	}

	cases := []struct {
		name   string
		body   string
		expect string
	}{
		{"invalid project_id", `
  project_id = "not-a-uuid"
  name       = "w"
  type       = "projectWiki"`, `UUID`},
		{"invalid repository_id", fmt.Sprintf(`
  project_id    = %[1]q
  repository_id = "not-a-uuid"
  name          = "w"
  type          = "codeWiki"
  version       = "master"
  mapped_path   = "/"`, zeroUUID), `UUID`},
		{"empty name", fmt.Sprintf(`
  project_id = %[1]q
  name       = ""
  type       = "projectWiki"`, zeroUUID), `Invalid Attribute Value Match`},
		{"codeWiki without repository_id", fmt.Sprintf(`
  project_id  = %[1]q
  name        = "w"
  type        = "codeWiki"
  version     = "master"
  mapped_path = "/"`, zeroUUID), `Missing repository_id`},
		{"codeWiki without mapped_path", fmt.Sprintf(`
  project_id    = %[1]q
  repository_id = %[1]q
  name          = "w"
  type          = "codeWiki"
  version       = "master"`, zeroUUID), `Missing mapped_path`},
		{"codeWiki without version", fmt.Sprintf(`
  project_id    = %[1]q
  repository_id = %[1]q
  name          = "w"
  type          = "codeWiki"
  mapped_path   = "/"`, zeroUUID), `Missing version`},
		{"projectWiki with code wiki attributes", fmt.Sprintf(`
  project_id  = %[1]q
  name        = "w"
  type        = "projectWiki"
  mapped_path = "/"`, zeroUUID), `Attribute not allowed`},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      cfg(c.body),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(c.expect),
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

// checkWikiDestroyed is the SDKv2-compatible CheckDestroy used by resource_wiki_page_test.go,
// which still runs with Providers: testutils.GetProviders(). It uses the provider singleton's
// Meta() rather than building a direct client, so it works in the non-muxed test cases.
func checkWikiDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			clients := testutils.GetProvider().Meta().(*client.AggregatedClient)
			_, err := clients.WikiClient.GetWiki(clients.Ctx, azwiki.GetWikiArgs{WikiIdentifier: converter.String(res.Primary.ID)})
			if err == nil {
				return fmt.Errorf("found wiki that should have been deleted")
			}
		}
		return nil
	}
}

func checkWikiDestroyedFramework(s *terraform.State) error {
	clients, err := getWikiDirectClient()
	if err != nil {
		return fmt.Errorf("checkWikiDestroyedFramework: failed to build ADO client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_wiki" {
			continue
		}

		// ADO wiki deletion (especially for projectWiki via repo deletion) can be
		// eventually consistent: GetWiki may still return the wiki for a few seconds
		// after the backing repository has been removed. Retry for up to 30 s.
		// Also treat a disabled wiki (IsDisabled=true) as effectively deleted — ADO
		// sometimes marks wikis as disabled when the backing repository is soft-deleted
		// rather than returning 404 immediately.
		wikiID := res.Primary.ID
		gone := false
		for attempt := 0; attempt < 7; attempt++ {
			if attempt > 0 {
				time.Sleep(5 * time.Second)
			}
			w, getErr := clients.WikiClient.GetWiki(clients.Ctx, azwiki.GetWikiArgs{WikiIdentifier: converter.String(wikiID)})
			if getErr != nil {
				// Any error (expected: 404 Not Found) means the wiki is no longer accessible.
				gone = true
				break
			}
			if w != nil && w.IsDisabled != nil && *w.IsDisabled {
				// Wiki's backing repo was deleted; ADO marks it disabled instead of 404.
				gone = true
				break
			}
		}
		if !gone {
			return fmt.Errorf("found wiki %s that should have been deleted", wikiID)
		}
	}
	return nil
}

// captureWikiEvidence performs a real live API GET of the created wiki and
// persists the response as forge demo live-evidence. Best-effort: a failure
// never fails the test.
func captureWikiEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		wikiID := res.Primary.ID
		clients, err := getWikiDirectClient()
		if err != nil {
			return nil
		}
		wikiResp, err := clients.WikiClient.GetWiki(clients.Ctx, azwiki.GetWikiArgs{WikiIdentifier: converter.String(wikiID)})
		if err != nil || wikiResp == nil {
			return nil
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		projectID := res.Primary.Attributes["project_id"]
		url := fmt.Sprintf("%s/%s/_apis/wiki/wikis/%s?api-version=7.1", orgURL, projectID, wikiID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-wiki", url, wikiResp)
		return nil
	}
}

// wikiLive reads the wiki behind a resource node straight from the API.
func wikiLive(s *terraform.State, tfNode string) (*azwiki.WikiV2, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := getWikiDirectClient()
	if err != nil {
		return nil, err
	}
	return clients.WikiClient.GetWiki(clients.Ctx, azwiki.GetWikiArgs{
		Project:        converter.String(res.Primary.Attributes["project_id"]),
		WikiIdentifier: converter.String(res.Primary.ID),
	})
}

// checkWikiNameLive asserts the live wiki carries the expected name.
func checkWikiNameLive(tfNode, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		w, err := wikiLive(s, tfNode)
		if err != nil {
			return err
		}
		if w.Name == nil || *w.Name != want {
			return fmt.Errorf("live wiki name = %q, want %q", converter.ToString(w.Name, ""), want)
		}
		return nil
	}
}

// checkWikiVersionsLive asserts the live wiki publishes exactly these branches.
func checkWikiVersionsLive(tfNode string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		w, err := wikiLive(s, tfNode)
		if err != nil {
			return err
		}
		var got []string
		if w.Versions != nil {
			for _, v := range *w.Versions {
				if v.Version != nil {
					got = append(got, *v.Version)
				}
			}
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			return fmt.Errorf("live wiki versions = %v, want %v", got, want)
		}
		return nil
	}
}

// hclWikiProjectWiki creates a project wiki in the standing fixture project.
// Uses SharedFixtureProjectName to avoid the 1000-project org cap.
func hclWikiProjectWiki(wikiName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_wiki" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  type       = "projectWiki"
}
`, wikiName, SharedFixtureProjectName)
}

// hclWikiCodeWiki creates a code wiki backed by a new git repo in the standing
// fixture project.
func hclWikiCodeWiki(repoName, wikiName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_wiki" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  name          = %[2]q
  version       = "master"
  type          = "codeWiki"
  mapped_path   = "/"
}
`, repoName, wikiName, SharedFixtureProjectName)
}

// hclWikiTwoProjectWikis asks for a second project wiki next to the first;
// the API allows one per project, so the second must fail without adopting
// the first.
func hclWikiTwoProjectWikis(first, second string) string {
	return hclWikiProjectWiki(first) + fmt.Sprintf(`
resource "betterado_wiki" "second" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  type       = "projectWiki"
  depends_on = [betterado_wiki.test]
}
`, second)
}

// hclWikiCodeWikiVersions creates a code wiki over a repo with a second branch.
// publish is the version or versions line of the wiki.
func hclWikiCodeWikiVersions(repoName, wikiName, branch, publish string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[5]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_branch" "dev" {
  repository_id = betterado_git_repository.test.id
  name          = %[3]q
  ref_branch    = "master"
}

resource "betterado_wiki" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  name          = %[2]q
  type          = "codeWiki"
  mapped_path   = "/"
  %[4]s
}
`, repoName, wikiName, branch, publish, SharedFixtureProjectName)
}

// hclWikiCodeWikiForceNew creates two repos and a code wiki over the one named
// by repoKey ("test" or "other") with the given mapped path.
func hclWikiCodeWikiForceNew(repoName, otherRepoName, wikiName, repoKey, mappedPath string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[6]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository" "other" {
  project_id = data.betterado_project.fixture.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "test" {
  repository_id = betterado_git_repository.test.id
  file          = "docs/README.md"
  content       = "docs"
}

resource "betterado_git_repository_file" "other" {
  repository_id = betterado_git_repository.other.id
  file          = "docs/README.md"
  content       = "docs"
}

resource "betterado_wiki" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.%[4]s.id
  name          = %[3]q
  version       = "master"
  type          = "codeWiki"
  mapped_path   = %[5]q
  depends_on = [
    betterado_git_repository_file.test,
    betterado_git_repository_file.other,
  ]
}
`, repoName, otherRepoName, wikiName, repoKey, mappedPath, SharedFixtureProjectName)
}
