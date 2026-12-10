//go:build (all || resource_check_exclusive_lock) && !exclude_resource_check_exclusive_lock

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const checkExclusiveLockNode = "betterado_check_exclusive_lock.test"

// checkExclusiveLockReadBack fetches the check from the service, hands it to check, and records
// the service's own answer as evidence.
func checkExclusiveLockReadBack(tfNode string, check func(*pipelineschecksextras.CheckConfiguration) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := testutils.GetADOClientsFromEnv()
		if err != nil {
			return err
		}
		var id int
		if _, err := fmt.Sscanf(res.Primary.ID, "%d", &id); err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		got, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
			Project: &projectID, Id: &id, Expand: converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%d?$expand=settings", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-check-exclusive-lock", url, got)
		return check(got)
	}
}

// checkExclusiveLockComputedChecks asserts the server-assigned attributes are set; the service reports no issue for a healthy check.
func checkExclusiveLockComputedChecks(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(tfNode, "id"),
		resource.TestCheckResourceAttrSet(tfNode, "version"),
		resource.TestCheckResourceAttrSet(tfNode, "target_resource_name"),
		resource.TestCheckResourceAttrSet(tfNode, "check_type_name"),
		resource.TestCheckResourceAttrSet(tfNode, "created_by"),
		resource.TestCheckResourceAttrSet(tfNode, "created_on"),
		resource.TestCheckResourceAttrSet(tfNode, "modified_by"),
		resource.TestCheckResourceAttrSet(tfNode, "modified_on"),
		resource.TestCheckNoResourceAttr(tfNode, "issue.type"),
	)
}

func TestAccCheckExclusiveLock_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExclusiveLockDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckExclusiveLockResource(projectID, serviceEndpointName, ""),
				Check: resource.ComposeTestCheckFunc(
					checkExclusiveLockReadBack(checkExclusiveLockNode, func(got *pipelineschecksextras.CheckConfiguration) error {
						if got.Resource == nil || got.Resource.Name == nil || *got.Resource.Name != serviceEndpointName {
							return fmt.Errorf("the service reports resource name %v, want %q", got.Resource, serviceEndpointName)
						}
						return nil
					}),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "project_id", projectID),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttrPair(checkExclusiveLockNode, "target_resource_id", "betterado_serviceendpoint_generic.test", "id"),
					resource.TestCheckResourceAttrPair(checkExclusiveLockNode, "target_resource_name", "betterado_serviceendpoint_generic.test", "service_endpoint_name"),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "timeout", "43200"),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "lock_behavior", "sequential"),
					checkExclusiveLockComputedChecks(checkExclusiveLockNode),
				),
			},
			{
				Config:             hclCheckExclusiveLockResource(projectID, serviceEndpointName, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      checkExclusiveLockNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(checkExclusiveLockNode),
			},
		},
	})
}

func TestAccCheckExclusiveLock_update(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExclusiveLockDestroyed,
		Steps: []resource.TestStep{
			{
				// Non-default values: the service defaults to the longest timeout and, to be confirmed here, sequential.
				Config: hclCheckExclusiveLockResource(projectID, serviceEndpointName, `
  timeout       = 21600
  lock_behavior = "runLatest"`),
				Check: resource.ComposeTestCheckFunc(
					checkExclusiveLockReadBack(checkExclusiveLockNode, func(got *pipelineschecksextras.CheckConfiguration) error {
						settings, ok := got.Settings.(map[string]interface{})
						if !ok || settings["lockBehavior"] != "runLatest" {
							return fmt.Errorf("the service stored settings %v, want lockBehavior runLatest", got.Settings)
						}
						if got.Timeout == nil || *got.Timeout != 21600 {
							return fmt.Errorf("the service stored timeout %v, want 21600", got.Timeout)
						}
						return nil
					}),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "timeout", "21600"),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "lock_behavior", "runLatest"),
					checkExclusiveLockComputedChecks(checkExclusiveLockNode),
				),
			},
			{
				Config: hclCheckExclusiveLockResource(projectID, serviceEndpointName, `
  timeout       = 1440
  lock_behavior = "sequential"`),
				Check: resource.ComposeTestCheckFunc(
					checkExclusiveLockReadBack(checkExclusiveLockNode, func(got *pipelineschecksextras.CheckConfiguration) error {
						settings, ok := got.Settings.(map[string]interface{})
						if !ok || settings["lockBehavior"] != "sequential" {
							return fmt.Errorf("the service stored settings %v, want lockBehavior sequential", got.Settings)
						}
						return nil
					}),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "timeout", "1440"),
					resource.TestCheckResourceAttr(checkExclusiveLockNode, "lock_behavior", "sequential"),
					checkExclusiveLockComputedChecks(checkExclusiveLockNode),
				),
			},
			{
				Config: hclCheckExclusiveLockResource(projectID, serviceEndpointName, `
  timeout       = 1440
  lock_behavior = "sequential"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      checkExclusiveLockNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(checkExclusiveLockNode),
			},
		},
	})
}

func TestAccCheckExclusiveLock_validation(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()

	invalid := []struct {
		name, extra, projectID, targetType string
		pattern                            string
	}{
		{"timeout above the limit", "timeout = 43201", projectID, "endpoint", `(?s)timeout.*between 1 and 43200`},
		{"timeout of zero", "timeout = 0", projectID, "endpoint", `(?s)timeout.*between 1 and 43200`},
		{"unknown lock behaviour", `lock_behavior = "parallel"`, projectID, "endpoint", `(?s)lock_behavior.*sequential`},
		{"project id not a UUID", "", "Fabrikam", "endpoint", `"Fabrikam"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
		{"unknown target type", "", projectID, "agentpool", `(?s)target_resource_type.*endpoint`},
	}
	steps := make([]resource.TestStep, 0, len(invalid))
	for _, tc := range invalid {
		steps = append(steps, resource.TestStep{
			Config:      hclCheckExclusiveLockResourceWith(projectID, tc.projectID, serviceEndpointName, tc.targetType, tc.extra),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(tc.pattern),
		})
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

func hclCheckExclusiveLockResource(projectID, serviceEndpointName, extra string) string {
	return hclCheckExclusiveLockResourceWith(projectID, projectID, serviceEndpointName, "endpoint", extra)
}

func hclCheckExclusiveLockResourceWith(projectID, lockProjectID, serviceEndpointName, targetType, extra string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %[1]q
  service_endpoint_name = %[2]q
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_exclusive_lock" "test" {
  project_id           = %[5]q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = %[3]q
  %[4]s
}`, projectID, serviceEndpointName, targetType, extra, lockProjectID)
}
