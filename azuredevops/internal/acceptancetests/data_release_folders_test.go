//go:build (all || data_release_folders) && !exclude_data_release_folders

package acceptancetests

import (
	"fmt"
	"os"
	"sort"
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
//  1. ascending: the listing carries the sub-folders with their description, and is ordered
//     by path ascending.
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

// checkReleaseFoldersDataListing asserts the data source lists both sub-folders created by the
// test with their description, in the requested order, and that the first folder matches the API.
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
		var paths []string
		descriptions := map[string]string{}
		for i := 0; i < count; i++ {
			path := ds.Primary.Attributes[fmt.Sprintf("folders.%d.path", i)]
			paths = append(paths, path)
			descriptions[path] = ds.Primary.Attributes[fmt.Sprintf("folders.%d.description", i)]
		}
		for _, suffix := range []string{"a", "b"} {
			want := releaseFoldersDataPath(name, suffix)
			got, found := descriptions[want]
			if !found {
				return fmt.Errorf("folder %q is not listed; listed: %v", want, paths)
			}
			if wantDescription := "Listed by acceptance test " + suffix; got != wantDescription {
				return fmt.Errorf("folder %q description = %q, want %q", want, got, wantDescription)
			}
		}
		if !sort.SliceIsSorted(paths, func(i, j int) bool {
			if descending {
				return strings.ToLower(paths[i]) > strings.ToLower(paths[j])
			}
			return strings.ToLower(paths[i]) < strings.ToLower(paths[j])
		}) {
			return fmt.Errorf("folders are not ordered (descending=%v): %v", descending, paths)
		}

		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := ds.Primary.Attributes["project_id"]
		parent := releaseFoldersDataPath(name, "")
		order := releaseapi.FolderPathQueryOrderValues.Ascending
		if descending {
			order = releaseapi.FolderPathQueryOrderValues.Descending
		}
		folders, err := clients.ReleaseClient.GetFolders(clients.Ctx, releaseapi.GetFoldersArgs{Project: &projectID, Path: &parent, QueryOrder: &order})
		if err != nil {
			return err
		}
		if folders == nil || len(*folders) != count {
			return fmt.Errorf("the API lists %v folders below %q, the data source %d", folders, parent, count)
		}
		if first := (*folders)[0].Path; first == nil || *first != paths[0] {
			return fmt.Errorf("first folder: the data source says %q, the API %v", paths[0], first)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/folders/%s?queryOrder=%s&api-version=7.1", releaseFoldersDataVsrmURL(), projectID, strings.TrimPrefix(parent, "\\"), order)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-folders", url, folders)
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
			folders, err := clients.ReleaseClient.GetFolders(clients.Ctx, releaseapi.GetFoldersArgs{Project: &projectID, Path: &path})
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
  path        = betterado_release_folder.parent.path
  query_order = %[3]q

  depends_on = [betterado_release_folder.a, betterado_release_folder.b]
}
`, name, fixture.ProjectID, queryOrder)
}
