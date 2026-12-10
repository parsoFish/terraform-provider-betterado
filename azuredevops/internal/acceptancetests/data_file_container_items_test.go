//go:build (all || data_file_container_items) && !exclude_data_file_container_items

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/filecontainers"
)

const fileContainerItemsEvidenceLabel = "acceptance-data-file-container-items"

// fileContainerItemsFixture finds a container of the shared fixture project that
// holds items, preferring the oldest, whose items no longer change.
func fileContainerItemsFixture(t *testing.T) (scope string, container filecontainers.Container) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	scope = censusLongtail01SharedProjectID(t)
	containers, err := clients.FileContainersClient.ListContainers(context.Background(), filecontainers.ListContainersArgs{Scope: scope})
	if err != nil {
		t.Fatalf("listing the containers of the shared fixture project: %v", err)
	}
	for _, c := range containers {
		items, err := clients.FileContainersClient.ListItems(context.Background(), filecontainers.ListItemsArgs{ContainerID: c.ID, Scope: scope})
		if err != nil {
			continue
		}
		if len(items) > 0 && (container.ID == 0 || c.ID < container.ID) {
			container = c
		}
	}
	if container.ID == 0 {
		t.Skip("no file container of the shared fixture project holds an item")
	}
	return scope, container
}

// TestAccDataFileContainerItems_list lists the items of one container of the
// shared fixture project, in full and shallow, and compares both lists with what
// the API returns.
func TestAccDataFileContainerItems_list(t *testing.T) {
	if os.Getenv("TF_ACC") != "" {
		preCheckGitRepository(t)
	}
	scope, container := fileContainerItemsFixture(t)
	full := "data.betterado_file_container_items.full"
	shallow := "data.betterado_file_container_items.shallow"
	config := fmt.Sprintf(`
data "betterado_file_container_items" "full" {
  container_id          = %[1]d
  scope                 = %[2]q
  include_blob_metadata = true
}

data "betterado_file_container_items" "shallow" {
  container_id = %[1]d
  scope        = %[2]q
  is_shallow   = true
}
`, container.ID, scope)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkFileContainerItemsMatchTheAPI(full, container.ID, scope, false),
					checkFileContainerItemsMatchTheAPI(shallow, container.ID, scope, true),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func checkFileContainerItemsMatchTheAPI(node string, containerID uint64, scope string, shallow bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.FileContainersClient.ListItems(context.Background(), filecontainers.ListItemsArgs{ContainerID: containerID, Scope: scope, IsShallow: shallow, IncludeBlobMetadata: !shallow})
		if err != nil {
			return fmt.Errorf("listing file container items: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(fileContainerItemsEvidenceLabel,
			fmt.Sprintf("%s/_apis/resources/Containers/%d?scope=%s&api-version=7.1-preview.4", os.Getenv("AZDO_ORG_SERVICE_URL"), containerID, scope), found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got := attrs["items.#"]; got != strconv.Itoa(len(found)) {
			return fmt.Errorf("%s lists %s items, the API returns %d", node, got, len(found))
		}
		if len(found) == 0 {
			return fmt.Errorf("%s lists no item", node)
		}
		byPath := map[string]filecontainers.Item{}
		for _, i := range found {
			if i.Path != nil {
				byPath[*i.Path] = i
			}
		}
		for n := 0; n < len(found); n++ {
			path := attrs[fmt.Sprintf("items.%d.path", n)]
			item, ok := byPath[path]
			if !ok {
				return fmt.Errorf("%s lists item %q the API does not return", node, path)
			}
			if item.ItemType != nil && attrs[fmt.Sprintf("items.%d.item_type", n)] != *item.ItemType {
				return fmt.Errorf("%s item %q has another type than the API", node, path)
			}
			if attrs[fmt.Sprintf("items.%d.container_id", n)] != strconv.FormatUint(containerID, 10) {
				return fmt.Errorf("%s item %q is not of container %d", node, path, containerID)
			}
			if item.FileLength != nil && attrs[fmt.Sprintf("items.%d.file_length", n)] != strconv.FormatInt(*item.FileLength, 10) {
				return fmt.Errorf("%s item %q has another length than the API", node, path)
			}
			if !shallow && item.BlobMetadata != nil && attrs[fmt.Sprintf("items.%d.blob_metadata.artifact_id", n)] == "" {
				return fmt.Errorf("%s item %q has no blob metadata although it was requested", node, path)
			}
		}
		return nil
	}
}
