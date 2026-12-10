//go:build (all || data_release_artifact_types) && !exclude_data_release_artifact_types

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// TestAccDataReleaseArtifactTypes_Basic reads the artifact type catalog of the shared fixture
// project and asserts the Build and Azure Repos Git types read back with their traceability
// flags, source identifier and inputs.
func TestAccDataReleaseArtifactTypes_Basic(t *testing.T) {
	node := "data.betterado_release_artifact_types.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseArtifactTypes(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(node, "artifact_types.#"),
					releaseReadsAccCheckListItem(node, "artifact_types", "name", "Build", map[string]string{
						"display_name":                        "Build",
						"endpoint_type_id":                    "Build",
						"unique_source_identifier":            "{{project}}:{{definition}}",
						"is_commits_traceability_supported":   "true",
						"is_workitems_traceability_supported": "true",
					}),
					releaseReadsAccCheckListItem(node, "artifact_types", "name", "Git", map[string]string{
						"display_name":                        "Azure Repos Git",
						"is_commits_traceability_supported":   "true",
						"is_workitems_traceability_supported": "false",
					}),
					releaseReadsAccCheckListItem(node, "artifact_types", "name", "Jenkins", map[string]string{
						"artifact_type":        "Build",
						"is_trigger_supported": "true",
					}),
					resource.TestCheckResourceAttrSet(node, "artifact_types.0.input_descriptors.#"),
					resource.TestCheckResourceAttrSet(node, "artifact_types.0.input_descriptors.0.id"),
					captureReleaseArtifactTypesEvidence(node),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseArtifactTypes(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataReleaseArtifactTypes() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_release_artifact_types" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
}

// captureReleaseArtifactTypesEvidence records the live API response the data source was read from.
func captureReleaseArtifactTypesEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort evidence
		}
		got, err := clients.ReleaseReadsClient.GetArtifactTypes(context.Background(), releasereads.GetArtifactTypesArgs{Project: &projectID})
		if err != nil || got == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/release/artifacts/types?api-version=7.1", releaseReadsAccReleaseHostURL(), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-artifact-types", url, *got)
		return nil
	}
}
