//go:build all || resource_wiki_page || data_wiki_page

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// getWikiPageDirectClient builds an AggregatedClient from AZDO env vars.
// Used by CheckDestroy: the provider the test harness starts runs in another process.
func getWikiPageDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// checkWikiPageDestroyedByAttrs verifies, against the API, that every wiki page
// of the state is gone after destroy. A 404 (or a deleted wiki, project or
// branch) is gone; any other error is reported.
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
		_, err = clients.WikiClient.GetPage(context.Background(), azwiki.GetPageArgs{
			Project:        converter.String(projectID),
			WikiIdentifier: converter.String(wikiID),
			Path:           converter.String(path),
			IncludeContent: converter.Bool(false),
		})
		if err == nil {
			return fmt.Errorf("wiki page at path %q still exists after destroy", path)
		}
		// TF401175: the branch the page lived on no longer exists (the branch
		// resource is destroyed with the wiki), so the page cannot exist either.
		if !utils.ResponseWasNotFound(err) && !strings.Contains(err.Error(), "TF401175") {
			return fmt.Errorf("checking that wiki page %q is gone: %w", path, err)
		}
	}
	return nil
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
	return clients.WikiClient.GetPage(context.Background(), args)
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
