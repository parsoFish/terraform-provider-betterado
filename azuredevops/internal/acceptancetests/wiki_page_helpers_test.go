//go:build all || resource_wiki_page || data_wiki_page

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// getWikiPageDirectClient builds an AggregatedClient from AZDO env vars.
// Used by CheckDestroy because ProtoV6ProviderFactories does not wire the
// SDKv2 provider singleton's Meta.
func getWikiPageDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// checkWikiPageDestroyedByAttrs verifies, against the API, that every wiki page
// of the state is gone after destroy. A 404 (or a deleted wiki or project) is
// gone; any other error is reported.
func checkWikiPageDestroyedByAttrs(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_wiki_page" {
			continue
		}
		projectID := res.Primary.Attributes["project_id"]
		wikiID := res.Primary.Attributes["wiki_id"]
		path := res.Primary.Attributes["path"]

		clients, err := getWikiPageDirectClient()
		if err != nil {
			return fmt.Errorf("building the API client: %w", err)
		}
		_, err = clients.WikiClient.GetPage(clients.Ctx, azwiki.GetPageArgs{
			Project:        converter.String(projectID),
			WikiIdentifier: converter.String(wikiID),
			Path:           converter.String(path),
			IncludeContent: converter.Bool(false),
		})
		if err == nil {
			return fmt.Errorf("wiki page at path %q still exists after destroy", path)
		}
		if !utils.ResponseWasNotFound(err) {
			return fmt.Errorf("checking that wiki page %q is gone: %w", path, err)
		}
	}
	return nil
}

// projectWikiMu serialises the tests that create a project wiki in the shared
// fixture project, which allows only one.
var projectWikiMu sync.Mutex

// wikiPageImportID builds "<project_id>/<wiki_id>/<page_id>" from the state.
func wikiPageImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		a := res.Primary.Attributes
		return fmt.Sprintf("%s/%s/%s", a["project_id"], a["wiki_id"], res.Primary.ID), nil
	}
}

// getWikiPageFromAPI reads a page straight from the API. A non-empty branch is
// sent as the version descriptor.
func getWikiPageFromAPI(s *terraform.State, tfNode, path, branch string) (*azwiki.WikiPageResponse, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := getWikiPageDirectClient()
	if err != nil {
		return nil, err
	}
	args := azwiki.GetPageArgs{
		Project:        converter.String(res.Primary.Attributes["project_id"]),
		WikiIdentifier: converter.String(res.Primary.Attributes["wiki_id"]),
		Path:           converter.String(path),
		IncludeContent: converter.Bool(true),
	}
	if branch != "" {
		vt := git.GitVersionTypeValues.Branch
		args.VersionDescriptor = &git.GitVersionDescriptor{VersionType: &vt, Version: converter.String(branch)}
	}
	return clients.WikiClient.GetPage(clients.Ctx, args)
}

// checkWikiPageContentInAPI asserts the page content as the API returns it.
func checkWikiPageContentInAPI(tfNode, path, branch, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := getWikiPageFromAPI(s, tfNode, path, branch)
		if err != nil {
			return fmt.Errorf("reading %q from the API: %w", path, err)
		}
		if got.Page == nil || got.Page.Content == nil || *got.Page.Content != want {
			return fmt.Errorf("API content of %q is not %q", path, want)
		}
		return nil
	}
}

// checkWikiPageAbsentInAPI asserts the page is not found at path on the branch.
func checkWikiPageAbsentInAPI(tfNode, path, branch string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, err := getWikiPageFromAPI(s, tfNode, path, branch)
		if err == nil {
			return fmt.Errorf("page %q (branch %q) exists but must not", path, branch)
		}
		if !utils.ResponseWasNotFound(err) {
			return fmt.Errorf("checking that %q is absent: %w", path, err)
		}
		return nil
	}
}

// checkWikiPageOrderInAPI asserts the sibling order the API reports for a page.
func checkWikiPageOrderInAPI(tfNode, path, branch string, want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := getWikiPageFromAPI(s, tfNode, path, branch)
		if err != nil {
			return fmt.Errorf("reading %q from the API: %w", path, err)
		}
		if got.Page == nil || got.Page.Order == nil || *got.Page.Order != want {
			return fmt.Errorf("API order of %q is not %d", path, want)
		}
		return nil
	}
}

// checkWikiPageCommitComment asserts that the backing repository has a commit
// whose message contains the comment sent with the page operation.
func checkWikiPageCommitComment(repoNode, pageNode, branch, comment string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		repo, ok := s.RootModule().Resources[repoNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", repoNode)
		}
		page, ok := s.RootModule().Resources[pageNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", pageNode)
		}
		clients, err := getWikiPageDirectClient()
		if err != nil {
			return err
		}
		vt := git.GitVersionTypeValues.Branch
		criteria := &git.GitQueryCommitsCriteria{}
		if branch != "" {
			criteria.ItemVersion = &git.GitVersionDescriptor{VersionType: &vt, Version: converter.String(branch)}
		}
		commits, err := clients.GitReposClient.GetCommits(clients.Ctx, git.GetCommitsArgs{
			RepositoryId:   converter.String(repo.Primary.ID),
			Project:        converter.String(page.Primary.Attributes["project_id"]),
			SearchCriteria: criteria,
			Top:            converter.Int(50),
		})
		if err != nil {
			return fmt.Errorf("listing commits: %w", err)
		}
		if commits != nil {
			for _, c := range *commits {
				if c.Comment != nil && strings.Contains(*c.Comment, comment) {
					return nil
				}
			}
		}
		return fmt.Errorf("no commit with comment %q in repository %s", comment, repo.Primary.ID)
	}
}

// hclWikiPageCodeWiki returns the HCL of a code wiki backed by a new git
// repository in the standing fixture project, followed by pages. With a branch
// the wiki is published from that new branch instead of master.
// Uses codeWiki (not projectWiki) so parallel runs do not collide on the
// one-project-wiki-per-project limit.
func hclWikiPageCodeWiki(name, branch, pages string) string {
	wikiVersion := `"master"`
	branchResource := ""
	if branch != "" {
		wikiVersion = "betterado_git_repository_branch.wiki_branch.name"
		branchResource = fmt.Sprintf(`
resource "betterado_git_repository_branch" "wiki_branch" {
  repository_id = betterado_git_repository.wiki_repo.id
  name          = %q
  ref_branch    = "master"
}
`, branch)
	}
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_git_repository" "wiki_repo" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}
%[4]s
resource "betterado_wiki" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.wiki_repo.id
  name          = %[1]q
  version       = %[5]s
  type          = "codeWiki"
  mapped_path   = "/"
}
%[3]s`, name, SharedFixtureProjectName, pages, branchResource, wikiVersion)
}

// hclWikiPageMaster is a page on the master branch of the code wiki.
func hclWikiPageMaster(resName, path, content, extra string) string {
	return fmt.Sprintf(`
resource "betterado_wiki_page" %q {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  path       = %q
  content    = %q
  version    = "master"
%s}
`, resName, path, content, extra)
}
