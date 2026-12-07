//go:build (all || data_check_branch_control) && !exclude_data_check_branch_control

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataCheckBranchControl_basic reads a branch control check back by its id and by the
// resource it is attached to, and compares both with the resource that created it.
func TestAccDataCheckBranchControl_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	checkName := testutils.GenerateResourceName()
	endpointName := testutils.GenerateResourceName()
	resNode := "betterado_check_branch_control.test"
	byID, byTarget := "data.betterado_check_branch_control.by_id", "data.betterado_check_branch_control.by_target"

	config := hclDataCheckBranchControl(projectID, endpointName, checkName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBranchControlDestroyed(branchControlResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkBranchControlDataMatches(byID, resNode),
					checkBranchControlDataMatches(byTarget, resNode),
					resource.TestCheckResourceAttr(byID, "display_name", checkName),
					resource.TestCheckResourceAttr(byID, "allowed_branches", "refs/heads/main"),
					resource.TestCheckResourceAttr(byID, "verify_branch_protection", "true"),
					resource.TestCheckResourceAttr(byID, "ignore_unknown_protection_status", "true"),
					resource.TestCheckResourceAttr(byID, "timeout", "50000"),
					resource.TestCheckResourceAttr(byID, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttrSet(byID, "target_resource_name"),
					resource.TestCheckResourceAttrSet(byID, "check_type_name"),
					resource.TestCheckResourceAttrSet(byID, "created_by"),
					resource.TestCheckResourceAttrSet(byID, "created_on"),
					resource.TestCheckResourceAttrSet(byID, "modified_by"),
					resource.TestCheckResourceAttrSet(byID, "modified_on"),
					resource.TestCheckResourceAttrSet(byID, "version"),
				),
			},
			// Idempotency: the data sources re-read to the same values.
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccDataCheckBranchControl_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_check_branch_control" "missing" {
  project_id           = %q
  target_resource_id   = "00000000-0000-0000-0000-000000000001"
  target_resource_type = "endpoint"
}`, projectID),
				ExpectError: regexp.MustCompile(`no branch control check found`),
			},
		},
	})
}

// checkBranchControlDataMatches asserts a data source node carries the values of the resource.
func checkBranchControlDataMatches(dataNode, resNode string) resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{}
	for _, attr := range []string{
		"id", "project_id", "target_resource_id", "target_resource_type", "target_resource_name", "check_type_name",
		"display_name", "allowed_branches", "verify_branch_protection", "ignore_unknown_protection_status", "timeout", "version",
		"created_by", "created_on", "modified_by", "modified_on",
	} {
		checks = append(checks, resource.TestCheckResourceAttrPair(dataNode, attr, resNode, attr))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

func hclDataCheckBranchControl(projectID, endpointName, checkName string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %[1]q
  service_endpoint_name = "%[2]s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_branch_control" "test" {
  project_id                       = %[1]q
  display_name                     = "%[3]s"
  target_resource_id               = betterado_serviceendpoint_generic.test.id
  target_resource_type             = "endpoint"
  allowed_branches                 = "refs/heads/main"
  verify_branch_protection         = true
  ignore_unknown_protection_status = true
  timeout                          = 50000
}

data "betterado_check_branch_control" "by_id" {
  project_id = %[1]q
  id         = betterado_check_branch_control.test.id
}

data "betterado_check_branch_control" "by_target" {
  project_id           = %[1]q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  depends_on           = [betterado_check_branch_control.test]
}`, projectID, endpointName, checkName)
}
