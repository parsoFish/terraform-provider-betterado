//go:build (all || data_check_evaluate_artifact) && !exclude_data_check_evaluate_artifact

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataCheckEvaluateArtifact_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	registryName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	res := "betterado_check_evaluate_artifact.test"
	data := "data.betterado_check_evaluate_artifact.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_evaluate_artifact"),
		Steps: []resource.TestStep{{
			Config: hclCheckEvaluateArtifact(projectID, registryName, displayName, checkEvaluateArtifactPolicyTwo, 300) + fmt.Sprintf(`
data "betterado_check_evaluate_artifact" "test" {
  project_id = %q
  id         = betterado_check_evaluate_artifact.test.id
}
`, projectID),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(data, "id", res, "id"),
				resource.TestCheckResourceAttr(data, "display_name", displayName),
				resource.TestCheckResourceAttr(data, "target_resource_type", "endpoint"),
				resource.TestCheckResourceAttr(data, "policy_content", checkEvaluateArtifactPolicyTwo),
				resource.TestCheckResourceAttr(data, "timeout", "300"),
				resource.TestCheckResourceAttrPair(data, "version", res, "version"),
			),
		}},
	})
}
