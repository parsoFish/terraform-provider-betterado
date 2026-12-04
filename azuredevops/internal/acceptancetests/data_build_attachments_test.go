//go:build (all || data_build_attachments) && !exclude_data_build_attachments

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build04AccAttachmentType is the attachment type that pipeline runs upload their markdown summaries as.
const build04AccAttachmentType = "Distributedtask.Core.Summary"

func hclBuildAttachmentsDataSource(buildID int) string {
	return build04AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_attachments" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
  type       = %q
}

data "betterado_build_attachments" "none" {
  project_id = data.betterado_project.fixture.id
  build_id   = %[1]d
  type       = "test-acc-no-such-type"
}
`, buildID, build04AccAttachmentType)
}

// TestAccBuildAttachmentsDataSource_basic reads the attachments of a completed run of the fixture
// project by type, and checks them against the service's own answer. A type no task uploaded reads
// as an empty list.
func TestAccBuildAttachmentsDataSource_basic(t *testing.T) {
	runs := build04AccCompletedRuns(t)
	buildID := *runs[0].Id
	ds := "data.betterado_build_attachments.test"
	none := "data.betterado_build_attachments.none"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildAttachmentsDataSource(buildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(ds, "id", regexp.MustCompile(fmt.Sprintf(`/%d/%s$`, buildID, regexp.QuoteMeta(build04AccAttachmentType)))),
					resource.TestCheckResourceAttrSet(ds, "attachments.#"),
					resource.TestCheckResourceAttr(none, "attachments.#", "0"),
					checkBuildAttachmentsMatchAPI(ds, buildID),
				),
			},
			{
				Config:             hclBuildAttachmentsDataSource(buildID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkBuildAttachmentsMatchAPI(tfNode string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.BuildClient.GetAttachments(clients.Ctx, build.GetAttachmentsArgs{
			Project: converter.String(SharedFixtureProjectName), BuildId: converter.Int(buildID), Type: converter.String(build04AccAttachmentType),
		})
		if err != nil {
			return fmt.Errorf("reading the attachments of build %d: %w", buildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-attachments",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/attachments/%s?api-version=7.1-preview.2", build04AccOrgURL(), SharedFixtureProjectName, buildID, build04AccAttachmentType), list)
		checks := []resource.TestCheckFunc{resource.TestCheckResourceAttr(tfNode, "attachments.#", fmt.Sprint(len(*list)))}
		for i, a := range *list {
			checks = append(checks,
				resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("attachments.%d.name", i), *a.Name),
				resource.TestCheckResourceAttrSet(tfNode, fmt.Sprintf("attachments.%d.url", i)))
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}
