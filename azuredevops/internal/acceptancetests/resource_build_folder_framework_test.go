//go:build (all || resource_build_folder_framework) && !exclude_resource_build_folder_framework

package acceptancetests

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// buildFolderStandingProject resolves the shared fixture project by name.
const buildFolderStandingProject = `
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}
`

// TestAccBuildFolder_Framework_basic exercises betterado_build_folder end to end:
//
//  1. apply with a non-default description; read back the ID (<project_id>/<path>)
//     and the server-computed audit fields (created_by, created_on, last_changed_by,
//     last_changed_date) and compare them with the REST answer
//  2. idempotency — re-plan produces no diff
//  3. update — description and path change; the ID follows the path and the
//     last-changed fields are populated again
//  4. import by "<project_id>/<path>"
//  5. destroy — the folder is gone from the API
//
// It uses the shared fixture project so no project is created.
func TestAccBuildFolder_Framework_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_build_folder.fw_test"
	path := `\AccTestFW-` + name
	updatedPath := `\AccTestFW-` + name + `-renamed`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderFrameworkDestroyed(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildFolderFramework(name, path, "Acceptance test framework build folder"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "path", path),
					resource.TestCheckResourceAttr(tfNode, "description", "Acceptance test framework build folder"),
					checkBuildFolderFrameworkID(tfNode),
					resource.TestCheckResourceAttrSet(tfNode, "created_by.display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfNode, "last_changed_by.display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "last_changed_date"),
					checkBuildFolderFrameworkAuditMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclBuildFolderFramework(name, path, "Acceptance test framework build folder"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildFolderFramework(name, updatedPath, "Updated description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "path", updatedPath),
					resource.TestCheckResourceAttr(tfNode, "description", "Updated description"),
					checkBuildFolderFrameworkID(tfNode),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfNode, "last_changed_by.display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "last_changed_date"),
					checkBuildFolderFrameworkAuditMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclBuildFolderFramework(name, updatedPath, "Updated description"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importBuildFolderID(tfNode),
				ImportStateVerify: true,
			},
		},
	})
}

func hclBuildFolderFramework(name, path, description string) string {
	return buildFolderStandingProject + fmt.Sprintf(`
resource "betterado_build_folder" "fw_test" {
  project_id  = data.betterado_project.project.id
  path        = %[2]q
  description = %[3]q
}
`, name, path, description)
}

// checkBuildFolderFrameworkID asserts the resource ID is "<project_id>/<path>".
func checkBuildFolderFrameworkID(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", tfNode)
		}
		want := res.Primary.Attributes["project_id"] + "/" + res.Primary.Attributes["path"]
		if got := res.Primary.ID; got != want {
			return fmt.Errorf("id = %q, want %q", got, want)
		}
		return nil
	}
}

// checkBuildFolderFrameworkDestroyed verifies, against the API, that every build
// folder the test created is gone after destroy.
func checkBuildFolderFrameworkDestroyed() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkBuildFolderFrameworkDestroyed: build client: %w", err)
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_build_folder" {
				continue
			}
			projectID := res.Primary.Attributes["project_id"]
			path := res.Primary.Attributes["path"]
			if err := testutils.EventuallyGone(func() error {
				folders, err := clients.BuildClient.GetFolders(clients.Ctx, build.GetFoldersArgs{
					Project: &projectID,
					Path:    &path,
				})
				if err != nil {
					if utils.ResponseWasNotFound(err) {
						return nil
					}
					return fmt.Errorf("reading build folder %q: %w", path, err)
				}
				if folders != nil {
					for _, f := range *folders {
						if f.Path != nil && strings.EqualFold(*f.Path, path) {
							return fmt.Errorf("build folder %q still exists after destroy", path)
						}
					}
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
}

// checkBuildFolderFrameworkAuditMatchesAPI GETs the folder from the service, asserts
// the audit attributes in state equal what the service reports, and captures the
// response as live evidence.
func checkBuildFolderFrameworkAuditMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", tfNode)
		}
		path := res.Primary.Attributes["path"]
		projectID := res.Primary.Attributes["project_id"]

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		folders, err := clients.BuildClient.GetFolders(clients.Ctx, build.GetFoldersArgs{
			Project: &projectID,
			Path:    &path,
		})
		if err != nil {
			return fmt.Errorf("reading build folder %q: %w", path, err)
		}
		var folder *build.Folder
		for i := range *folders {
			if (*folders)[i].Path != nil && strings.EqualFold(*(*folders)[i].Path, path) {
				folder = &(*folders)[i]
			}
		}
		if folder == nil {
			return fmt.Errorf("build folder %q not returned by the API", path)
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		apiURL := fmt.Sprintf("%s/%s/_apis/build/folders/%s?api-version=7.1-preview.2",
			orgURL, projectID, url.PathEscape(strings.TrimPrefix(path, `\`)))
		_ = testutils.CaptureLiveEvidence("acceptance-resource-build_folder", apiURL, folder)

		attrs := res.Primary.Attributes
		if folder.CreatedBy == nil || folder.CreatedBy.DisplayName == nil {
			return fmt.Errorf("the API reports no createdBy for %q", path)
		}
		if got, want := attrs["created_by.display_name"], *folder.CreatedBy.DisplayName; got != want {
			return fmt.Errorf("created_by.display_name = %q, API says %q", got, want)
		}
		if folder.CreatedOn == nil || folder.LastChangedDate == nil || folder.LastChangedBy == nil || folder.LastChangedBy.DisplayName == nil {
			return fmt.Errorf("the API reports incomplete audit fields for %q", path)
		}
		if got, want := attrs["last_changed_by.display_name"], *folder.LastChangedBy.DisplayName; got != want {
			return fmt.Errorf("last_changed_by.display_name = %q, API says %q", got, want)
		}
		if got, want := attrs["created_on"], folder.CreatedOn.Time.UTC().Format(time.RFC3339); got != want {
			return fmt.Errorf("created_on = %q, API says %q", got, want)
		}
		if got, want := attrs["last_changed_date"], folder.LastChangedDate.Time.UTC().Format(time.RFC3339); got != want {
			return fmt.Errorf("last_changed_date = %q, API says %q", got, want)
		}
		return nil
	}
}
