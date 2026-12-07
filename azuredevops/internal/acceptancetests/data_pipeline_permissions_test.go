//go:build (all || data_pipeline_permissions) && !exclude_data_pipeline_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataPipelinePermissions_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	pipelineName := testutils.GenerateResourceName()
	res := "betterado_pipeline_permissions.test"
	data := "data.betterado_pipeline_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelinePermissionsLiveDestroyed("betterado_pipeline_permissions"),
		Steps: []resource.TestStep{{
			Config: hclPipelinePermissions(projectID, endpointName, pipelineName, "false", `[betterado_build_definition.a.id, betterado_build_definition.c.id]`) + fmt.Sprintf(`
data "betterado_pipeline_permissions" "test" {
  project_id    = %q
  resource_type = "endpoint"
  resource_id   = betterado_serviceendpoint_generic.test.id
  depends_on    = [betterado_pipeline_permissions.test]
}
`, projectID),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(data, "id", res, "id"),
				resource.TestCheckResourceAttr(data, "all_pipelines", "false"),
				resource.TestCheckResourceAttr(data, "pipeline_ids.#", "2"),
				resource.TestCheckTypeSetElemAttrPair(data, "pipeline_ids.*", "betterado_build_definition.a", "id"),
				resource.TestCheckTypeSetElemAttrPair(data, "pipeline_ids.*", "betterado_build_definition.c", "id"),
			),
		}},
	})
}
