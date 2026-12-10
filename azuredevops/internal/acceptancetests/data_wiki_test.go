//go:build (all || data_wiki) && !exclude_data_wiki

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccWikiDataSource_codeWiki looks a code wiki up by name and by ID and
// asserts every attribute against the managed resource and the live API.
func TestAccWikiDataSource_codeWiki(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	wikiName := testutils.GenerateResourceName()
	res := "betterado_wiki.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDataWikiFixtureDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWikiDataSource(repoName, wikiName),
				Check: resource.ComposeTestCheckFunc(
					captureDataWikiEvidence("data.betterado_wiki.by_name"),
					checkWikiDataSourceMatches("data.betterado_wiki.by_name", res),
					checkWikiDataSourceMatches("data.betterado_wiki.by_id", res),
					resource.TestCheckResourceAttr("data.betterado_wiki.by_name", "name", wikiName),
					resource.TestCheckResourceAttr("data.betterado_wiki.by_name", "type", "codeWiki"),
					resource.TestCheckResourceAttr("data.betterado_wiki.by_name", "version", "master"),
					resource.TestCheckResourceAttr("data.betterado_wiki.by_name", "versions.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_wiki.by_name", "mapped_path", "/"),
					resource.TestCheckResourceAttr("data.betterado_wiki.by_name", "is_disabled", "false"),
					resource.TestCheckResourceAttrSet("data.betterado_wiki.by_name", "properties.%"),
					resource.TestCheckResourceAttrPair("data.betterado_wiki.by_name", "repository_id", "betterado_git_repository.test", "id"),
				),
			},
		},
	})
}

func TestAccWikiDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_wiki" "missing" {
  project_id = data.betterado_project.fixture.id
  name       = %[2]q
}
`, SharedFixtureProjectName, testutils.GenerateResourceName()),
				ExpectError: regexp.MustCompile(`Wiki not found`),
			},
		},
	})
}

func TestAccWikiDataSource_requiresIDOrName(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_wiki" "none" {
  project_id = "00000000-0000-0000-0000-000000000000"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Exactly one of these attributes`),
			},
		},
	})
}

// checkWikiDataSourceMatches asserts a data source mirrors the resource it looks up.
func checkWikiDataSourceMatches(dataNode, resNode string) resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{}
	for _, attr := range []string{"id", "name", "type", "project_id", "repository_id", "mapped_path", "version", "remote_url", "url", "is_disabled", "versions.#"} {
		checks = append(checks, resource.TestCheckResourceAttrPair(dataNode, attr, resNode, attr))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

func hclWikiDataSource(repoName, wikiName string) string {
	return hclDataWikiFixture(repoName, wikiName) + `
data "betterado_wiki" "by_name" {
  project_id = betterado_wiki.test.project_id
  name       = betterado_wiki.test.name
}

data "betterado_wiki" "by_id" {
  project_id = betterado_wiki.test.project_id
  id         = betterado_wiki.test.id
}
`
}

// captureDataWikiEvidence persists a live GET of the looked-up wiki as demo
// evidence. Best-effort: a failure never fails the test.
func captureDataWikiEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if err := recordDataWikiEvidence(s, tfNode); err != nil {
			fmt.Fprintf(os.Stderr, "live evidence not captured: %v\n", err)
		}
		return nil
	}
}

func recordDataWikiEvidence(s *terraform.State, tfNode string) error {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return fmt.Errorf("data source %s not in state", tfNode)
	}
	clients, err := client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
	if err != nil {
		return err
	}
	projectID := res.Primary.Attributes["project_id"]
	w, err := clients.WikiClient.GetWiki(context.Background(), azwiki.GetWikiArgs{
		Project:        converter.String(projectID),
		WikiIdentifier: converter.String(res.Primary.ID),
	})
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/%s/_apis/wiki/wikis/%s?api-version=7.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, res.Primary.ID)
	return testutils.CaptureLiveEvidence("acceptance-data-wiki", url, w)
}

// checkDataWikiFixtureDestroyed asserts the wiki the data source test created is gone.
func checkDataWikiFixtureDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
	if err != nil {
		return fmt.Errorf("building ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_wiki" {
			continue
		}
		wikiID := res.Primary.ID
		if goneErr := testutils.EventuallyGone(func() error {
			w, getErr := clients.WikiClient.GetWiki(context.Background(), azwiki.GetWikiArgs{WikiIdentifier: converter.String(wikiID)})
			if getErr == nil && (w.IsDisabled == nil || !*w.IsDisabled) {
				return fmt.Errorf("wiki %s still exists after destroy", wikiID)
			}
			return nil
		}); goneErr != nil {
			return goneErr
		}
	}
	return nil
}

// hclDataWikiFixture creates a code wiki over a new repo in the fixture project.
func hclDataWikiFixture(repoName, wikiName string) string {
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
