//go:build (all || data_release_artifact_types) && !exclude_data_release_artifact_types

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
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
