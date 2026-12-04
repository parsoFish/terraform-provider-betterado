//go:build (all || data_wiki_page) && !exclude_data_wiki_page

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// captureWikiPageDataSourceEvidence records a live GET of the page the data
// source resolved. Best-effort: failure never fails the test.
func captureWikiPageDataSourceEvidence(tfNode, pagePath string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		page, err := getWikiPageFromAPI(s, "betterado_wiki_page.parent", pagePath, "master")
		if err == nil && page != nil {
			captureWikiPageDataSourceResponse(res, pagePath, page)
		}
		return nil
	}
}

func captureWikiPageDataSourceResponse(res *terraform.ResourceState, pagePath string, page any) {
	url := fmt.Sprintf("%s/%s/_apis/wiki/wikis/%s/pages?path=%s&includeContent=true&api-version=7.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
		res.Primary.Attributes["project_id"], res.Primary.Attributes["wiki_id"], pagePath)
	_ = testutils.CaptureLiveEvidence("acceptance-data-wiki-page", url, page)
}

// TestAccWikiPageDataSource_basic reads a page by path (with its sub-page tree)
// and by id, and checks every attribute against the resource that created it.
func TestAccWikiPageDataSource_basic(t *testing.T) {
	wikiName := testutils.GenerateResourceName()
	pages := hclWikiPageMaster("parent", "/ds-parent", "parent body", "") +
		hclWikiPageMaster("child", "/ds-parent/child", "child body", "  depends_on = [betterado_wiki_page.parent]\n") +
		hclWikiPageMaster("leaf", "/ds-parent/child/leaf", "leaf body", "  depends_on = [betterado_wiki_page.child]\n") + `
data "betterado_wiki_page" "by_path" {
  project_id      = data.betterado_project.fixture.id
  wiki_id         = betterado_wiki.test.id
  path            = "/ds-parent"
  version         = "master"
  recursion_level = "full"
  depends_on      = [betterado_wiki_page.leaf]
}

data "betterado_wiki_page" "one_level" {
  project_id      = data.betterado_project.fixture.id
  wiki_id         = betterado_wiki.test.id
  path            = "/ds-parent"
  version         = "master"
  recursion_level = "oneLevel"
  depends_on      = [betterado_wiki_page.leaf]
}

data "betterado_wiki_page" "by_id" {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  id         = betterado_wiki_page.child.id
}
`
	cfg := hclWikiPageCodeWiki(wikiName, "", pages)
	parent := "betterado_wiki_page.parent"
	byPath, oneLevel, byID := "data.betterado_wiki_page.by_path", "data.betterado_wiki_page.one_level", "data.betterado_wiki_page.by_id"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiPageDestroyedByAttrs,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byPath, "id", parent, "id"),
					resource.TestCheckResourceAttr(byPath, "path", "/ds-parent"),
					resource.TestCheckResourceAttr(byPath, "content", "parent body"),
					resource.TestCheckResourceAttrPair(byPath, "etag", parent, "etag"),
					resource.TestCheckResourceAttr(byPath, "git_item_path", "/ds%2Dparent.md"),
					resource.TestCheckResourceAttr(byPath, "is_parent_page", "true"),
					resource.TestCheckResourceAttr(byPath, "is_non_conformant", "false"),
					resource.TestCheckResourceAttrSet(byPath, "order"),
					resource.TestCheckResourceAttrSet(byPath, "remote_url"),
					resource.TestCheckResourceAttr(byPath, "sub_pages.#", "2"),
					resource.TestCheckResourceAttr(byPath, "sub_pages.0.path", "/ds-parent/child"),
					resource.TestCheckResourceAttr(byPath, "sub_pages.0.is_parent_page", "true"),
					resource.TestCheckResourceAttr(byPath, "sub_pages.1.path", "/ds-parent/child/leaf"),
					resource.TestCheckResourceAttr(byPath, "sub_pages.1.is_parent_page", "false"),

					resource.TestCheckResourceAttr(oneLevel, "sub_pages.#", "1"),
					resource.TestCheckResourceAttr(oneLevel, "sub_pages.0.path", "/ds-parent/child"),

					resource.TestCheckResourceAttrPair(byID, "path", "betterado_wiki_page.child", "path"),
					resource.TestCheckResourceAttr(byID, "content", "child body"),
					resource.TestCheckResourceAttr(byID, "sub_pages.#", "0"),
					captureWikiPageDataSourceEvidence(byPath, "/ds-parent"),
				),
			},
		},
	})
}

// TestAccWikiPageDataSource_requiresIdOrPath checks that the configuration is
// rejected at plan time when neither id nor path is given.
func TestAccWikiPageDataSource_requiresIdOrPath(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_wiki_page" "none" {
  project_id = "11111111-1111-1111-1111-111111111111"
  wiki_id    = "22222222-2222-2222-2222-222222222222"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)one of.*id.*path|Invalid Attribute Combination`),
			},
		},
	})
}
