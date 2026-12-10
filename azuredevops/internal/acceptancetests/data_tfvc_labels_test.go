//go:build (all || data_tfvc_labels) && !exclude_data_tfvc_labels

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const tfvcLabelsProjectNode = "data.betterado_tfvc_labels.project"

// TestAccDataSourceTfvcLabels_basic lists the labels of the shared fixture project. The service offers no write
// for labels, so the test compares the list with what the service itself lists (none, unless someone created
// one in a TFVC client) and checks the attributes the data source sets in either case.
func TestAccDataSourceTfvcLabels_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTfvcLabels(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfvcLabelsProjectNode, "id"),
					resource.TestCheckResourceAttrSet(tfvcLabelsProjectNode, "labels.#"),
					resource.TestCheckResourceAttrSet("data.betterado_tfvc_labels.organisation", "labels.#"),
					resource.TestCheckResourceAttr("data.betterado_tfvc_labels.organisation", "id", "labels"),
					checkTfvcLabelsAgainstTheService(),
				),
			},
			{
				Config:             hclTfvcLabels(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkTfvcLabelsAgainstTheService reads the labels straight from the API and compares them.
func checkTfvcLabelsAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		node, ok := s.RootModule().Resources[tfvcLabelsProjectNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfvcLabelsProjectNode)
		}
		attrs := node.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		labels, err := clients.TfvcClient.GetLabels(context.Background(), tfvc.GetLabelsArgs{
			Project:     converter.String(strings.TrimSuffix(attrs["id"], "/labels")),
			RequestData: &git.TfvcLabelRequestData{},
		})
		if err != nil {
			return fmt.Errorf("reading the labels: %w", err)
		}
		if labels == nil || strconv.Itoa(len(*labels)) != attrs["labels.#"] {
			return fmt.Errorf("the service lists %v labels, the data source %s", labels, attrs["labels.#"])
		}
		for i, label := range *labels {
			if got, want := attrs[fmt.Sprintf("labels.%d.name", i)], converter.ToString(label.Name, ""); got != want {
				return fmt.Errorf("label %d is %q, the service lists %q", i, got, want)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/tfvc/labels?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), strings.TrimSuffix(attrs["id"], "/labels"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-tfvc_labels", url, labels)
		return nil
	}
}

func hclTfvcLabels() string {
	return fmt.Sprintf(`
data "betterado_project" "git" {
  name = %q
}

data "betterado_tfvc_labels" "project" {
  project_id      = data.betterado_project.git.id
  items_per_label = 5
}

data "betterado_tfvc_labels" "organisation" {
  max_results = 10
}
`, SharedFixtureProjectName)
}
