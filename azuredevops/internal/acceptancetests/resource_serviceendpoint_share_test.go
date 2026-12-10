//go:build (all || resource_serviceendpoint_share) && !exclude_resource_serviceendpoint_share

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const svcEpShareEvidenceLabel = "acceptance-resource-serviceendpoint-share"

var regexpSvcEpShareOwnProject = regexp.MustCompile(`(?s)Invalid shared project`)

// svcEpShareTargetProjectEnv names the environment variable that holds the name
// of a second project to share into. The organisation is at its project cap, so
// the test cannot create one; the operator provides a project of their own.
const svcEpShareTargetProjectEnv = "AZDO_TEST_SERVICEENDPOINT_SHARE_PROJECT"

// svcEpShareTargetProject returns the name of the project to share into and
// skips the test when none is provided.
func svcEpShareTargetProject(t *testing.T) string {
	t.Helper()
	name := os.Getenv(svcEpShareTargetProjectEnv)
	if name == "" {
		t.Skipf("sharing needs a second, pre-existing project (the organisation cannot take another one): %s not set", svcEpShareTargetProjectEnv)
	}
	if name == SharedFixtureProjectName {
		t.Fatalf("%s must name a project other than %s", svcEpShareTargetProjectEnv, SharedFixtureProjectName)
	}
	return name
}

// TestAccServiceEndpointShare_complete shares a generic service connection of
// the shared fixture project into a second, operator-provided project: the names default
// to those of the connection, a configured name and description replace the
// share, import round-trips by ID and by project names, and removing the share
// leaves the connection in its own project and takes it out of the other.
func TestAccServiceEndpointShare_complete(t *testing.T) {
	targetName := svcEpShareTargetProject(t)
	endpointName := testutils.GenerateResourceName()
	sharedName := endpointName + "-shared"
	resourceType := "betterado_serviceendpoint_share"
	node := resourceType + ".test"
	endpointNode := "betterado_serviceendpoint_generic.test"
	targetNode := "data.betterado_project.target"

	defaults := hclSvcEpShare(endpointName, targetName, "")
	custom := hclSvcEpShare(endpointName, targetName, fmt.Sprintf(`name        = %q
  description = "shared description"`, sharedName))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpShareDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: defaults,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "service_endpoint_id", endpointNode, "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", endpointNode, "project_id"),
					resource.TestCheckResourceAttrPair(node, "shared_project_id", targetNode, "id"),
					resource.TestCheckResourceAttr(node, "name", endpointName),
					resource.TestCheckResourceAttr(node, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttrSet(node, "id"),
					checkSvcEpSharedInto(endpointNode, targetNode, endpointName, true),
					captureSvcEpEvidence(svcEpShareEvidenceLabel, endpointNode),
				),
			},
			{
				Config:             defaults,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: svcEpShareImportID(node, false),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: svcEpShareImportID(node, true),
			},
			{
				Config: custom,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", sharedName),
					resource.TestCheckResourceAttr(node, "description", "shared description"),
					checkSvcEpSharedInto(endpointNode, targetNode, sharedName, true),
				),
			},
			{
				Config:             custom,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclSvcEpShareWithoutShare(endpointName, targetName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(endpointNode, "id"),
					checkSvcEpSharedInto(endpointNode, targetNode, "", false),
				),
			},
		},
	})
}

// TestAccServiceEndpointShare_ownProjectIsRejected checks that sharing a
// connection into the project it belongs to fails at plan time.
func TestAccServiceEndpointShare_ownProjectIsRejected(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_serviceendpoint_share" "test" {
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
  project_id          = "00000000-0000-0000-0000-000000000002"
  shared_project_id   = "00000000-0000-0000-0000-000000000002"
}
`,
			PlanOnly:    true,
			ExpectError: regexpSvcEpShareOwnProject,
		}},
	})
}

// hclSvcEpShareBase returns the HCL every step shares: the fixture project, the
// project to share into and a generic connection in the fixture project.
func hclSvcEpShareBase(endpointName, targetName string) string {
	return fmt.Sprintf(`
data "betterado_project" "home" {
  name = %[3]q
}

data "betterado_project" "target" {
  name = %[2]q
}

resource "betterado_serviceendpoint_generic" "test" {
  project_id            = data.betterado_project.home.id
  service_endpoint_name = %[1]q
  server_url            = "https://share.example.com"
}
`, endpointName, targetName, SharedFixtureProjectName)
}

// hclSvcEpShare returns the base plus the share; extra is spliced in as attributes.
func hclSvcEpShare(endpointName, targetName, extra string) string {
	return hclSvcEpShareBase(endpointName, targetName) + fmt.Sprintf(`
resource "betterado_serviceendpoint_share" "test" {
  service_endpoint_id = betterado_serviceendpoint_generic.test.id
  project_id          = data.betterado_project.home.id
  shared_project_id   = data.betterado_project.target.id
  %[1]s
}
`, extra)
}

// hclSvcEpShareWithoutShare returns the base alone.
func hclSvcEpShareWithoutShare(endpointName, targetName string) string {
	return hclSvcEpShareBase(endpointName, targetName)
}

// svcEpShareImportID returns the import ID of the share; with names it uses the
// project names, otherwise the project IDs.
func svcEpShareImportID(node string, byName bool) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", node)
		}
		project, shared := res.Primary.Attributes["project_id"], res.Primary.Attributes["shared_project_id"]
		if byName {
			target, ok := s.RootModule().Resources["data.betterado_project.target"]
			if !ok {
				return "", fmt.Errorf("the target project is not in state")
			}
			project, shared = SharedFixtureProjectName, target.Primary.Attributes["name"]
		}
		return project + "/" + res.Primary.Attributes["service_endpoint_id"] + "/" + shared, nil
	}
}

// checkSvcEpSharedInto reads the connection through the project it belongs to
// and asserts whether it is shared into the target project and, when it is,
// under which name.
func checkSvcEpSharedInto(endpointNode, targetNode, wantName string, wantShared bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		endpoint, ok := s.RootModule().Resources[endpointNode]
		if !ok {
			return fmt.Errorf("%s not found in state", endpointNode)
		}
		target, ok := s.RootModule().Resources[targetNode]
		if !ok {
			return fmt.Errorf("%s not found in state", targetNode)
		}
		ep, err := getSvcEpForShareCheck(endpoint.Primary.ID, endpoint.Primary.Attributes["project_id"])
		if err != nil {
			return err
		}
		if ep == nil {
			return fmt.Errorf("service endpoint %s is not in project %s", endpoint.Primary.ID, endpoint.Primary.Attributes["project_id"])
		}
		var found *serviceendpoint.ServiceEndpointProjectReference
		if ep.ServiceEndpointProjectReferences != nil {
			for i, ref := range *ep.ServiceEndpointProjectReferences {
				if ref.ProjectReference != nil && ref.ProjectReference.Id != nil && ref.ProjectReference.Id.String() == target.Primary.Attributes["id"] {
					found = &(*ep.ServiceEndpointProjectReferences)[i]
				}
			}
		}
		switch {
		case wantShared && found == nil:
			return fmt.Errorf("the API does not list the connection as shared into project %s", target.Primary.Attributes["id"])
		case !wantShared && found != nil:
			return fmt.Errorf("the API still lists the connection as shared into project %s", target.Primary.Attributes["id"])
		case wantShared && (found.Name == nil || *found.Name != wantName):
			return fmt.Errorf("the API holds the shared connection under the name %v, want %q", found.Name, wantName)
		}
		return nil
	}
}

// getSvcEpForShareCheck reads the connection through a project. A nil
// connection with a nil error means it is gone.
func getSvcEpForShareCheck(endpointID, projectID string) (*serviceendpoint.ServiceEndpoint, error) {
	id, err := uuid.Parse(endpointID)
	if err != nil {
		return nil, fmt.Errorf("invalid service endpoint ID %q: %w", endpointID, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(context.Background(),
		serviceendpoint.GetServiceEndpointDetailsArgs{EndpointId: &id, Project: &projectID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading service endpoint %s: %w", id, err)
	}
	if ep == nil || ep.Id == nil {
		return nil, nil
	}
	return ep, nil
}

// checkSvcEpShareDestroyed asserts that no share of the given type is still
// listed by the API once the test has destroyed everything. The connection and
// the second project are destroyed with the test, so "gone" also passes.
func checkSvcEpShareDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			endpoint, project := res.Primary.Attributes["service_endpoint_id"], res.Primary.Attributes["project_id"]
			shared := res.Primary.Attributes["shared_project_id"]
			if err := testutils.EventuallyGone(func() error {
				ep, err := getSvcEpForShareCheck(endpoint, project)
				if err != nil {
					return err
				}
				if ep == nil || ep.ServiceEndpointProjectReferences == nil {
					return nil
				}
				for _, ref := range *ep.ServiceEndpointProjectReferences {
					if ref.ProjectReference != nil && ref.ProjectReference.Id != nil && ref.ProjectReference.Id.String() == shared {
						return fmt.Errorf("the connection is still shared into project %s after destroy", shared)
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
