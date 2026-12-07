//go:build (all || data_check_rest_api) && !exclude_data_check_rest_api

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	dataCheckRestAPIByIDNode     = "data.betterado_check_rest_api.by_id"
	dataCheckRestAPIByTargetNode = "data.betterado_check_rest_api.by_target"
)

var dataCheckRestAPIMirroredAttributes = []string{
	"id", "project_id", "target_resource_id", "target_resource_type", "target_resource_name", "check_type_name",
	"display_name", "connected_service_name_selector", "connected_service_name", "method", "headers", "body",
	"completion_event", "success_criteria", "url_suffix", "retry_interval", "variable_group_name", "timeout",
	"version", "created_by", "created_on", "modified_by", "modified_on",
}

func TestAccDataCheckRestAPI_byIDAndByTarget(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceConnectionName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	variableGroupName := testutils.GenerateResourceName()

	checks := []resource.TestCheckFunc{}
	for _, node := range []string{dataCheckRestAPIByIDNode, dataCheckRestAPIByTargetNode} {
		for _, attr := range dataCheckRestAPIMirroredAttributes {
			checks = append(checks, resource.TestCheckResourceAttrPair(node, attr, checkRestAPINode, attr))
		}
		checks = append(
			checks,
			resource.TestCheckResourceAttr(node, "display_name", displayName),
			resource.TestCheckResourceAttr(node, "method", "POST"),
			resource.TestCheckResourceAttr(node, "completion_event", "ApiResponse"),
			resource.TestCheckResourceAttr(node, "success_criteria", "eq(root['status'], '200')"),
			resource.TestCheckResourceAttr(node, "retry_interval", "4000"),
			resource.TestCheckResourceAttr(node, "timeout", "40000"),
			resource.TestCheckResourceAttrSet(node, "created_on"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRestAPIDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataCheckRestAPI(projectID, serviceConnectionName, displayName, variableGroupName),
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
		},
	})
}

func hclDataCheckRestAPI(projectID, serviceConnectionName, displayName, variableGroupName string) string {
	return fmt.Sprintf(`
%s

data "betterado_check_rest_api" "by_id" {
  project_id = %q
  id         = betterado_check_rest_api.test.id
}

data "betterado_check_rest_api" "by_target" {
  project_id           = %q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  display_name         = betterado_check_rest_api.test.display_name
}`, hclCheckRestAPIResourceComplete(projectID, serviceConnectionName, displayName, variableGroupName), projectID, projectID)
}
