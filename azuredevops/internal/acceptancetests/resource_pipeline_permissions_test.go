//go:build (all || resource_pipeline_permissions || data_pipeline_permissions) && !exclude_resource_pipeline_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

func TestAccPipelinePermissions_lifecycle(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	pipelineName := testutils.GenerateResourceName()
	node := "betterado_pipeline_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelinePermissionsLiveDestroyed("betterado_pipeline_permissions"),
		Steps: []resource.TestStep{
			// Two pipelines authorised, not all.
			{
				Config: hclPipelinePermissions(projectID, endpointName, pipelineName, "false", `[betterado_build_definition.a.id, betterado_build_definition.b.id]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "all_pipelines", "false"),
					resource.TestCheckResourceAttr(node, "pipeline_ids.#", "2"),
					resource.TestCheckResourceAttr(node, "resource_type", "endpoint"),
					resource.TestCheckResourceAttrPair(node, "resource_id", "betterado_serviceendpoint_generic.test", "id"),
					pipelinePermissionsLiveIs(node, false, []string{"betterado_build_definition.a", "betterado_build_definition.b"}),
					pipelinePermissionsLiveEvidence(node),
				),
			},
			{
				Config:             hclPipelinePermissions(projectID, endpointName, pipelineName, "false", `[betterado_build_definition.a.id, betterado_build_definition.b.id]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Authoritative update: swap a pipeline for another and authorise all pipelines.
			{
				Config: hclPipelinePermissions(projectID, endpointName, pipelineName, "true", `[betterado_build_definition.b.id, betterado_build_definition.c.id]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "all_pipelines", "true"),
					resource.TestCheckResourceAttr(node, "pipeline_ids.#", "2"),
					pipelinePermissionsLiveIs(node, true, []string{"betterado_build_definition.b", "betterado_build_definition.c"}),
				),
			},
			// Narrow back to one pipeline: the all-pipelines flag and the other pipelines are revoked.
			{
				Config: hclPipelinePermissions(projectID, endpointName, pipelineName, "false", `[betterado_build_definition.a.id]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "all_pipelines", "false"),
					resource.TestCheckResourceAttr(node, "pipeline_ids.#", "1"),
					pipelinePermissionsLiveIs(node, false, []string{"betterado_build_definition.a"}),
				),
			},
			{
				Config:             hclPipelinePermissions(projectID, endpointName, pipelineName, "false", `[betterado_build_definition.a.id]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// hclPipelinePermissions declares an endpoint, three pipelines in the default repository of the
// fixture project, and the permissions resource with the given all_pipelines flag and id list.
func hclPipelinePermissions(projectID, endpointName, pipelineName, allPipelines, ids string) string {
	return hclPipelinePermissionsFixtures(projectID, endpointName, pipelineName) + fmt.Sprintf(`
resource "betterado_pipeline_permissions" "test" {
  project_id    = %[1]q
  resource_type = "endpoint"
  resource_id   = betterado_serviceendpoint_generic.test.id
  all_pipelines = %[2]s
  pipeline_ids  = %[3]s
}
`, projectID, allPipelines, ids)
}

// hclPipelinePermissionsFixtures declares an endpoint and three pipelines in the default repository of
// the fixture project.
func hclPipelinePermissionsFixtures(projectID, endpointName, pipelineName string) string {
	return checkTaskEndpointHCL(projectID, endpointName) + fmt.Sprintf(`
data "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[3]q
}

resource "betterado_build_definition" "a" {
  project_id = %[1]q
  name       = "%[2]s-a"
  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_build_definition" "b" {
  project_id = %[1]q
  name       = "%[2]s-b"
  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_build_definition" "c" {
  project_id = %[1]q
  name       = "%[2]s-c"
  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}
`, projectID, pipelineName, SharedFixtureProjectName)
}

// TestAccPipelinePermissions_revokesWhatWasAuthorisedOutsideTerraform authorises a pipeline on the endpoint
// outside Terraform, then creates the authoritative resource naming another pipeline only. The plan shows
// one resource to create and warns (the test harness does not surface plan warnings; the unit tests assert
// the warning) that the first pipeline will lose its authorisation; the apply revokes it.
func TestAccPipelinePermissions_revokesWhatWasAuthorisedOutsideTerraform(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	pipelineName := testutils.GenerateResourceName()
	node := "betterado_pipeline_permissions.test"
	var endpointID string
	var outsidePipelineID int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelinePermissionsLiveDestroyed("betterado_pipeline_permissions"),
		Steps: []resource.TestStep{
			{
				Config: hclPipelinePermissionsFixtures(projectID, endpointName, pipelineName),
				Check: func(s *terraform.State) error {
					endpoint, ok := s.RootModule().Resources["betterado_serviceendpoint_generic.test"]
					if !ok {
						return fmt.Errorf("the endpoint is not in the state")
					}
					endpointID = endpoint.Primary.ID
					a, ok := s.RootModule().Resources["betterado_build_definition.a"]
					if !ok {
						return fmt.Errorf("pipeline a is not in the state")
					}
					id, err := strconv.Atoi(a.Primary.ID)
					outsidePipelineID = id
					return err
				},
			},
			{
				PreConfig: func() { pipelinePermissionsAuthoriseOutside(t, projectID, endpointID, outsidePipelineID) },
				Config:    hclPipelinePermissions(projectID, endpointName, pipelineName, "false", `[betterado_build_definition.b.id]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "pipeline_ids.#", "1"),
					pipelinePermissionsLiveIs(node, false, []string{"betterado_build_definition.b"}),
				),
			},
			{
				Config:             hclPipelinePermissions(projectID, endpointName, pipelineName, "false", `[betterado_build_definition.b.id]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// pipelinePermissionsAuthoriseOutside authorises a pipeline on the endpoint the way a person in the portal
// would, and waits until the service reports it.
func pipelinePermissionsAuthoriseOutside(t *testing.T, projectID, endpointID string, pipelineID int) {
	t.Helper()
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		t.Fatalf("direct client: %v", err)
	}
	resourceType := "endpoint"
	authorized := true
	if _, err := clients.PipelinePermissionsClient.UpdatePipelinePermisionsForResource(context.Background(), pipelinepermissions.UpdatePipelinePermisionsForResourceArgs{
		Project: &projectID, ResourceType: &resourceType, ResourceId: &endpointID,
		ResourceAuthorization: &pipelinepermissions.ResourcePipelinePermissions{
			Pipelines: &[]pipelinepermissions.PipelinePermission{{Id: &pipelineID, Authorized: &authorized}},
		},
	}); err != nil {
		t.Fatalf("authorising pipeline %d outside Terraform: %v", pipelineID, err)
	}
	err = retry.RetryContext(context.Background(), 45*time.Second, func() *retry.RetryError {
		got, err := clients.PipelinePermissionsClient.GetPipelinePermissionsForResource(context.Background(), pipelinepermissions.GetPipelinePermissionsForResourceArgs{
			Project: &projectID, ResourceType: &resourceType, ResourceId: &endpointID,
		})
		if err != nil {
			return retry.NonRetryableError(err)
		}
		if got != nil && got.Pipelines != nil {
			for _, p := range *got.Pipelines {
				if p.Id != nil && *p.Id == pipelineID && p.Authorized != nil && *p.Authorized {
					return nil
				}
			}
		}
		return retry.RetryableError(fmt.Errorf("the service does not yet report pipeline %d as authorised", pipelineID))
	})
	if err != nil {
		t.Fatal(err)
	}
}

// pipelinePermissionsLiveGet reads the permissions of the resource behind a node from the API.
func pipelinePermissionsLiveGet(s *terraform.State, node string) (*pipelinepermissions.ResourcePipelinePermissions, string, string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, "", "", fmt.Errorf("resource %s not found in state", node)
	}
	projectID := res.Primary.Attributes["project_id"]
	resourceType := res.Primary.Attributes["resource_type"]
	resourceID := res.Primary.Attributes["resource_id"]
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		return nil, "", "", err
	}
	got, err := clients.PipelinePermissionsClient.GetPipelinePermissionsForResource(context.Background(), pipelinepermissions.GetPipelinePermissionsForResourceArgs{
		Project: &projectID, ResourceType: &resourceType, ResourceId: &resourceID,
	})
	url := fmt.Sprintf("%s/%s/_apis/pipelines/pipelinePermissions/%s/%s?api-version=7.1-preview.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, resourceType, resourceID)
	return got, url, resourceID, err
}

// pipelinePermissionsLiveIs asserts the live permissions are exactly the all-pipelines flag and
// the pipelines whose build definition resources are named.
func pipelinePermissionsLiveIs(node string, wantAll bool, wantPipelines []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, _, _, err := pipelinePermissionsLiveGet(s, node)
		if err != nil {
			return err
		}
		gotAll := got.AllPipelines != nil && got.AllPipelines.Authorized != nil && *got.AllPipelines.Authorized
		if gotAll != wantAll {
			return fmt.Errorf("live allPipelines.authorized = %v, want %v", gotAll, wantAll)
		}
		var gotIDs []string
		if got.Pipelines != nil {
			for _, p := range *got.Pipelines {
				if p.Id != nil && p.Authorized != nil && *p.Authorized {
					gotIDs = append(gotIDs, strconv.Itoa(*p.Id))
				}
			}
		}
		var wantIDs []string
		for _, name := range wantPipelines {
			res, ok := s.RootModule().Resources[name]
			if !ok {
				return fmt.Errorf("resource %s not found in state", name)
			}
			wantIDs = append(wantIDs, res.Primary.ID)
		}
		sort.Strings(gotIDs)
		sort.Strings(wantIDs)
		if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
			return fmt.Errorf("live authorised pipelines = %v, want %v", gotIDs, wantIDs)
		}
		return nil
	}
}

// pipelinePermissionsLiveEvidence stores the live permissions as demo evidence; capturing never
// fails a test.
func pipelinePermissionsLiveEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, url, _, err := pipelinePermissionsLiveGet(s, node)
		if err != nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-pipeline-permissions", url, got)
		return nil
	}
}

// pipelinePermissionsLiveDestroyed passes once no permissions resource of the type remains
// authorising a pipeline on its resource; the lookup is retried because the service can serve
// the old state for a few seconds. A resource the service no longer has counts as revoked.
func pipelinePermissionsLiveDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			for _, res := range s.RootModule().Resources {
				if res.Type != resourceType {
					continue
				}
				clients, err := testutils.GetADOClientsFromEnv()
				if err != nil {
					return err
				}
				projectID := res.Primary.Attributes["project_id"]
				rt := res.Primary.Attributes["resource_type"]
				rid := res.Primary.Attributes["resource_id"]
				got, err := clients.PipelinePermissionsClient.GetPipelinePermissionsForResource(context.Background(), pipelinepermissions.GetPipelinePermissionsForResourceArgs{
					Project: &projectID, ResourceType: &rt, ResourceId: &rid,
				})
				if err != nil {
					// The resource itself is gone: nothing left authorised.
					continue
				}
				if got.AllPipelines != nil && got.AllPipelines.Authorized != nil && *got.AllPipelines.Authorized {
					return fmt.Errorf("all pipelines are still authorised on %s %s", rt, rid)
				}
				if got.Pipelines != nil {
					for _, p := range *got.Pipelines {
						if p.Authorized != nil && *p.Authorized {
							return fmt.Errorf("pipeline %v is still authorised on %s %s", p.Id, rt, rid)
						}
					}
				}
			}
			return nil
		})
	}
}
