//go:build (all || data_team_iteration) && !exclude_data_team_iteration

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTeamIterationDataSource_basic reads an iteration a new team has added and compares
// each attribute with the service.
func TestAccTeamIterationDataSource_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	futureName := testutils.GenerateResourceName()
	currentName := testutils.GenerateResourceName()
	future, current := teamIterationAccDates()
	tf := "data.betterado_team_iteration.test"
	config := teamIterationAccFixture(teamName, futureName, currentName, future, current) + `
resource "betterado_team_iteration" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = betterado_team.test.id
  iteration_id = betterado_iteration.current.id
}

data "betterado_team_iteration" "test" {
  project_id   = betterado_team_iteration.test.project_id
  team_id      = betterado_team_iteration.test.team_id
  iteration_id = betterado_team_iteration.test.iteration_id
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "betterado_iteration.current", "id"),
					resource.TestCheckResourceAttr(tf, "name", currentName),
					resource.TestCheckResourceAttrSet(tf, "path"),
					resource.TestCheckResourceAttr(tf, "start_date", current[0]),
					resource.TestCheckResourceAttr(tf, "finish_date", current[1]),
					resource.TestCheckResourceAttr(tf, "time_frame", "current"),
					func(s *terraform.State) error {
						ds, ok := s.RootModule().Resources[tf]
						if !ok {
							return fmt.Errorf("data source %s not found in state", tf)
						}
						got, url, err := teamIterationAccLive(s, "betterado_team_iteration.test")
						if err != nil {
							return err
						}
						_ = testutils.CaptureLiveEvidence("acceptance-data-team-iteration", url, got)
						if got.Name == nil || *got.Name != ds.Primary.Attributes["name"] {
							return fmt.Errorf("live name = %v, data source name = %q", got.Name, ds.Primary.Attributes["name"])
						}
						if got.Path == nil || *got.Path != ds.Primary.Attributes["path"] {
							return fmt.Errorf("live path = %v, data source path = %q", got.Path, ds.Primary.Attributes["path"])
						}
						if got.Attributes == nil || got.Attributes.TimeFrame == nil || string(*got.Attributes.TimeFrame) != ds.Primary.Attributes["time_frame"] {
							return fmt.Errorf("live attributes = %+v, data source time_frame = %q", got.Attributes, ds.Primary.Attributes["time_frame"])
						}
						return nil
					},
				),
			},
		},
	})
}
