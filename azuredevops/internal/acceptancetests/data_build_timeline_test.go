//go:build (all || data_build_timeline) && !exclude_data_build_timeline

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildstagetimeline"
)

func hclBuildTimelineDataSource(buildID int, stage string) string {
	return build04AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_timeline" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %[1]d
}

data "betterado_build_timeline" "stage" {
  project_id = data.betterado_project.fixture.id
  build_id   = %[1]d
  stage_name = %[2]q
}

data "betterado_build_timeline" "by_id" {
  project_id  = data.betterado_project.fixture.id
  build_id    = %[1]d
  timeline_id = data.betterado_build_timeline.test.resolved_timeline_id
}

data "betterado_build_timeline" "stage_by_id" {
  project_id  = data.betterado_project.fixture.id
  build_id    = %[1]d
  timeline_id = data.betterado_build_timeline.test.resolved_timeline_id
  stage_name  = %[2]q
}
`, buildID, stage)
}

// TestAccBuildTimelineDataSource_basic reads the timeline of a completed run of the fixture
// project, and of one of its stages, and checks both against the service's own answer. Both are
// read again by the ID of the timeline, which the service serves on separate routes.
func TestAccBuildTimelineDataSource_basic(t *testing.T) {
	run, stage := build04AccStageRun(t, build04AccCompletedRuns(t))
	buildID := *run.Id
	ds := "data.betterado_build_timeline.test"
	stageDS := "data.betterado_build_timeline.stage"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildTimelineDataSource(buildID, stage),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(ds, "id", regexp.MustCompile(fmt.Sprintf(`/%d$`, buildID))),
					resource.TestMatchResourceAttr(stageDS, "id", regexp.MustCompile(fmt.Sprintf(`/%d/%s$`, buildID, regexp.QuoteMeta(stage)))),
					resource.TestCheckResourceAttrSet(ds, "resolved_timeline_id"),
					resource.TestCheckResourceAttrSet(ds, "latest_change_id"),
					resource.TestCheckResourceAttrSet(ds, "last_changed_on"),
					resource.TestCheckResourceAttrSet(ds, "records.0.id"),
					resource.TestCheckResourceAttrSet(ds, "records.0.type"),
					resource.TestCheckResourceAttrSet(ds, "records.0.state"),
					resource.TestCheckResourceAttrSet(ds, "records.0.start_time"),
					checkBuildTimelineHasStage(ds, stage),
					checkBuildTimelineMatchesAPI(ds, buildID),
					checkBuildStageTimelineMatchesAPI(stageDS, buildID, stage),
					resource.TestCheckResourceAttrPair("data.betterado_build_timeline.by_id", "records.#", ds, "records.#"),
					resource.TestCheckResourceAttrPair("data.betterado_build_timeline.by_id", "resolved_timeline_id", ds, "resolved_timeline_id"),
					resource.TestCheckResourceAttrPair("data.betterado_build_timeline.stage_by_id", "records.#", stageDS, "records.#"),
				),
			},
			{
				Config:             hclBuildTimelineDataSource(buildID, stage),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkBuildTimelineHasStage asserts that one of the records is the stage with that reference name.
func checkBuildTimelineHasStage(tfNode, stage string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		count, err := strconv.Atoi(rs.Primary.Attributes["records.#"])
		if err != nil {
			return fmt.Errorf("records.# of %s is not a number: %w", tfNode, err)
		}
		for i := 0; i < count; i++ {
			if rs.Primary.Attributes[fmt.Sprintf("records.%d.type", i)] == "Stage" && rs.Primary.Attributes[fmt.Sprintf("records.%d.ref_name", i)] == stage {
				return nil
			}
		}
		return fmt.Errorf("none of the %d records of %s is the stage %q", count, tfNode, stage)
	}
}

// checkBuildTimelineMatchesAPI compares the records the data source returns with the service's.
func checkBuildTimelineMatchesAPI(tfNode string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		timeline, err := clients.BuildClient.GetBuildTimeline(context.Background(), build.GetBuildTimelineArgs{
			Project: converter.String(SharedFixtureProjectName), BuildId: converter.Int(buildID),
		})
		if err != nil {
			return fmt.Errorf("reading the timeline of build %d: %w", buildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-timeline",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/timeline?api-version=7.1-preview.2", build04AccOrgURL(), SharedFixtureProjectName, buildID), timeline)
		if timeline.Records == nil {
			return fmt.Errorf("the service returned no records for build %d", buildID)
		}
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "records.#", fmt.Sprint(len(*timeline.Records))),
			resource.TestCheckResourceAttr(tfNode, "resolved_timeline_id", timeline.Id.String()),
			resource.TestCheckResourceAttr(tfNode, "latest_change_id", fmt.Sprint(*timeline.ChangeId)),
		)(s)
	}
}

// checkBuildStageTimelineMatchesAPI compares the stage records the data source returns with the
// service's, read through the same stage timeline route.
func checkBuildStageTimelineMatchesAPI(tfNode string, buildID int, stage string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		timeline, err := clients.BuildStageTimelineClient.GetStageTimeline(context.Background(), buildstagetimeline.GetStageTimelineArgs{
			Project: converter.String(SharedFixtureProjectName), BuildID: converter.Int(buildID), StageName: converter.String(stage),
		})
		if err != nil {
			return fmt.Errorf("reading the stage %q timeline of build %d: %w", stage, buildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-stage-timeline",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/Timeline/stages/%s?api-version=7.2-preview.1", build04AccOrgURL(), SharedFixtureProjectName, buildID, stage), timeline)
		if timeline.Records == nil || len(*timeline.Records) == 0 {
			return fmt.Errorf("the service returned no records for stage %q of build %d", stage, buildID)
		}
		return resource.TestCheckResourceAttr(tfNode, "records.#", fmt.Sprint(len(*timeline.Records)))(s)
	}
}
