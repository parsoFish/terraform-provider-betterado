//go:build (all || data_build_changes) && !exclude_data_build_changes

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildChangesDataSource(buildID int) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_changes" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
}
`, buildID)
}

func hclBuildChangesDataSourceRange(fromBuildID, toBuildID int) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_changes" "test" {
  project_id    = data.betterado_project.fixture.id
  from_build_id = %d
  to_build_id   = %d
}
`, fromBuildID, toBuildID)
}

func hclBuildChangesDataSourceTop(buildID, top int) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_changes" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
  top        = %d
}
`, buildID, top)
}

// TestAccBuildChangesDataSource_basic reads the changes of the fixture project's persistent run
// directly, then as the range from that run to itself (a range needs two runs of one pipeline,
// and the fixture pipeline has one; the range lookup of a run to itself returns that run's
// changes), and checks both against the API's own answer.
func TestAccBuildChangesDataSource_basic(t *testing.T) {
	run := build03AccFixtureRun(t)
	tf := "data.betterado_build_changes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildChangesDataSource(run.BuildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "changes.#", fmt.Sprint(run.ChangeCommits)),
					resource.TestCheckResourceAttrSet(tf, "changes.0.id"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.message"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.type"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.timestamp"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.author_display_name"),
					checkBuildChangesMatchAPI(tf, run.BuildID),
				),
			},
			{
				Config: hclBuildChangesDataSourceRange(run.BuildID, run.BuildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "changes.#", fmt.Sprint(run.ChangeCommits)),
					resource.TestCheckResourceAttrSet(tf, "changes.0.id"),
				),
			},
			{
				Config: hclBuildChangesDataSourceTop(run.BuildID, 1),
				Check:  resource.TestCheckResourceAttr(tf, "changes.#", "1"),
			},
		},
	})
}

// checkBuildChangesMatchAPI compares the first change the data source returns with the API's.
func checkBuildChangesMatchAPI(tfNode string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		gotID, err := build03AccAttr(s, tfNode, "changes.0.id")
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.BuildClient.GetBuildChanges(clients.Ctx, build.GetBuildChangesArgs{
			Project: converter.String(SharedFixtureProjectName),
			BuildId: converter.Int(buildID),
		})
		if err != nil {
			return fmt.Errorf("reading the changes of build %d: %w", buildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-changes",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/changes?api-version=7.1", build03AccOrgURL(), SharedFixtureProjectName, buildID), list)
		if len(list.Value) == 0 || list.Value[0].Id == nil || *list.Value[0].Id != gotID {
			return fmt.Errorf("the first change is %q, the API lists %v", gotID, list.Value)
		}
		return nil
	}
}
