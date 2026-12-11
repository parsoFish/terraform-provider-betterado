//go:build all || datasource_build_definition_framework

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBuildDefinition_Framework_DataSource exercises the framework data source
// data.betterado_build_definition via the mux provider:
//
//  1. apply — creates a betterado_build_definition (framework resource) + reads it back
//     via a data source block.
//  2. asserts name and id are set on the data source.
//  3. idempotency — re-plan produces no diff.
//
// Uses SharedReleaseFixture so no new ADO project is created — the org is at
// the 1000-project cap.
func TestAccBuildDefinition_Framework_DataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := SharedReleaseFixture(t)
	tfDataNode := "data.betterado_build_definition.fw_ds"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		Steps: []resource.TestStep{
			// Step 1: apply + read-back via data source.
			{
				Config: hclBuildDefinitionFrameworkDataSource(name, fixture.ProjectID, fixture.RepoID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					resource.TestCheckResourceAttr(tfDataNode, "name", name),
				),
			},
			// Step 2: idempotency — no perpetual diff.
			{
				Config:             hclBuildDefinitionFrameworkDataSource(name, fixture.ProjectID, fixture.RepoID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclBuildDefinitionFrameworkDataSource returns Terraform HCL that creates a
// betterado_build_definition resource and reads it back with a data source.
func hclBuildDefinitionFrameworkDataSource(name, projectID, repoID string) string {
	return fmt.Sprintf(`
resource "betterado_build_definition" "fw_ds_res" {
  project_id = %[2]q
  name       = %[1]q
  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "master"
    yml_path    = "azure-pipelines.yml"
  }
}

data "betterado_build_definition" "fw_ds" {
  project_id = %[2]q
  name       = betterado_build_definition.fw_ds_res.name
  depends_on = [betterado_build_definition.fw_ds_res]
}
`, name, projectID, repoID)
}
