//go:build (all || data_workitem_relation_types) && !exclude_data_workitem_relation_types

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const hclWorkItemRelationTypesDataSource = `
data "betterado_workitem_relation_types" "all" {}

data "betterado_workitem_relation_types" "child" {
  reference_name = "System.LinkTypes.Hierarchy-Forward"
}
`

func TestAccWorkItemRelationTypesDataSource_read(t *testing.T) {
	const child = "data.betterado_workitem_relation_types.child"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemRelationTypesDataSource,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_workitem_relation_types.all", "id", "all"),
					witCatalogAccListHas("data.betterado_workitem_relation_types.all", "relation_types", "reference_name", "System.LinkTypes.Hierarchy-Forward"),
					witCatalogAccListHas("data.betterado_workitem_relation_types.all", "relation_types", "reference_name", "System.LinkTypes.Related"),
					witCatalogAccCount("data.betterado_workitem_relation_types.all", "relation_types", func() (int, error) {
						clients, err := witCatalogAccClient()
						if err != nil {
							return 0, err
						}
						types, err := clients.WorkItemTrackingClient.GetRelationTypes(context.Background(), workitemtracking.GetRelationTypesArgs{})
						if err != nil || types == nil {
							return 0, fmt.Errorf("GetRelationTypes: %v", err)
						}
						return len(*types), nil
					}),
					resource.TestCheckResourceAttr(child, "id", "System.LinkTypes.Hierarchy-Forward"),
					resource.TestCheckResourceAttr(child, "relation_types.#", "1"),
					resource.TestCheckResourceAttr(child, "relation_types.0.reference_name", "System.LinkTypes.Hierarchy-Forward"),
					resource.TestCheckResourceAttr(child, "relation_types.0.name", "Child"),
					resource.TestCheckResourceAttrSet(child, "relation_types.0.url"),
					resource.TestCheckResourceAttr(child, "relation_types.0.usage", "workItemLink"),
					resource.TestCheckResourceAttr(child, "relation_types.0.topology", "tree"),
					resource.TestCheckResourceAttr(child, "relation_types.0.directional", "true"),
					resource.TestCheckResourceAttr(child, "relation_types.0.is_forward", "true"),
					resource.TestCheckResourceAttr(child, "relation_types.0.enabled", "true"),
					resource.TestCheckResourceAttr(child, "relation_types.0.editable", "false"),
					resource.TestCheckResourceAttr(child, "relation_types.0.acyclic", "true"),
					resource.TestCheckResourceAttr(child, "relation_types.0.single_target", "false"),
					resource.TestCheckResourceAttr(child, "relation_types.0.remote", "false"),
					resource.TestCheckResourceAttr(child, "relation_types.0.opposite_end_reference_name", "System.LinkTypes.Hierarchy-Reverse"),
					captureWorkItemRelationTypesEvidence,
				),
			},
		},
	})
}

// captureWorkItemRelationTypesEvidence persists a live GET of the link types as
// demo evidence. Best-effort: a failure never fails the test.
func captureWorkItemRelationTypesEvidence(_ *terraform.State) error {
	clients, err := witCatalogAccClient()
	if err != nil {
		return nil //nolint:nilerr
	}
	relationTypes, err := clients.WorkItemTrackingClient.GetRelationTypes(context.Background(), workitemtracking.GetRelationTypesArgs{})
	if err != nil || relationTypes == nil {
		return nil //nolint:nilerr
	}
	_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-relation-types", witCatalogAccOrgURL()+"/_apis/wit/workitemrelationtypes?api-version=7.1", relationTypes)
	return nil
}
