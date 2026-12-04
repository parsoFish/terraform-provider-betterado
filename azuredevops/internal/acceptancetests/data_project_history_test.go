//go:build (all || data_project_history) && !exclude_data_project_history

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclProjectHistoryDataSource(projectName string) string {
	return fmt.Sprintf(`
data "betterado_project" "demo" {
  name = %q
}

data "betterado_project_history" "test" {
  min_revision = data.betterado_project.demo.revision
}
`, projectName)
}

// TestAccProjectHistory_DataSource_basic reads the project history from the
// shared fixture project's current revision and finds the project's own row.
func TestAccProjectHistory_DataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	_ = ResolveFixtureProjectID(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclProjectHistoryDataSource(SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.betterado_project_history.test", "projects.#"),
					func(s *terraform.State) error {
						project := s.RootModule().Resources["data.betterado_project.demo"]
						history := s.RootModule().Resources["data.betterado_project_history.test"]
						if project == nil || history == nil {
							return fmt.Errorf("project or history data source missing from state")
						}
						wantID, wantRevision := project.Primary.Attributes["id"], project.Primary.Attributes["revision"]
						if history.Primary.Attributes["min_revision"] != wantRevision {
							return fmt.Errorf("min_revision = %q, want %q", history.Primary.Attributes["min_revision"], wantRevision)
						}
						for key, value := range history.Primary.Attributes {
							if !strings.HasPrefix(key, "projects.") || !strings.HasSuffix(key, ".id") || value != wantID {
								continue
							}
							prefix := strings.TrimSuffix(key, ".id")
							if history.Primary.Attributes[prefix+".revision"] == wantRevision {
								url := fmt.Sprintf("%s/_apis/projecthistory?minRevision=%s", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), wantRevision)
								_ = testutils.CaptureLiveEvidence("acceptance-data-project-history", url, history.Primary.Attributes)
								return nil
							}
						}
						return fmt.Errorf("no history row of project %s at revision %s", wantID, wantRevision)
					},
				),
			},
		},
	})
}
