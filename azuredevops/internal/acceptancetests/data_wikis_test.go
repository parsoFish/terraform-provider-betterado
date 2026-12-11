//go:build (all || data_wikis) && !exclude_data_wikis

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataWikis_basic(t *testing.T) {
	branchName := testutils.GenerateResourceName()
	wikiName := testutils.GenerateResourceName()
	ds := "data.betterado_wikis.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataWikis(wikiName, branchName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "betterado_wiki.test", "project_id"),
					resource.TestCheckResourceAttrPair(ds, "project_id", "betterado_wiki.test", "project_id"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "wikis.*", map[string]string{
						"name":        wikiName,
						"type":        "codeWiki",
						"version":     branchName,
						"mapped_path": "/" + wikiName,
						"is_disabled": "false",
					}),
					resource.TestCheckTypeSetElemAttrPair(ds, "wikis.*.id", "betterado_wiki.test", "id"),
					resource.TestCheckTypeSetElemAttrPair(ds, "wikis.*.repository_id", "betterado_wiki.test", "repository_id"),
					resource.TestCheckTypeSetElemAttrPair(ds, "wikis.*.project_id", "betterado_wiki.test", "project_id"),
					resource.TestCheckTypeSetElemAttrPair(ds, "wikis.*.remote_url", "betterado_wiki.test", "remote_url"),
					resource.TestCheckTypeSetElemAttrPair(ds, "wikis.*.url", "betterado_wiki.test", "url"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataWikis(wikiName, branchName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataWikis(wikiName, branchName string) string {
	return hclWikiBranchCodeWiki(wikiName, branchName) + `
data "betterado_wikis" "test" {
  project_id = betterado_wiki.test.project_id
}
`
}
