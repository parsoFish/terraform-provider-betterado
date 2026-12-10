//go:build (all || resource_pipeline_authorization || data_pipeline_authorization) && !exclude_resource_pipeline_authorization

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const pipelineAuthorizationResourceType = "betterado_pipeline_authorization"

// pipelineAuthorizationRequest is the project, type and id the service is asked about for one
// betterado_pipeline_authorization of the state (a repository is addressed "<project>.<id>").
func pipelineAuthorizationRequest(attrs map[string]string) (project, resourceType, resourceID string) {
	project = attrs["project_id"]
	if attrs["pipeline_project_id"] != "" {
		project = attrs["pipeline_project_id"]
	}
	resourceType = attrs["type"]
	resourceID = attrs["resource_id"]
	if strings.EqualFold(resourceType, "repository") {
		resourceID = attrs["project_id"] + "." + resourceID
	}
	return project, resourceType, resourceID
}

// pipelineAuthorizationLive reads the permissions of a state resource straight from the service.
func pipelineAuthorizationLive(attrs map[string]string) (*pipelinepermissions.ResourcePipelinePermissions, string, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, "", err
	}
	project, resourceType, resourceID := pipelineAuthorizationRequest(attrs)
	got, err := clients.PipelinePermissionsClient.GetPipelinePermissionsForResource(context.Background(),
		pipelinepermissions.GetPipelinePermissionsForResourceArgs{Project: &project, ResourceType: &resourceType, ResourceId: &resourceID})
	url := fmt.Sprintf("%s/%s/_apis/pipelines/pipelinepermissions/%s/%s?api-version=7.1-preview.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project, resourceType, resourceID)
	return got, url, err
}

// pipelineAuthorizationAuthorizedLive reports whether the service shows the authorization of a
// state resource: all pipelines when pipelineID is empty, otherwise that pipeline.
func pipelineAuthorizationAuthorizedLive(attrs map[string]string) (bool, error) {
	got, _, err := pipelineAuthorizationLive(attrs)
	if err != nil {
		return false, err
	}
	if attrs["pipeline_id"] == "" {
		return got.AllPipelines != nil && got.AllPipelines.Authorized != nil && *got.AllPipelines.Authorized, nil
	}
	id, err := strconv.Atoi(attrs["pipeline_id"])
	if err != nil {
		return false, err
	}
	if got.Pipelines != nil {
		for _, p := range *got.Pipelines {
			if p.Id != nil && *p.Id == id && (p.Authorized == nil || *p.Authorized) {
				return true, nil
			}
		}
	}
	return false, nil
}

// pipelineAuthorizationChecks asserts every attribute of a betterado_pipeline_authorization by
// read-back: the configured identity, the computed audit fields, and the live service's answer.
func pipelineAuthorizationChecks(node, resourceType string, withPipeline bool) resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{
		pipelineAuthorizationLiveCheck(node),
		resource.TestCheckResourceAttrSet(node, "id"),
		resource.TestCheckResourceAttrSet(node, "project_id"),
		resource.TestCheckResourceAttrSet(node, "resource_id"),
		resource.TestCheckResourceAttr(node, "type", resourceType),
		resource.TestCheckResourceAttrSet(node, "authorized_by"),
		resource.TestCheckResourceAttrSet(node, "authorized_on"),
	}
	if withPipeline {
		checks = append(checks, resource.TestCheckResourceAttrSet(node, "pipeline_id"))
	} else {
		checks = append(checks, resource.TestCheckNoResourceAttr(node, "pipeline_id"))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// pipelineAuthorizationLiveCheck asks the service whether it shows the authorization, and keeps
// the response as live evidence.
func pipelineAuthorizationLiveCheck(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		got, url, err := pipelineAuthorizationLive(rs.Primary.Attributes)
		if err != nil {
			return fmt.Errorf("reading the live pipeline permissions of %s: %w", node, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-pipeline-authorization", url, got)
		authorized, err := pipelineAuthorizationAuthorizedLive(rs.Primary.Attributes)
		if err != nil {
			return err
		}
		if !authorized {
			return fmt.Errorf("the service does not show %s as authorized", node)
		}
		return nil
	}
}

// pipelineAuthorizationImportID is the import id of a state resource: its own id.
func pipelineAuthorizationImportID(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[node]
		if !ok || rs.Primary == nil || rs.Primary.ID == "" {
			return "", fmt.Errorf("resource %s not found in state or has no id", node)
		}
		return rs.Primary.ID, nil
	}
}

// pipelineAuthorizationCheckDestroyed asserts that no betterado_pipeline_authorization of the
// state is still authorized once the test has destroyed everything.
func pipelineAuthorizationCheckDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != pipelineAuthorizationResourceType {
				continue
			}
			authorized, err := pipelineAuthorizationAuthorizedLive(rs.Primary.Attributes)
			if err != nil {
				// The authorized resource itself is destroyed first, and the service then no
				// longer knows it: that is the authorization gone too.
				if utils.ResponseWasNotFound(err) {
					continue
				}
				return fmt.Errorf("reading the live pipeline permissions of %s: %w", rs.Primary.ID, err)
			}
			if authorized {
				return fmt.Errorf("pipeline authorization %s still exists after destroy", rs.Primary.ID)
			}
		}
		return nil
	})
}

// pipelineAuthorizationRunScenario is the shape every pipeline authorization scenario shares:
// apply and read back (node, plus any extraChecks), re-plan for idempotency, import by id, destroy
// and check the service.
func pipelineAuthorizationRunScenario(t *testing.T, node, resourceType string, withPipeline bool, config string, extraChecks ...resource.TestCheckFunc) {
	t.Helper()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelineAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.ComposeTestCheckFunc(append([]resource.TestCheckFunc{pipelineAuthorizationChecks(node, resourceType, withPipeline)}, extraChecks...)...),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: pipelineAuthorizationImportID(node),
			},
		},
	})
}
