//go:build (all || data_wiki_pages) && !exclude_data_wiki_pages

package acceptancetests

import (
	"context"
	"fmt"
	"os"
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

func captureWikiPagesEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		wikiID := res.Primary.Attributes["wiki_id"]
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return nil
		}
		// A GET of a page by path returns the same page detail the batch lists.
		page, err := clients.WikiClient.GetPage(context.Background(), azwiki.GetPageArgs{
			Project:        converter.String(projectID),
			WikiIdentifier: converter.String(wikiID),
			Path:           converter.String("/test-page"),
		})
		if err != nil || page == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/wiki/wikis/%s/pages?path=/test-page&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, wikiID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-wiki-pages", url, page)
		return nil
	}
}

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
					captureWikiPagesEvidence(ds),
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
