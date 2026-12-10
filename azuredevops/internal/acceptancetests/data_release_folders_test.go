//go:build (all || data_release_folders) && !exclude_data_release_folders

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccDataReleaseFolders_Basic creates a release folder with two sub-folders in the shared
// project and lists them through data.betterado_release_folders.
//
//  1. ascending: the listing of the project carries the folders with their description and is
//     ordered by path ascending; a path restricts the listing to the folder at that path.
//  2. idempotency: a re-plan produces no diff.
//  3. update: query_order = "descending" reverses the order of the same folders.
//  4. destroy: every folder created by the test is gone.
func TestAccDataReleaseFolders_Basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := SharedReleaseFixture(t)
	tfDataNode := "data.betterado_release_folders.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseFoldersDataDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseFolders(name, fixture, "ascending"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "query_order", "ascending"),
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					checkReleaseFoldersDataListing(tfDataNode, name, false),
					checkReleaseFoldersDataPathListing("data.betterado_release_folders.exact", name),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseFolders(name, fixture, "ascending"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the descending order reverses the listing.
			{
				Config: hclDataReleaseFolders(name, fixture, "descending"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "query_order", "descending"),
					checkReleaseFoldersDataListing(tfDataNode, name, true),
				),
			},
		},
	})
}

// checkReleaseFoldersDataListing asserts the data source lists the folders created by the test with
// their description, orders them as asked, and agrees with the API. Other tests create and delete
// folders in the shared project at the same time, so only the folders of this test are compared.
func checkReleaseFoldersDataListing(tfDataNode, name string, descending bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		count, err := strconv.Atoi(ds.Primary.Attributes["folders.#"])
		if err != nil {
			return fmt.Errorf("folders.#: %w", err)
		}
		mine := map[string]string{
			releaseFoldersDataPath(name, ""):  "Parent of the listed folders",
			releaseFoldersDataPath(name, "a"): "Listed by acceptance test a",
			releaseFoldersDataPath(name, "b"): "Listed by acceptance test b",
		}
		var listed []string
		for i := 0; i < count; i++ {
			path := ds.Primary.Attributes[fmt.Sprintf("folders.%d.path", i)]
			want, isMine := mine[path]
			if !isMine {
				continue
			}
			if got := ds.Primary.Attributes[fmt.Sprintf("folders.%d.description", i)]; got != want {
				return fmt.Errorf("folder %q description = %q, want %q", path, got, want)
			}
			if ds.Primary.Attributes[fmt.Sprintf("folders.%d.created_by", i)] == "" || ds.Primary.Attributes[fmt.Sprintf("folders.%d.created_on", i)] == "" {
				return fmt.Errorf("folder %q lacks created_by or created_on", path)
			}
			listed = append(listed, path)
		}
		expected := []string{releaseFoldersDataPath(name, ""), releaseFoldersDataPath(name, "a"), releaseFoldersDataPath(name, "b")}
		if descending {
			expected = []string{expected[2], expected[1], expected[0]}
		}
		if strings.Join(listed, "|") != strings.Join(expected, "|") {
			return fmt.Errorf("the test's folders are listed as %v, want %v (descending=%v)", listed, expected, descending)
		}

		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := ds.Primary.Attributes["project_id"]
		order := releaseapi.FolderPathQueryOrderValues.Ascending
		if descending {
			order = releaseapi.FolderPathQueryOrderValues.Descending
		}
		folders, err := clients.ReleaseClient.GetFolders(context.Background(), releaseapi.GetFoldersArgs{Project: &projectID, QueryOrder: &order})
		if err != nil {
			return err
		}
		if folders == nil {
			return fmt.Errorf("the API lists no folder of project %s", projectID)
		}
		var fromAPI []string
		for _, folder := range *folders {
			if folder.Path != nil {
				if _, isMine := mine[*folder.Path]; isMine {
					fromAPI = append(fromAPI, *folder.Path)
				}
			}
		}
		if strings.Join(fromAPI, "|") != strings.Join(listed, "|") {
			return fmt.Errorf("the API orders the test's folders as %v, the data source as %v", fromAPI, listed)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/folders?queryOrder=%s&api-version=7.1", releaseFoldersDataVsrmURL(), projectID, order)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-folders", url, folders)
		return nil
	}
}

// checkReleaseFoldersDataPathListing asserts that a path restricts the listing to the folder at
// that path, as the service answers it.
func checkReleaseFoldersDataPathListing(tfDataNode, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := ds.Primary.Attributes["project_id"]
		path := releaseFoldersDataPath(name, "")
		folders, err := clients.ReleaseClient.GetFolders(context.Background(), releaseapi.GetFoldersArgs{Project: &projectID, Path: &path})
		if err != nil {
			return err
		}
		var fromAPI []string
		if folders != nil {
			for _, folder := range *folders {
				if folder.Path != nil {
					fromAPI = append(fromAPI, *folder.Path)
				}
			}
		}
		count, err := strconv.Atoi(ds.Primary.Attributes["folders.#"])
		if err != nil {
			return fmt.Errorf("folders.#: %w", err)
		}
		var listed []string
		for i := 0; i < count; i++ {
			listed = append(listed, ds.Primary.Attributes[fmt.Sprintf("folders.%d.path", i)])
		}
		if strings.Join(listed, "|") != strings.Join(fromAPI, "|") {
			return fmt.Errorf("path %q: the data source lists %v, the API %v", path, listed, fromAPI)
		}
		if len(listed) != 1 || listed[0] != path {
			return fmt.Errorf("path %q: the listing is %v, want the folder itself only", path, listed)
		}
		return nil
	}
}

// checkReleaseFoldersDataDestroyed asserts the folders created by the test are gone. The service
// can still list a deleted folder for a few seconds, so the check retries.
func checkReleaseFoldersDataDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_folder" {
			continue
		}
		path := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			folders, err := clients.ReleaseClient.GetFolders(context.Background(), releaseapi.GetFoldersArgs{Project: &projectID, Path: &path})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if folders != nil {
				for _, folder := range *folders {
					if folder.Path != nil && strings.EqualFold(*folder.Path, path) {
						return fmt.Errorf("release folder %q still exists after destroy", path)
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

func releaseFoldersDataVsrmURL() string {
	return strings.Replace(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "//dev.azure.com", "//vsrm.dev.azure.com", 1)
}

// releaseFoldersDataPath is the path of the parent folder (empty suffix) or one of its sub-folders.
func releaseFoldersDataPath(name, suffix string) string {
	parent := "\\FoldersTest-" + name
	if suffix == "" {
		return parent
	}
	return parent + "\\" + suffix
}

func hclDataReleaseFolders(name string, fixture SharedFixtureResult, queryOrder string) string {
	return fmt.Sprintf(`
resource "betterado_release_folder" "parent" {
  project_id  = %[2]q
  path        = "\\FoldersTest-%[1]s"
  description = "Parent of the listed folders"
}

resource "betterado_release_folder" "a" {
  project_id  = %[2]q
  path        = "${betterado_release_folder.parent.path}\\a"
  description = "Listed by acceptance test a"
}

resource "betterado_release_folder" "b" {
  project_id  = %[2]q
  path        = "${betterado_release_folder.parent.path}\\b"
  description = "Listed by acceptance test b"
}

data "betterado_release_folders" "test" {
  project_id  = %[2]q
  query_order = %[3]q

  depends_on = [betterado_release_folder.a, betterado_release_folder.b]
}

data "betterado_release_folders" "exact" {
  project_id = %[2]q
  path       = betterado_release_folder.parent.path

  depends_on = [betterado_release_folder.a, betterado_release_folder.b]
}
`, name, fixture.ProjectID, queryOrder)
}
