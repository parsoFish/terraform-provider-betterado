//go:build (all || data_serviceendpoint_generic_v2) && !exclude_data_serviceendpoint_generic_v2

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Tests the betterado_serviceendpoint_generic_v2 data source by id and by name: every attribute it
// exposes is compared with the resource that created the endpoint, including the projects the
// endpoint is shared with and the server-computed fields.
func TestAccServiceEndpointGenericV2DataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	sharedProject := testutils.GenerateResourceName()
	config := hclSvcEpGenericV2Shared(name, "generic", []string{"project2"}, sharedProject) + `
data "betterado_serviceendpoint_generic_v2" "by_id" {
  project_id = betterado_serviceendpoint_generic_v2.test.project_id
  id         = betterado_serviceendpoint_generic_v2.test.id
}

data "betterado_serviceendpoint_generic_v2" "by_name" {
  project_id = betterado_serviceendpoint_generic_v2.test.project_id
  name       = betterado_serviceendpoint_generic_v2.test.name
}
`
	byID := "data.betterado_serviceendpoint_generic_v2.by_id"
	byName := "data.betterado_serviceendpoint_generic_v2.by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", svcEpGenericV2Node, "id"),
					resource.TestCheckResourceAttrPair(byID, "name", svcEpGenericV2Node, "name"),
					resource.TestCheckResourceAttrPair(byID, "type", svcEpGenericV2Node, "type"),
					resource.TestCheckResourceAttrPair(byID, "description", svcEpGenericV2Node, "description"),
					resource.TestCheckResourceAttrPair(byID, "server_url", svcEpGenericV2Node, "server_url"),
					resource.TestCheckResourceAttrPair(byID, "authorization_scheme", svcEpGenericV2Node, "authorization_scheme"),
					resource.TestCheckResourceAttrPair(byID, "authorization_parameters.username", svcEpGenericV2Node, "authorization_parameters.username"),
					resource.TestCheckResourceAttrPair(byID, "owner", svcEpGenericV2Node, "owner"),
					resource.TestCheckResourceAttrPair(byID, "is_ready", svcEpGenericV2Node, "is_ready"),
					resource.TestCheckResourceAttr(byID, "is_shared", "true"),
					resource.TestCheckResourceAttrPair(byID, "created_by.id", svcEpGenericV2Node, "created_by.id"),
					resource.TestCheckResourceAttr(byID, "shared_project_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(byID, "shared_project_ids.*", "betterado_project.project2", "id"),
					resource.TestCheckResourceAttrPair(byID, "parameters.%", byID, "data.%"),
					resource.TestCheckResourceAttrPair(byName, "id", svcEpGenericV2Node, "id"),
					resource.TestCheckResourceAttrPair(byName, "server_url", svcEpGenericV2Node, "server_url"),
					resource.TestCheckResourceAttr(byName, "shared_project_ids.#", "1"),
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

// Tests that exactly one of id and name is required, at plan time.
func TestAccServiceEndpointGenericV2DataSource_requiresExactlyOneOfIDAndName(t *testing.T) {
	both := hclSvcEpGenericV2Fixture() + fmt.Sprintf(`
data "betterado_serviceendpoint_generic_v2" "test" {
  project_id = data.betterado_project.fixture.id
  id         = "00000000-0000-0000-0000-000000000001"
  name       = %q
}
`, testutils.GenerateResourceName())
	neither := hclSvcEpGenericV2Fixture() + `
data "betterado_serviceendpoint_generic_v2" "test" {
  project_id = data.betterado_project.fixture.id
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      both,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config:      neither,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Missing Attribute Configuration`),
			},
		},
	})
}
