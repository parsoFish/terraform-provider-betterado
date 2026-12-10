//go:build (all || data_wikis) && !exclude_data_wikis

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

func captureWikisEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return nil
		}
		wikis, err := clients.WikiClient.GetAllWikis(context.Background(), azwiki.GetAllWikisArgs{Project: converter.String(projectID)})
		if err != nil || wikis == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/wiki/wikis?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-wikis", url, wikis)
		return nil
	}
}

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
					captureWikisEvidence(ds),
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
