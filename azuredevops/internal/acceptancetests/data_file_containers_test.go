//go:build (all || data_file_containers) && !exclude_data_file_containers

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

const fileContainersEvidenceLabel = "acceptance-data-file-containers"

// fileContainersFixture returns the scope of the shared fixture project and the
// oldest container in it, which stays while builds come and go.
func fileContainersFixture(t *testing.T) (scope string, oldest filecontainers.Container) {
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
	if len(containers) == 0 {
		t.Skip("the shared fixture project holds no file container")
	}
	oldest = containers[0]
	for _, c := range containers {
		if c.ID < oldest.ID {
			oldest = c
		}
	}
	return scope, oldest
}

// TestAccDataFileContainers_list lists the containers of the shared fixture
// project and the one of a single artifact, and compares both lists with what
// the API returns.
func TestAccDataFileContainers_list(t *testing.T) {
	if os.Getenv("TF_ACC") != "" {
		preCheckGitRepository(t)
	}
	scope, oldest := fileContainersFixture(t)
	if oldest.ArtifactURI == nil {
		t.Skip("the oldest container has no artifact URI")
	}
	all := "data.betterado_file_containers.all"
	one := "data.betterado_file_containers.one"
	config := fmt.Sprintf(`
data "betterado_file_containers" "all" {
  scope = %q
}

data "betterado_file_containers" "one" {
  scope         = %q
  artifact_uris = [%q]
}
`, scope, scope, *oldest.ArtifactURI)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkFileContainersMatchTheAPI(all, scope, ""),
					checkFileContainersMatchTheAPI(one, scope, *oldest.ArtifactURI),
					resource.TestCheckTypeSetElemNestedAttrs(one, "containers.*", map[string]string{
						"id":               strconv.FormatUint(oldest.ID, 10),
						"scope_identifier": scope,
					}),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// checkFileContainersMatchTheAPI checks that every container of the data source
// is one the API returns with the same name, artifact and size, and that the
// filtered list has as many entries as the API's. (The unfiltered list may
// differ by the containers builds create while the test runs, so it is checked
// to be a subset.)
func checkFileContainersMatchTheAPI(node, scope, artifactURI string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.FileContainersClient.ListContainers(context.Background(), filecontainers.ListContainersArgs{Scope: scope, ArtifactURIs: artifactURI})
		if err != nil {
			return fmt.Errorf("listing file containers: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(fileContainersEvidenceLabel,
			os.Getenv("AZDO_ORG_SERVICE_URL")+"/_apis/resources/Containers?scope="+scope+"&api-version=7.1-preview.4", found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		count, err := strconv.Atoi(attrs["containers.#"])
		if err != nil {
			return fmt.Errorf("%s has no containers count: %w", node, err)
		}
		if artifactURI != "" && count != len(found) {
			return fmt.Errorf("%s lists %d containers, the API returns %d", node, count, len(found))
		}
		if count == 0 {
			return fmt.Errorf("%s lists no container", node)
		}
		byID := map[string]filecontainers.Container{}
		for _, c := range found {
			byID[strconv.FormatUint(c.ID, 10)] = c
		}
		for i := 0; i < count; i++ {
			id := attrs[fmt.Sprintf("containers.%d.id", i)]
			c, ok := byID[id]
			if !ok {
				return fmt.Errorf("%s lists container %s the API does not return", node, id)
			}
			if c.Name != nil && attrs[fmt.Sprintf("containers.%d.name", i)] != *c.Name {
				return fmt.Errorf("%s container %s has name %q, the API returns %q", node, id, attrs[fmt.Sprintf("containers.%d.name", i)], *c.Name)
			}
			if c.ArtifactURI != nil && attrs[fmt.Sprintf("containers.%d.artifact_uri", i)] != *c.ArtifactURI {
				return fmt.Errorf("%s container %s has another artifact URI than the API", node, id)
			}
			if c.Size != nil && attrs[fmt.Sprintf("containers.%d.size", i)] != strconv.FormatInt(*c.Size, 10) {
				return fmt.Errorf("%s container %s has another size than the API", node, id)
			}
		}
		return nil
	}
}
