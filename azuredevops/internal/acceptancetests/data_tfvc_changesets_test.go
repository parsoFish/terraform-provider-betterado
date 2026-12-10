//go:build (all || data_tfvc_changesets) && !exclude_data_tfvc_changesets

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
	tfvcChangesetsLatestNode = "data.betterado_tfvc_changesets.latest"
	tfvcChangesetsOldestNode = "data.betterado_tfvc_changesets.oldest"
	tfvcChangesetsNamedNode  = "data.betterado_tfvc_changesets.named"
)

// TestAccDataSourceTfvcChangesets_basic reads the changesets of the organisation (every organisation holds
// changeset 1, the root of the version control namespace): the latest ones, the oldest one and a named one.
// The service answers 404 for the project of the shared fixture, which uses Git, and the data source says so.
func TestAccDataSourceTfvcChangesets_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTfvcChangesets(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfvcChangesetsLatestNode, "id", "changesets"),
					resource.TestCheckResourceAttrSet(tfvcChangesetsLatestNode, "changesets.0.changeset_id"),
					resource.TestCheckResourceAttrSet(tfvcChangesetsLatestNode, "changesets.0.created_date"),
					resource.TestCheckResourceAttrSet(tfvcChangesetsLatestNode, "changesets.0.author.display_name"),
					resource.TestCheckResourceAttrSet(tfvcChangesetsLatestNode, "changesets.0.checked_in_by.id"),
					resource.TestCheckResourceAttr(tfvcChangesetsOldestNode, "changesets.#", "1"),
					resource.TestCheckResourceAttr(tfvcChangesetsOldestNode, "changesets.0.changeset_id", "1"),
					resource.TestCheckResourceAttr(tfvcChangesetsNamedNode, "changesets.#", "1"),
					resource.TestCheckResourceAttr(tfvcChangesetsNamedNode, "changesets.0.changeset_id", "1"),
					checkTfvcChangesetsAgainstTheService(),
				),
			},
			{
				Config:             hclTfvcChangesets(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config:      hclTfvcChangesetsOfAGitProject(),
				ExpectError: regexp.MustCompile(`VS403405|does not exist`),
			},
		},
	})
}

// checkTfvcChangesetsAgainstTheService reads the changesets straight from the API and compares them.
func checkTfvcChangesetsAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		latest, ok := s.RootModule().Resources[tfvcChangesetsLatestNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfvcChangesetsLatestNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		found, err := clients.TfvcClient.GetChangesets(context.Background(), tfvc.GetChangesetsArgs{Top: converter.Int(3)})
		if err != nil {
			return fmt.Errorf("reading the changesets: %w", err)
		}
		if found == nil || len(*found) == 0 {
			return fmt.Errorf("the service lists no changeset, the data source %s", latest.Primary.Attributes["changesets.#"])
		}
		if got, want := latest.Primary.Attributes["changesets.#"], strconv.Itoa(len(*found)); got != want {
			return fmt.Errorf("the service lists %s changesets, the data source %s", want, got)
		}
		if got, want := latest.Primary.Attributes["changesets.0.changeset_id"], strconv.Itoa(*(*found)[0].ChangesetId); got != want {
			return fmt.Errorf("the latest changeset is %s, the service lists %s first", got, want)
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/tfvc/changesets?$top=3&api-version=7.1"
		_ = testutils.CaptureLiveEvidence("acceptance-data-tfvc_changesets", url, found)
		return nil
	}
}

func hclTfvcChangesets() string {
	return `
data "betterado_tfvc_changesets" "latest" {
  max_results = 3
}

data "betterado_tfvc_changesets" "oldest" {
  order       = "asc"
  max_results = 1
}

data "betterado_tfvc_changesets" "named" {
  changeset_ids = [1]
}
`
}

func hclTfvcChangesetsOfAGitProject() string {
	return fmt.Sprintf(`
data "betterado_project" "git" {
  name = %q
}

data "betterado_tfvc_changesets" "git" {
  project_id  = data.betterado_project.git.id
  max_results = 1
}
`, SharedFixtureProjectName)
}
