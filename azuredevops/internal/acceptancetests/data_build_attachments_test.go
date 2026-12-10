//go:build (all || data_build_attachments) && !exclude_data_build_attachments

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

func hclBuildAttachmentsDataSource(repoName, pipelineName string) string {
	return build04AccRunHCL(repoName, pipelineName) + fmt.Sprintf(`
data "betterado_build" "latest" {
  project_id = data.betterado_project.fixture.id
  definition = betterado_build_definition.run.id
}

data "betterado_build_attachments" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = data.betterado_build.latest.build_id
  type       = %q
}

data "betterado_build_attachments" "none" {
  project_id = data.betterado_project.fixture.id
  build_id   = data.betterado_build.latest.build_id
  type       = "test-acc-no-such-type"
}
`, build04AccAttachmentType)
}

// TestAccBuildAttachmentsDataSource_basic creates a repository and a pipeline on it that uploads
// one attachment to its run, waits for the completed run, and reads the attachments of that run by
// type: the one the pipeline uploaded, checked against the service's own answer, and a type no task
// uploaded, which reads as an empty list.
func TestAccBuildAttachmentsDataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	repo, pipeline := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	var run build04AccRun
	ds := "data.betterado_build_attachments.test"
	none := "data.betterado_build_attachments.none"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild04AccRunFixtureDestroyed,
		Steps: []resource.TestStep{
			{
				Config: build04AccRunHCL(repo, pipeline),
				Check: resource.ComposeTestCheckFunc(
					build04AccAwaitRun(&run),
					build04AccAwaitAttachment(&run),
				),
			},
			{
				Config: hclBuildAttachmentsDataSource(repo, pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttr(ds, "attachments.#", "1"),
					resource.TestCheckResourceAttr(ds, "attachments.0.name", build04AccAttachmentName),
					resource.TestCheckResourceAttrSet(ds, "attachments.0.url"),
					resource.TestCheckResourceAttr(none, "attachments.#", "0"),
					checkBuildAttachmentsMatchAPI(ds, &run),
				),
			},
			{
				Config:             hclBuildAttachmentsDataSource(repo, pipeline),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkBuildAttachmentsMatchAPI(tfNode string, run *build04AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.BuildClient.GetAttachments(context.Background(), build.GetAttachmentsArgs{
			Project: converter.String(SharedFixtureProjectName), BuildId: converter.Int(run.BuildID), Type: converter.String(build04AccAttachmentType),
		})
		if err != nil {
			return fmt.Errorf("reading the attachments of build %d: %w", run.BuildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-attachments",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/attachments/%s?api-version=7.1-preview.2", build04AccOrgURL(), SharedFixtureProjectName, run.BuildID, build04AccAttachmentType), list)
		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(tfNode, "attachments.#", fmt.Sprint(len(*list))),
			resource.TestCheckResourceAttr(tfNode, "id", fmt.Sprintf("%s/%d/%s", s.RootModule().Resources["data.betterado_project.fixture"].Primary.ID, run.BuildID, build04AccAttachmentType)),
		}
		for i, a := range *list {
			checks = append(checks, resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("attachments.%d.name", i), *a.Name))
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

// build04AccAttachmentWait bounds how long the fixture waits for the service to list the attachment of
// a completed run.
const build04AccAttachmentWait = 3 * time.Minute

// build04AccAwaitAttachment makes the fixture ready: the run must have succeeded (a failed run uploads
// nothing) and the service must list the attachment the run uploaded. The service marks a run completed
// before its attachments are served, so a data source read straight after completion can see none; the
// test then asserts the data source against what the service lists.
func build04AccAwaitAttachment(run *build04AccRun) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if run.Result != string(build.BuildResultValues.Succeeded) {
			return fmt.Errorf("run %d of pipeline %d finished %q, want %q", run.BuildID, run.DefinitionID, run.Result, build.BuildResultValues.Succeeded)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		return retry.Until(context.Background(), retry.Options{
			What:    fmt.Sprintf("the service to list the %s attachment of build %d", build04AccAttachmentType, run.BuildID),
			Timeout: build04AccAttachmentWait,
			Stable:  2,
		}, func(ctx context.Context) (bool, error) {
			list, err := clients.BuildClient.GetAttachments(ctx, build.GetAttachmentsArgs{
				Project: converter.String(SharedFixtureProjectName), BuildId: converter.Int(run.BuildID), Type: converter.String(build04AccAttachmentType),
			})
			if err != nil {
				return false, fmt.Errorf("reading the attachments of build %d: %w", run.BuildID, err)
			}
			return list != nil && len(*list) > 0, nil
		})
	}
}
