//go:build (all || data_wiki_pages) && !exclude_data_wiki_pages

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataWikiPages_basic(t *testing.T) {
	wikiName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	ds := "data.betterado_wiki_pages.test"
	page := "betterado_wiki_page.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataWikiPages(wikiName, branchName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "project_id", page, "project_id"),
					resource.TestCheckResourceAttrPair(ds, "wiki_id", page, "wiki_id"),
					resource.TestCheckResourceAttr(ds, "version", branchName),
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "pages.*", map[string]string{"path": "/test-page"}),
					resource.TestCheckTypeSetElemAttrPair(ds, "pages.*.id", page, "id"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataWikiPages(wikiName, branchName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataWikiPages(wikiName, branchName string) string {
	return hclWikiBranchCodeWiki(wikiName, branchName) + `
resource "betterado_wiki_page" "test" {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  path       = "/test-page"
  content    = "content"
  version    = betterado_git_repository_branch.test.name
}

data "betterado_wiki_pages" "test" {
  project_id = betterado_wiki_page.test.project_id
  wiki_id    = betterado_wiki_page.test.wiki_id
  version    = betterado_git_repository_branch.test.name
}
`
}
