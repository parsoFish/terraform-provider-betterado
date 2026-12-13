//go:build (all || data_workitem_icons) && !exclude_data_workitem_icons

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const hclWorkItemIconsDataSource = `
data "betterado_workitem_icons" "all" {}

data "betterado_workitem_icons" "one" {
  name = "icon_clipboard"
}
`

func TestAccWorkItemIconsDataSource_read(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemIconsDataSource,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_workitem_icons.all", "id", "all"),
					witCatalogAccListHas("data.betterado_workitem_icons.all", "icons", "id", "icon_clipboard"),
					witCatalogAccListHas("data.betterado_workitem_icons.all", "icons", "id", "icon_crown"),
					witCatalogAccCount("data.betterado_workitem_icons.all", "icons", func() (int, error) {
						clients, err := witCatalogAccClient()
						if err != nil {
							return 0, err
						}
						icons, err := clients.WorkItemTrackingClient.GetWorkItemIcons(context.Background(), workitemtracking.GetWorkItemIconsArgs{})
						if err != nil || icons == nil {
							return 0, fmt.Errorf("GetWorkItemIcons: %v", err)
						}
						return len(*icons), nil
					}),
					resource.TestCheckResourceAttr("data.betterado_workitem_icons.one", "id", "icon_clipboard"),
					resource.TestCheckResourceAttr("data.betterado_workitem_icons.one", "icons.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_workitem_icons.one", "icons.0.id", "icon_clipboard"),
					resource.TestCheckResourceAttrSet("data.betterado_workitem_icons.one", "icons.0.url"),
				),
			},
		},
	})
}
