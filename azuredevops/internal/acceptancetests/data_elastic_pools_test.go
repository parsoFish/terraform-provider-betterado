//go:build (all || data_elastic_pools) && !exclude_data_elastic_pools

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccElasticPools_dataSource lists the elastic pools of the organization. Creating one needs an
// Azure scale set, so the test asserts the list is served and consistent with the API, whatever it holds.
func TestAccElasticPools_dataSource(t *testing.T) {
	dsNode := "data.betterado_elastic_pools.test"
	const config = `data "betterado_elastic_pools" "test" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsNode, "id", "elastic-pools"),
					resource.TestCheckResourceAttrSet(dsNode, "elastic_pools.#"),
					taskagent23ElasticPoolsMatchApi(dsNode),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
