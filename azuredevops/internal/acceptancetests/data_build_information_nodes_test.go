//go:build (all || data_build_information_nodes) && !exclude_data_build_information_nodes

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildrunextras"
)

func hclBuildInformationNodes(buildID int) string {
	return build05AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_information_nodes" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
}
`, buildID)
}

// TestAccBuildInformationNodesDataSource_basic reads the information nodes of a completed run of
// the shared fixture project and compares every node with the API's own answer.
func TestAccBuildInformationNodesDataSource_basic(t *testing.T) {
	buildID := build05AccCompletedRun(t)
	tf := "data.betterado_build_information_nodes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildInformationNodes(buildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "build_id", strconv.Itoa(buildID)),
					resource.TestCheckResourceAttrSet(tf, "id"),
					checkBuildInformationNodesMatchAPI(tf, buildID),
				),
			},
			{
				Config:             hclBuildInformationNodes(buildID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkBuildInformationNodesMatchAPI compares the data source with the Details route.
func checkBuildInformationNodesMatchAPI(tfNode string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		want, err := clients.BuildRunExtrasClient.GetInformationNodes(context.Background(), buildrunextras.GetInformationNodesArgs{
			Project: converter.String(SharedFixtureProjectName),
			BuildID: converter.Int(buildID),
		})
		if err != nil {
			return fmt.Errorf("reading the information nodes of build %d: %w", buildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-information-nodes",
			fmt.Sprintf("%s/%s/_apis/build/Builds/%d/Details?api-version=7.1", build05AccOrgURL(), SharedFixtureProjectName, buildID), want)
		if want == nil {
			return fmt.Errorf("the API returned no nodes value for build %d", buildID)
		}
		if err := build05AccCheckAttr(s, tfNode, "nodes.#", strconv.Itoa(len(*want))); err != nil {
			return err
		}
		for i, n := range *want {
			pairs := map[string]string{}
			if n.NodeId != nil {
				pairs["node_id"] = strconv.Itoa(*n.NodeId)
			}
			if n.ParentId != nil {
				pairs["parent_id"] = strconv.Itoa(*n.ParentId)
			}
			if n.Type != nil {
				pairs["type"] = *n.Type
			}
			if n.LastModifiedBy != nil {
				pairs["last_modified_by"] = *n.LastModifiedBy
			}
			if n.LastModifiedDate != nil {
				pairs["last_modified_date"] = n.LastModifiedDate.Time.UTC().Format(time.RFC3339Nano)
			}
			if n.Fields != nil {
				pairs["fields.%"] = strconv.Itoa(len(*n.Fields))
				for k, v := range *n.Fields {
					pairs["fields."+k] = v
				}
			}
			for key, v := range pairs {
				if err := build05AccCheckAttr(s, tfNode, fmt.Sprintf("nodes.%d.%s", i, key), v); err != nil {
					return err
				}
			}
		}
		return nil
	}
}
