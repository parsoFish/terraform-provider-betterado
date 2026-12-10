//go:build (all || data_tfvc_item) && !exclude_data_tfvc_item

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	tfvcItemRootNode    = "data.betterado_tfvc_item.root"
	tfvcItemVersionNode = "data.betterado_tfvc_item.version"
)

// TestAccDataSourceTfvcItem_basic reads the root folder of the version control namespace, which every project
// serves even when it uses Git: the latest version with its children, and the version of changeset 1.
func TestAccDataSourceTfvcItem_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTfvcItem(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfvcItemRootNode, "path", "$/"),
					resource.TestCheckResourceAttr(tfvcItemRootNode, "is_folder", "true"),
					resource.TestCheckResourceAttr(tfvcItemRootNode, "is_sym_link", "false"),
					resource.TestCheckResourceAttrSet(tfvcItemRootNode, "changeset_id"),
					resource.TestCheckResourceAttrSet(tfvcItemRootNode, "change_date"),
					resource.TestCheckResourceAttrSet(tfvcItemRootNode, "items.#"),
					resource.TestCheckNoResourceAttr(tfvcItemRootNode, "content"),
					resource.TestCheckResourceAttr(tfvcItemVersionNode, "changeset_id", "1"),
					resource.TestCheckResourceAttr(tfvcItemVersionNode, "items.#", "0"),
					checkTfvcItemAgainstTheService(),
				),
			},
			{
				Config:             hclTfvcItem(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config:      hclTfvcItemMissing(),
				ExpectError: regexp.MustCompile(`VS403405|does not exist`),
			},
		},
	})
}

// checkTfvcItemAgainstTheService reads the root item straight from the API and compares it.
func checkTfvcItemAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		root, ok := s.RootModule().Resources[tfvcItemRootNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfvcItemRootNode)
		}
		attrs := root.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		item, err := clients.TfvcClient.GetItem(context.Background(), tfvc.GetItemArgs{
			Project: converter.String(attrs["project_id"]),
			Path:    converter.String("$/"),
		})
		if err != nil {
			return fmt.Errorf("reading the item: %w", err)
		}
		if item == nil || item.Version == nil {
			return fmt.Errorf("the service returned no version for the root item")
		}
		if got, want := attrs["changeset_id"], strconv.Itoa(*item.Version); got != want {
			return fmt.Errorf("the item is at changeset %s, the service says %s", got, want)
		}
		url := fmt.Sprintf("%s/%s/_apis/tfvc/items?path=$/&api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-tfvc_item", url, item)
		return nil
	}
}

func tfvcItemProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "git" {
  name = %q
}
`, SharedFixtureProjectName)
}

func hclTfvcItem() string {
	return tfvcItemProjectHCL() + `
data "betterado_tfvc_item" "root" {
  project_id      = data.betterado_project.git.id
  path            = "$/"
  include_content = true
  recursion_level = "one_level"
}

data "betterado_tfvc_item" "version" {
  project_id   = data.betterado_project.git.id
  path         = "$/"
  version      = "1"
  version_type = "changeset"
}
`
}

func hclTfvcItemMissing() string {
	return tfvcItemProjectHCL() + `
data "betterado_tfvc_item" "missing" {
  project_id = data.betterado_project.git.id
  path       = "$/no-such-folder"
}
`
}
