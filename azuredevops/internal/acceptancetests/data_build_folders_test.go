//go:build (all || data_build_folders) && !exclude_data_build_folders

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// hclBuildFolders creates a folder and a folder below it, and lists the folders under the first
// one, in the given order (empty for the service's own).
func hclBuildFolders(name, order string) string {
	orderLine := ""
	if order != "" {
		orderLine = fmt.Sprintf("\n  query_order = %q", order)
	}
	return build05AccProjectHCL() + fmt.Sprintf(`
resource "betterado_build_folder" "parent" {
  project_id  = data.betterado_project.fixture.id
  path        = "\\AccTestBFS-%[1]s"
  description = "parent folder"
}

resource "betterado_build_folder" "child" {
  project_id  = data.betterado_project.fixture.id
  path        = "${betterado_build_folder.parent.path}\\Child"
  description = "child folder"
}

data "betterado_build_folders" "test" {
  project_id = data.betterado_project.fixture.id
  path       = betterado_build_folder.parent.path%[2]s
  depends_on = [betterado_build_folder.child]
}
`, name, orderLine)
}

// TestAccBuildFoldersDataSource_basic creates a folder with a child, lists the folders under the
// parent and compares each with the API's own list, checks the query order, and checks that the
// listing of a path no folder has is empty.
func TestAccBuildFoldersDataSource_basic(t *testing.T) {
	build05AccEnabled(t)
	name := testutils.GenerateResourceName()
	tf := "data.betterado_build_folders.test"
	parent := `\AccTestBFS-` + name

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFoldersDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildFolders(name, "folderAscending"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "folders.#", "2"),
					resource.TestCheckResourceAttr(tf, "folders.0.path", parent),
					resource.TestCheckResourceAttr(tf, "folders.0.description", "parent folder"),
					resource.TestCheckResourceAttr(tf, "folders.1.path", parent+`\Child`),
					resource.TestCheckResourceAttr(tf, "folders.1.description", "child folder"),
					resource.TestCheckResourceAttrSet(tf, "folders.1.created_on"),
					checkBuildFoldersMatchAPI(tf, parent, build.FolderQueryOrderValues.FolderAscending),
				),
			},
			{
				Config:             hclBuildFolders(name, "folderAscending"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildFolders(name, "folderDescending"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "folders.#", "2"),
					resource.TestCheckResourceAttr(tf, "folders.0.path", parent+`\Child`),
					resource.TestCheckResourceAttr(tf, "folders.1.path", parent),
					checkBuildFoldersMatchAPI(tf, parent, build.FolderQueryOrderValues.FolderDescending),
				),
			},
		},
	})
}

// checkBuildFoldersMatchAPI compares the data source with GetFolders for the same path and order.
func checkBuildFoldersMatchAPI(tfNode, path string, order build.FolderQueryOrder) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		want, err := clients.BuildClient.GetFolders(context.Background(), build.GetFoldersArgs{
			Project:    converter.String(SharedFixtureProjectName),
			Path:       converter.String(path),
			QueryOrder: &order,
		})
		if err != nil {
			return fmt.Errorf("reading the folders under %s: %w", path, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-folders",
			build05AccOrgURL()+"/"+SharedFixtureProjectName+"/_apis/build/folders/"+path+"?api-version=7.1-preview.2", want)
		if want == nil || len(*want) == 0 {
			return fmt.Errorf("the API lists no folder under %s", path)
		}
		if err := build05AccCheckAttr(s, tfNode, "folders.#", fmt.Sprint(len(*want))); err != nil {
			return err
		}
		for i, f := range *want {
			pairs := map[string]string{}
			if f.Path != nil {
				pairs["path"] = *f.Path
			}
			if f.Description != nil {
				pairs["description"] = *f.Description
			}
			if f.CreatedBy != nil && f.CreatedBy.DisplayName != nil {
				pairs["created_by_display_name"] = *f.CreatedBy.DisplayName
			}
			if f.CreatedOn != nil {
				pairs["created_on"] = f.CreatedOn.Time.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
			}
			for key, v := range pairs {
				if err := build05AccCheckAttr(s, tfNode, fmt.Sprintf("folders.%d.%s", i, key), v); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// checkBuildFoldersDestroyed asserts that no folder the test created is still served.
func checkBuildFoldersDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_build_folder" {
			continue
		}
		path, project := rs.Primary.Attributes["path"], rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			folders, getErr := clients.BuildClient.GetFolders(context.Background(), build.GetFoldersArgs{
				Project: converter.String(project),
				Path:    converter.String(path),
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("looking up folder %s: %w", path, getErr)
			}
			if folders != nil {
				for _, f := range *folders {
					if f.Path != nil && *f.Path == path {
						return fmt.Errorf("folder %s still exists after destroy", path)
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
