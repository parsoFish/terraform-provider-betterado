//go:build (all || data_build_tags) && !exclude_data_build_tags

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// dataBuildTagsCaptureEvidence GETs the project's build tags live and persists the response.
func dataBuildTagsCaptureEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		tags, err := clients.BuildClient.GetTags(clients.Ctx, build.GetTagsArgs{Project: converter.String(projectID)})
		if err != nil || tags == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/build/tags?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-tags", url, tags)
		return nil
	}
}

// TestAccDataBuildTags_basic gives a build definition a tag no other object has, and reads the
// project's tags back: the tag is in the set.
func TestAccDataBuildTags_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tag := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	ds := "data.betterado_build_tags.test"

	hcl := fmt.Sprintf(`
resource "betterado_build_definition" "tagged" {
  project_id = %[1]q
  name       = %[2]q
  tags       = [%[4]q]

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}

data "betterado_build_tags" "test" {
  project_id = %[1]q
  depends_on = [betterado_build_definition.tagged]
}
`, fixture.ProjectID, name, fixture.RepoID, tag)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hcl,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", fixture.ProjectID),
					resource.TestCheckResourceAttr(ds, "project_id", fixture.ProjectID),
					resource.TestCheckTypeSetElemAttr(ds, "tags.*", tag),
					dataBuildTagsCaptureEvidence(ds),
				),
			},
			{Config: hcl, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
