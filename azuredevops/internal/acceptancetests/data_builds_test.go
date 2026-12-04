//go:build (all || data_builds) && !exclude_data_builds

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

// dataBuildsTagLatestBuild adds a tag to the newest build of the named definition, so the test
// can select exactly that build with tag_filters.
func dataBuildsTagLatestBuild(t *testing.T, projectID, definitionName, tag string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("dataBuildsTagLatestBuild: client: %v", err)
	}
	defs, err := clients.BuildClient.GetDefinitions(clients.Ctx, build.GetDefinitionsArgs{Project: &projectID, Name: &definitionName})
	if err != nil || defs == nil || len(defs.Value) != 1 || defs.Value[0].Id == nil {
		t.Fatalf("dataBuildsTagLatestBuild: looking up definition %q: %v (%v)", definitionName, err, defs)
	}
	top := 1
	builds, err := clients.BuildClient.GetBuilds(clients.Ctx, build.GetBuildsArgs{
		Project: &projectID, Definitions: &[]int{*defs.Value[0].Id}, Top: &top,
	})
	if err != nil || builds == nil || len(builds.Value) != 1 || builds.Value[0].Id == nil {
		t.Fatalf("dataBuildsTagLatestBuild: listing builds of %q: %v (%v)", definitionName, err, builds)
	}
	if _, err := clients.BuildClient.AddBuildTag(clients.Ctx, build.AddBuildTagArgs{
		Project: &projectID, BuildId: builds.Value[0].Id, Tag: &tag,
	}); err != nil {
		t.Fatalf("dataBuildsTagLatestBuild: tagging build %d: %v", *builds.Value[0].Id, err)
	}
}

// dataBuildsCaptureEvidence GETs the definition's builds live and persists the response.
func dataBuildsCaptureEvidence(dsNode string) resource.TestCheckFunc {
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
		top := 5
		builds, err := clients.BuildClient.GetBuilds(clients.Ctx, build.GetBuildsArgs{Project: converter.String(projectID), Top: &top})
		if err != nil || builds == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/build/builds?api-version=7.1&$top=5", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-builds", url, builds)
		return nil
	}
}

// TestAccDataBuilds_filters lists the builds of one definition. Step 1 has no build yet, so the
// list is empty. Step 2 queues a build, cancels it and tags it; the data source then finds that
// one build through every filter the test sets, with its fields.
func TestAccDataBuilds_filters(t *testing.T) {
	name := testutils.GenerateResourceName()
	tag := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	ds := "data.betterado_builds.test"
	def := "betterado_build_definition.runs"

	hcl := fmt.Sprintf(`
resource "betterado_build_definition" "runs" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}

data "betterado_builds" "test" {
  project_id     = %[1]q
  definition_ids = [betterado_build_definition.runs.id]
  tag_filters    = [%[4]q]
  status_filter  = "completed"
  result_filter  = "canceled"
  reason_filter  = "manual"
  min_time       = "2000-01-01T00:00:00Z"
  query_order    = "finishTimeDescending"
  top            = 5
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
					resource.TestCheckResourceAttr(ds, "builds.#", "0"),
				),
			},
			{
				// The refresh before this step's plan reads the build the PreConfig left.
				PreConfig: func() {
					runAndCancelBuild(t, fixture, name)
					dataBuildsTagLatestBuild(t, fixture.ProjectID, name, tag)
				},
				Config: hcl,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "builds.#", "1"),
					resource.TestCheckResourceAttrSet(ds, "builds.0.id"),
					resource.TestCheckResourceAttrSet(ds, "builds.0.build_number"),
					resource.TestCheckResourceAttr(ds, "builds.0.status", "completed"),
					resource.TestCheckResourceAttr(ds, "builds.0.result", "canceled"),
					resource.TestCheckResourceAttr(ds, "builds.0.reason", "manual"),
					resource.TestCheckResourceAttrPair(ds, "builds.0.definition_id", def, "id"),
					resource.TestCheckResourceAttr(ds, "builds.0.definition_name", name),
					resource.TestCheckResourceAttr(ds, "builds.0.project_id", fixture.ProjectID),
					resource.TestCheckResourceAttrSet(ds, "builds.0.queue_time"),
					resource.TestCheckResourceAttrSet(ds, "builds.0.finish_time"),
					resource.TestCheckResourceAttrSet(ds, "builds.0.source_branch"),
					resource.TestCheckResourceAttrSet(ds, "builds.0.requested_for"),
					resource.TestCheckResourceAttr(ds, "builds.0.tags.#", "1"),
					resource.TestCheckResourceAttr(ds, "builds.0.tags.0", tag),
					resource.TestCheckResourceAttr(ds, "builds.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(ds, "builds.0.repository_type", "TfsGit"),
					dataBuildsCaptureEvidence(ds),
				),
			},
			{Config: hcl, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
