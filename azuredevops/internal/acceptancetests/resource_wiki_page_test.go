//go:build (all || resource_wiki_page) && !exclude_resource_wiki_page

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// captureWikiPageEvidence performs a real live API GET of the wiki page and
// persists the response as forge demo live-evidence. Best-effort: failure
// never fails the test.
func captureWikiPageEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		pageID := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		wikiID := res.Primary.Attributes["wiki_id"]

		clients, err := getWikiPageDirectClient()
		if err != nil {
			return nil
		}

		id, err := strconv.Atoi(pageID)
		if err != nil {
			return nil
		}
		pageResp, err := clients.WikiClient.GetPageById(clients.Ctx, azwiki.GetPageByIdArgs{
			Project:        converter.String(projectID),
			WikiIdentifier: converter.String(wikiID),
			Id:             &id,
			IncludeContent: converter.Bool(true),
		})
		if err != nil || pageResp == nil {
			return nil
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/wiki/wikis/%s/pages/%s?includeContent=true&api-version=7.1",
			orgURL, projectID, wikiID, pageID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-wiki-page", url, pageResp)
		return nil
	}
}

// TestAccWikiPageResource_basic verifies creating, reading and importing a wiki
// page, and that every computed attribute is populated.
// Uses the standing fixture project (SharedFixtureProjectName) to avoid the
// org's 1000-project cap.
func TestAccWikiPageResource_basic(t *testing.T) {
	wikiName := testutils.GenerateResourceName()
	tf := "betterado_wiki_page.test"
	cfg := hclWikiPageCodeWiki(wikiName, "", hclWikiPageMaster("test", "/page-path", "content", ""))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiPageDestroyedByAttrs,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "project_id"),
					resource.TestCheckResourceAttrSet(tf, "wiki_id"),
					resource.TestCheckResourceAttr(tf, "path", "/page-path"),
					resource.TestCheckResourceAttr(tf, "content", "content"),
					resource.TestCheckResourceAttr(tf, "version", "master"),
					resource.TestCheckResourceAttrSet(tf, "etag"),
					resource.TestCheckResourceAttrSet(tf, "order"),
					resource.TestCheckResourceAttr(tf, "git_item_path", "/page%2Dpath.md"),
					resource.TestCheckResourceAttr(tf, "is_parent_page", "false"),
					resource.TestCheckResourceAttr(tf, "is_non_conformant", "false"),
					resource.TestCheckResourceAttrSet(tf, "remote_url"),
					checkWikiPageContentInAPI(tf, "/page-path", "master", "content"),
					captureWikiPageEvidence(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import "<project_id>/<wiki_id>/<page_id>".
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateIdFunc:       wikiPageImportID(tf),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"comment"},
			},
		},
	})
}

// TestAccWikiPageResource_update verifies that updating a wiki page's content
// succeeds, that the comment is recorded as the commit message, and that the
// updated value is reflected in state.
func TestAccWikiPageResource_update(t *testing.T) {
	wikiName := testutils.GenerateResourceName()
	tf := "betterado_wiki_page.test"
	comment := "acc-comment-" + wikiName
	create := hclWikiPageCodeWiki(wikiName, "", hclWikiPageMaster("test", "/page-path", "content", ""))
	update := hclWikiPageCodeWiki(wikiName, "", hclWikiPageMaster("test", "/page-path", "contentupdate",
		fmt.Sprintf("  comment    = %q\n", comment)))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiPageDestroyedByAttrs,
		Steps: []resource.TestStep{
			{
				Config: create,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "path", "/page-path"),
					resource.TestCheckResourceAttr(tf, "content", "content"),
					resource.TestCheckNoResourceAttr(tf, "comment"),
				),
			},
			{
				Config: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "path", "/page-path"),
					resource.TestCheckResourceAttr(tf, "content", "contentupdate"),
					resource.TestCheckResourceAttr(tf, "comment", comment),
					checkWikiPageContentInAPI(tf, "/page-path", "master", "contentupdate"),
					checkWikiPageCommitComment("betterado_git_repository.wiki_repo", tf, "", comment),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             update,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWikiPageResource_moveAndOrder verifies that changing path moves the
// page in place (the page id is kept) and that order repositions a page among
// its siblings.
func TestAccWikiPageResource_moveAndOrder(t *testing.T) {
	wikiName := testutils.GenerateResourceName()
	a, b := "betterado_wiki_page.a", "betterado_wiki_page.b"
	pageB := func(order string) string {
		return hclWikiPageMaster("b", "/move-b", "b", order+"  depends_on = [betterado_wiki_page.a]\n")
	}
	create := hclWikiPageCodeWiki(wikiName, "", hclWikiPageMaster("a", "/move-a", "a", "")+pageB(""))
	renamed := hclWikiPageCodeWiki(wikiName, "", hclWikiPageMaster("a", "/move-a-renamed", "a", "")+pageB(""))
	reordered := hclWikiPageCodeWiki(wikiName, "", hclWikiPageMaster("a", "/move-a-renamed", "a", "")+pageB("  order      = 0\n"))

	var firstID string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiPageDestroyedByAttrs,
		Steps: []resource.TestStep{
			{
				Config: create,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(a, "path", "/move-a"),
					resource.TestCheckResourceAttrSet(a, "order"),
					resource.TestCheckResourceAttrSet(b, "order"),
					func(s *terraform.State) error {
						firstID = s.RootModule().Resources[a].Primary.ID
						return nil
					},
				),
			},
			{
				// Path change: moved in place, same id, old path gone.
				Config: renamed,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(a, "path", "/move-a-renamed"),
					resource.TestCheckResourceAttr(a, "git_item_path", "/move%2Da%2Drenamed.md"),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[a].Primary.ID; got != firstID {
							return fmt.Errorf("page id changed on move: %s -> %s", firstID, got)
						}
						return nil
					},
					checkWikiPageContentInAPI(a, "/move-a-renamed", "master", "a"),
					checkWikiPageAbsentInAPI(a, "/move-a", "master"),
				),
			},
			{
				// Order change: b is moved to the front of its siblings.
				Config: reordered,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(b, "order", "0"),
					checkWikiPageOrderInAPI(b, "/move-b", "master", 0),
				),
			},
			{
				Config:             reordered,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            b,
				ImportState:             true,
				ImportStateIdFunc:       wikiPageImportID(b),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"comment"},
			},
		},
	})
}

// TestAccWikiPageResource_nonDefaultBranch verifies a page of a code wiki that
// is published from a non-default branch: it is created, read, edited and
// destroyed on that branch, and a child page nests under its parent.
func TestAccWikiPageResource_nonDefaultBranch(t *testing.T) {
	wikiName := testutils.GenerateResourceName()
	const branch = "wikidev"
	parent, child := "betterado_wiki_page.parent", "betterado_wiki_page.child"
	pages := func(parentContent string) string {
		return fmt.Sprintf(`
resource "betterado_wiki_page" "parent" {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  path       = "/nested"
  content    = %q
  version    = betterado_git_repository_branch.wiki_branch.name
}

resource "betterado_wiki_page" "child" {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  path       = "/nested/child"
  content    = "child content"
  version    = betterado_git_repository_branch.wiki_branch.name
  depends_on = [betterado_wiki_page.parent]
}
`, parentContent)
	}
	create := hclWikiPageCodeWiki(wikiName, branch, pages("parent content"))
	update := hclWikiPageCodeWiki(wikiName, branch, pages("parent content v2"))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiPageDestroyedByAttrs,
		Steps: []resource.TestStep{
			{
				Config: create,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(parent, "version", branch),
					resource.TestCheckResourceAttr(child, "path", "/nested/child"),
					resource.TestCheckResourceAttr(child, "git_item_path", "/nested/child.md"),
					checkWikiPageContentInAPI(child, "/nested/child", branch, "child content"),
					checkWikiPageAbsentInAPI(child, "/nested/child", "master"),
				),
			},
			{
				Config: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(parent, "content", "parent content v2"),
					resource.TestCheckResourceAttr(parent, "is_parent_page", "true"),
					checkWikiPageContentInAPI(parent, "/nested", branch, "parent content v2"),
				),
			},
			{
				Config:             update,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            child,
				ImportState:             true,
				ImportStateIdFunc:       wikiPageImportID(child),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"comment"},
			},
		},
	})
}

// TestAccWikiPageResource_projectWiki verifies the projectWiki path (no version
// descriptor) and nested child pages. A project holds only one project wiki, so
// the test serialises on projectWikiMu against other project wiki tests of this
// package run in the same process; it cannot guard against another process
// creating a project wiki in the shared fixture project at the same time.
func TestAccWikiPageResource_projectWiki(t *testing.T) {
	projectWikiMu.Lock()
	defer projectWikiMu.Unlock()

	wikiName := testutils.GenerateResourceName()
	parent, child := "betterado_wiki_page.parent", "betterado_wiki_page.child"
	cfg := func(parentContent, childPath string) string {
		return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_wiki" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[2]q
  type       = "projectWiki"
}

resource "betterado_wiki_page" "parent" {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  path       = "/Parent"
  content    = %[3]q
  order      = 0
}

resource "betterado_wiki_page" "child" {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  path       = %[4]q
  content    = "child content"
  depends_on = [betterado_wiki_page.parent]
}
`, SharedFixtureProjectName, wikiName, parentContent, childPath)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiPageDestroyedByAttrs,
		Steps: []resource.TestStep{
			{
				Config: cfg("parent content", "/Parent/Child"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(parent, "id"),
					resource.TestCheckResourceAttr(parent, "order", "0"),
					checkWikiPageOrderInAPI(parent, "/Parent", "", 0),
					resource.TestCheckResourceAttr(parent, "version", ""),
					resource.TestCheckResourceAttr(child, "path", "/Parent/Child"),
					resource.TestCheckResourceAttr(child, "content", "child content"),
					resource.TestCheckResourceAttrSet(child, "order"),
					checkWikiPageContentInAPI(child, "/Parent/Child", "", "child content"),
				),
			},
			{
				// The child moves in place (id based routes) while the parent is edited.
				Config: cfg("parent content v2", "/Parent/Renamed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(parent, "content", "parent content v2"),
					resource.TestCheckResourceAttr(parent, "is_parent_page", "true"),
					resource.TestCheckResourceAttr(child, "path", "/Parent/Renamed"),
					checkWikiPageContentInAPI(parent, "/Parent", "", "parent content v2"),
					checkWikiPageContentInAPI(child, "/Parent/Renamed", "", "child content"),
					checkWikiPageAbsentInAPI(child, "/Parent/Child", ""),
				),
			},
			{
				Config:             cfg("parent content v2", "/Parent/Renamed"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            child,
				ImportState:             true,
				ImportStateIdFunc:       wikiPageImportID(child),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"comment"},
			},
		},
	})
}
