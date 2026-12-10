//go:build (all || data_team_iterations) && !exclude_data_team_iterations

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccTeamIterationsDataSource_basic lists the iterations of the fixture project's default team
// without a filter and with the time frame "current", and compares each list with the service. The
// first step reads the unfiltered list, the second adds the filter (a value other than the default).
func TestAccTeamIterationsDataSource_basic(t *testing.T) {
	all := "data.betterado_team_iterations.all"
	current := "data.betterado_team_iterations.current"
	allOnly := boardListsAccFixture() + `
data "betterado_team_iterations" "all" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}
`
	withFilter := allOnly + `
data "betterado_team_iterations" "current" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  timeframe  = "current"
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: allOnly,
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(all, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttrSet(all, "iterations.0.id"),
					resource.TestCheckResourceAttrSet(all, "iterations.0.name"),
					resource.TestCheckResourceAttrSet(all, "iterations.0.path"),
					resource.TestCheckResourceAttrSet(all, "iterations.0.time_frame"),
					teamIterationsAccCheckMatchesService(all, ""),
				),
			},
			{
				Config: withFilter,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(current, "timeframe", "current"),
					resource.TestCheckResourceAttr(current, "iterations.0.time_frame", "current"),
					teamIterationsAccCheckMatchesService(current, "current"),
					teamIterationsAccCheckMatchesService(all, ""),
				),
			},
			{
				Config:             withFilter,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccTeamIterationsDataSource_invalidTimeframe expects a time frame the service does not
// accept to be refused before any call.
func TestAccTeamIterationsDataSource_invalidTimeframe(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: boardListsAccFixture() + `
data "betterado_team_iterations" "past" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  timeframe  = "past"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Attribute timeframe value must be one of`),
			},
		},
	})
}

// teamIterationsAccCheckMatchesService compares the iterations of the data source with the
// service's answer for the same team and time frame.
func teamIterationsAccCheckMatchesService(tfNode, timeframe string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := boardListsAccAttrs(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := boardListsAccClient()
		if err != nil {
			return err
		}
		args := adowork.GetTeamIterationsArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
		}
		query := ""
		if timeframe != "" {
			args.Timeframe = converter.String(timeframe)
			query = "$timeframe=" + timeframe + "&"
		}
		live, err := clients.WorkClient.GetTeamIterations(context.Background(), args)
		if err != nil {
			return fmt.Errorf("reading the iterations: %w", err)
		}
		if live == nil || len(*live) == 0 {
			return fmt.Errorf("the service returned no iterations")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-team-iterations",
			boardListsAccURL(attrs["project_id"]+"/"+attrs["team_id"]+"/_apis/work/teamsettings/iterations?"+query+"api-version=7.1-preview.1"), live)
		if got := attrs["iterations.#"]; got != strconv.Itoa(len(*live)) {
			return fmt.Errorf("state lists %s iterations, the service returns %d", got, len(*live))
		}
		for i, it := range *live {
			if it.Id == nil || it.Name == nil || it.Path == nil {
				return fmt.Errorf("the service returned an iteration without an id, name or path: %+v", it)
			}
			prefix := fmt.Sprintf("iterations.%d.", i)
			for attribute, want := range map[string]string{"id": it.Id.String(), "name": *it.Name, "path": *it.Path} {
				if got := attrs[prefix+attribute]; got != want {
					return fmt.Errorf("%s%s is %q, the service returns %q", prefix, attribute, got, want)
				}
			}
			if it.Attributes != nil && it.Attributes.TimeFrame != nil {
				if got := attrs[prefix+"time_frame"]; got != string(*it.Attributes.TimeFrame) {
					return fmt.Errorf("%stime_frame is %q, the service returns %q", prefix, got, *it.Attributes.TimeFrame)
				}
			}
			if it.Attributes != nil && it.Attributes.StartDate != nil && !it.Attributes.StartDate.Time.IsZero() {
				if got := attrs[prefix+"start_date"]; got != it.Attributes.StartDate.Time.UTC().Format("2006-01-02T15:04:05Z") {
					return fmt.Errorf("%sstart_date is %q, the service returns %v", prefix, got, it.Attributes.StartDate.Time)
				}
			}
		}
		return nil
	}
}
