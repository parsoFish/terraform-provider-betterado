//go:build (all || resource_environment_resource_kubernetes) && !exclude_resource_environment_resource_kubernetes

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccEnvironmentResourceKubernetes_createUpdate verifies the full lifecycle
// (create, read-back with idempotency check, update name, destroy) of a
// betterado_environment_resource_kubernetes resource via the framework provider.
func TestAccEnvironmentResourceKubernetes_createUpdate(t *testing.T) {
	environmentName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	resourceNameFirst := testutils.GenerateResourceName()
	resourceNameSecond := testutils.GenerateResourceName()
	tfNode := "betterado_environment_resource_kubernetes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentKubernetesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentKubernetes(environmentName, serviceEndpointName, resourceNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", resourceNameFirst),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "environment_id"),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(tfNode, "namespace", "test"),
					resource.TestCheckResourceAttr(tfNode, "cluster_name", "k8scluster"),
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "type", "kubernetes"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_by"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_on"),
					resource.TestCheckResourceAttrPair(tfNode, "created_by", "data.betterado_environment_resource_kubernetes.by_name", "created_by"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_environment_resource_kubernetes.by_name", "resource_id"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_environment_resource_kubernetes.by_id", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "service_endpoint_id", "data.betterado_environment_resource_kubernetes.by_id", "service_endpoint_id"),
					resource.TestCheckResourceAttrPair(tfNode, "namespace", "data.betterado_environment_resource_kubernetes.by_id", "namespace"),
					resource.TestCheckResourceAttr("data.betterado_environment_resource_kubernetes.by_id", "tags.#", "2"),
					checkEnvironmentKubernetesExists(tfNode, resourceNameFirst),
					captureEnvironmentKubernetesEvidence(tfNode),
				),
			},
			{
				// idempotency: the same configuration plans empty
				Config:             hclEnvironmentKubernetes(environmentName, serviceEndpointName, resourceNameFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// every attribute forces replacement: the rename recreates the resource
				Config: hclEnvironmentKubernetes(environmentName, serviceEndpointName, resourceNameSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", resourceNameSecond),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "environment_id"),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(tfNode, "namespace", "test"),
					resource.TestCheckResourceAttr(tfNode, "cluster_name", "k8scluster"),
					resource.TestCheckResourceAttr(tfNode, "type", "kubernetes"),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					checkEnvironmentKubernetesExists(tfNode, resourceNameSecond),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: environmentKubernetesImportID(tfNode),
			},
		},
	})
}

// TestAccEnvironmentResourceKubernetes_invalidArguments verifies the schema validators reject
// a project_id or service_endpoint_id that is not a UUID and an empty tag.
func TestAccEnvironmentResourceKubernetes_invalidArguments(t *testing.T) {
	const validID = "00000000-0000-0000-0000-000000000001"
	hcl := func(projectID, endpointID, tags string) string {
		return fmt.Sprintf(`
resource "betterado_environment_resource_kubernetes" "test" {
  project_id          = %q
  environment_id      = 1
  service_endpoint_id = %q
  name                = "k8s"
  namespace           = "test"
  tags                = %s
}
`, projectID, endpointID, tags)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: hcl("not-a-uuid", validID, `["a"]`), PlanOnly: true, ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`)},
			{Config: hcl(validID, "not-a-uuid", `["a"]`), PlanOnly: true, ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"service_endpoint_id"\s+is\s+not\s+a\s+UUID`)},
			{Config: hcl(validID, validID, `["a", ""]`), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)string length must be at least 1`)},
		},
	})
}

// environmentKubernetesImportID builds "<project_id>/<environment_id>/<resource_id>".
func environmentKubernetesImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("did not find %s in the Terraform state", tfNode)
		}
		return fmt.Sprintf("%s/%s/%s", res.Primary.Attributes["project_id"], res.Primary.Attributes["environment_id"], res.Primary.ID), nil
	}
}

// checkEnvironmentKubernetesExists verifies that the resource:
// (1) exists in the Terraform state and
// (2) exists in AzDO with the correct name.
func checkEnvironmentKubernetesExists(tfNode string, expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("Did not find an resource in the TF state")
		}

		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parse resource id, ID:  %v !. Error= %v", res.Primary.ID, err)
		}
		projectId := res.Primary.Attributes["project_id"]
		environmentIdStr := res.Primary.Attributes["environment_id"]
		environmentId, err := strconv.Atoi(environmentIdStr)
		if err != nil {
			return fmt.Errorf("Parse environment_id error, ID:  %v !. Error= %v", environmentIdStr, err)
		}

		readResource, err := readEnvironmentKubernetes(clients, projectId, environmentId, id)
		if err != nil {
			return fmt.Errorf("Resource with ID=%d cannot be found!. Error=%v", id, err)
		}

		if *readResource.Name != expectedName {
			return fmt.Errorf("Resource with ID=%d has Name=%s, but expected Name=%s", id, *readResource.Name, expectedName)
		}
		return nil
	}
}

// checkEnvironmentKubernetesDestroyed verifies that every kubernetes resource
// referenced in the state is gone after destroy.
func checkEnvironmentKubernetesDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_environment_resource_kubernetes" {
			continue
		}

		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parse resource id, ID:  %v !. Error= %v", res.Primary.ID, err)
		}
		projectId := res.Primary.Attributes["project_id"]
		environmentIdStr := res.Primary.Attributes["environment_id"]
		environmentId, err := strconv.Atoi(environmentIdStr)
		if err != nil {
			return fmt.Errorf("Parse environment_id error, ID:  %v !. Error= %v", environmentIdStr, err)
		}

		// The service can still return a deleted resource for a few seconds.
		if err := testutils.EventuallyGone(func() error {
			_, err := readEnvironmentKubernetes(clients, projectId, environmentId, id)
			if err == nil {
				return fmt.Errorf("Resource ID %d should not exist", id)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up Resource ID %d: %v", id, err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// readEnvironmentKubernetes looks up a KubernetesResource by project, environment, and resource ID.
func readEnvironmentKubernetes(clients *client.AggregatedClient, projectId string, environmentId int, resourceId int) (*taskagent.KubernetesResource, error) {
	return clients.TaskAgentClient.GetKubernetesResource(
		context.Background(),
		taskagent.GetKubernetesResourceArgs{
			Project:       &projectId,
			EnvironmentId: &environmentId,
			ResourceId:    &resourceId,
		},
	)
}

// captureEnvironmentKubernetesEvidence performs a live API GET of the Kubernetes resource
// and writes forge demo live-evidence to
// .forge/live-evidence/acceptance-resource-environment-kubernetes.json (AC3).
// Best-effort: a capture failure never fails the test.
func captureEnvironmentKubernetesEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		resourceIDStr := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		environmentIDStr := res.Primary.Attributes["environment_id"]

		resourceID, parseErr := strconv.Atoi(resourceIDStr)
		if parseErr != nil {
			return nil //nolint:nilerr // best-effort: parse failure must not fail the test
		}
		environmentID, envParseErr := strconv.Atoi(environmentIDStr)
		if envParseErr != nil {
			return nil //nolint:nilerr // best-effort: parse failure must not fail the test
		}

		clients, clientErr := testutils.GetDirectClient()
		if clientErr != nil {
			return nil //nolint:nilerr // best-effort: client failure must not fail the test
		}

		k8sResource, readErr := readEnvironmentKubernetes(clients, projectID, environmentID, resourceID)
		if readErr != nil || k8sResource == nil {
			return nil //nolint:nilerr // best-effort: API failure must not fail the test
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf(
			"%s/%s/_apis/distributedtask/environments/%s/providers/kubernetes/%s?api-version=7.1",
			orgURL, projectID, environmentIDStr, resourceIDStr,
		)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-environment-kubernetes", url, k8sResource)
		return nil
	}
}

// hclEnvironmentKubernetes creates a Kubernetes environment resource in the standing
// fixture project to avoid the 1000-project ADO org limit.
func hclEnvironmentKubernetes(environmentName, serviceEndpointName, k8sName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[4]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_serviceendpoint_kubernetes" "test" {
  project_id            = data.betterado_project.fixture.id
  service_endpoint_name = %[2]q
  apiserver_url         = "https://test-dns-r9lconkh.hcp.eastus.azmk8s.io:443"
  authorization_type    = "ServiceAccount"
  service_account {
    token   = "test"
    ca_cert = "test"
  }
}

resource "betterado_environment_resource_kubernetes" "test" {
  project_id          = data.betterado_project.fixture.id
  environment_id      = betterado_environment.test.id
  service_endpoint_id = betterado_serviceendpoint_kubernetes.test.id
  name                = %[3]q
  namespace           = "test"
  cluster_name        = "k8scluster"
  tags                = ["tag1", "tag2"]
}

data "betterado_environment_resource_kubernetes" "by_name" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  name           = betterado_environment_resource_kubernetes.test.name
}

data "betterado_environment_resource_kubernetes" "by_id" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  resource_id    = betterado_environment_resource_kubernetes.test.id
}
`, environmentName, serviceEndpointName, k8sName, SharedFixtureProjectName)
}
