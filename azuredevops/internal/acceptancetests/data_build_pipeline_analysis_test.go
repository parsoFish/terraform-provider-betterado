//go:build (all || data_build_pipeline_analysis) && !exclude_data_build_pipeline_analysis

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildrunextras"
)

// buildPipelineAnalysisBuildEnv names the build the test reads: a failed run of the shared fixture
// project, in an organisation and project that have pipeline failure analysis enabled.
const buildPipelineAnalysisBuildEnv = "AZDO_TEST_PIPELINE_ANALYSIS_BUILD_ID"

func hclBuildPipelineAnalysis(buildID int) string {
	return build05AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_pipeline_analysis" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
}
`, buildID)
}

// TestAccBuildPipelineAnalysisDataSource_basic reads the failure analysis of a failed run and
// compares both bodies with the routes' own answers. The service serves the routes only where
// pipeline failure analysis is enabled, so the test skips unless AZDO_TEST_PIPELINE_ANALYSIS_BUILD_ID
// names a run in such a project.
func TestAccBuildPipelineAnalysisDataSource_basic(t *testing.T) {
	build05AccEnabled(t)
	raw := os.Getenv(buildPipelineAnalysisBuildEnv)
	if raw == "" {
		t.Skipf("%s not set: no run with pipeline failure analysis to read", buildPipelineAnalysisBuildEnv)
	}
	buildID, err := strconv.Atoi(raw)
	if err != nil || buildID < 1 {
		t.Fatalf("%s must be a build ID, got %q", buildPipelineAnalysisBuildEnv, raw)
	}
	tf := "data.betterado_build_pipeline_analysis.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildPipelineAnalysis(buildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					checkBuildPipelineAnalysisMatchAPI(tf, buildID),
				),
			},
			{
				Config:             hclBuildPipelineAnalysis(buildID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkBuildPipelineAnalysisMatchAPI compares the data source with the two analyzer routes.
func checkBuildPipelineAnalysisMatchAPI(tfNode string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		args := buildrunextras.GetPipelineAnalysisArgs{Project: converter.String(SharedFixtureProjectName), BuildID: converter.Int(buildID)}
		analysis, analysisErr := clients.BuildRunExtrasClient.GetPipelineAnalysis(context.Background(), args)
		result, resultErr := clients.BuildRunExtrasClient.GetPipelineAnalysisResult(context.Background(), args)
		if analysisErr != nil && resultErr != nil {
			return fmt.Errorf("the service has no analysis for build %d: %v / %v", buildID, analysisErr, resultErr)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-pipeline-analysis",
			fmt.Sprintf("%s/%s/_apis/build/pipelineAnalyzer/%d?api-version=7.2-preview.1", build05AccOrgURL(), SharedFixtureProjectName, buildID), analysis)
		if analysisErr == nil {
			if err := build05AccCheckAttr(s, tfNode, "analysis_json", analysis); err != nil {
				return err
			}
		}
		if resultErr == nil {
			return build05AccCheckAttr(s, tfNode, "analysis_result_json", result)
		}
		return nil
	}
}
