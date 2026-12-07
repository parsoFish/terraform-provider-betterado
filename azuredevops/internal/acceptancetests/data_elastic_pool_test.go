//go:build (all || data_elastic_pool) && !exclude_data_elastic_pool

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccElasticPoolDataSource_readsThePool reads an elastic pool by id and by name
// and compares both with the resource that created it. It needs an Azure
// subscription, a service principal and a scale set (see elasticPoolPreCheck).
func TestAccElasticPoolDataSource_readsThePool(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	env := elasticPoolTestEnvFromOS()
	byID := "data.betterado_elastic_pool.by_id"
	byName := "data.betterado_elastic_pool.by_name"
	pool := "betterado_elastic_pool.test"

	config := hclElasticPoolConfig(poolName, env, elasticPoolOptions{
		osType: `"linux"`, orchestrationType: `"uniform"`, maxSavedNodeCount: "1",
	}) + `
data "betterado_elastic_pool" "by_id" {
  pool_id = betterado_elastic_pool.test.id
}

data "betterado_elastic_pool" "by_name" {
  name = betterado_elastic_pool.test.name
}
`

	checks := []resource.TestCheckFunc{}
	for _, node := range []string{byID, byName} {
		for _, attr := range []string{
			"id", "name", "azure_resource_id", "service_endpoint_id", "service_endpoint_scope",
			"desired_idle", "max_capacity", "os_type", "orchestration_type", "max_saved_node_count",
			"auto_provision", "auto_update", "options", "created_on", "scope",
		} {
			checks = append(checks, resource.TestCheckResourceAttrPair(node, attr, pool, attr))
		}
		checks = append(
			checks,
			resource.TestCheckResourceAttrSet(node, "state"),
			resource.TestCheckResourceAttrSet(node, "size"),
			resource.TestCheckResourceAttrSet(node, "owner.id"),
			resource.TestCheckResourceAttrSet(node, "created_by.id"),
			resource.TestCheckResourceAttr(node, "is_hosted", "false"),
			resource.TestCheckResourceAttr(node, "is_legacy", "false"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { elasticPoolPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkElasticPoolDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
		},
	})
}

// TestAccElasticPoolDataSource_validation needs no Azure subscription: the
// configuration is rejected while it is validated.
func TestAccElasticPoolDataSource_validation(t *testing.T) {
	cases := []struct {
		label  string
		config string
		want   string
	}{
		{
			"neither name nor pool_id",
			`data "betterado_elastic_pool" "test" {}`,
			`(?s)No\s+attribute\s+specified`,
		},
		{
			"both name and pool_id",
			fmt.Sprintf(`data "betterado_elastic_pool" "test" {
  name    = %q
  pool_id = 1
}`, testutils.GenerateResourceName()),
			`(?s)(Invalid\s+Attribute\s+Combination|2\s+attributes\s+specified)`,
		},
		{
			"whitespace name",
			`data "betterado_elastic_pool" "test" {
  name = "  "
}`,
			`(?s)must\s+not\s+be\s+empty\s+or\s+whitespace`,
		},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      c.config,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(c.want),
		})
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}
