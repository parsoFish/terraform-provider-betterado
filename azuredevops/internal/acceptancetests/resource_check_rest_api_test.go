//go:build (all || resource_check_rest_api) && !exclude_resource_check_rest_api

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const checkRestAPINode = "betterado_check_rest_api.test"

// checkRestAPIDestroyed asks the service for every check of the type in the state and passes once each is gone.
// The service can serve a deleted check for a few seconds, so the lookup is retried; only a 404 counts as gone.
func checkRestAPIDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		clients, err := testutils.GetADOClientsFromEnv()
		if err != nil {
			return err
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_check_rest_api" {
				continue
			}
			var id int
			if _, err := fmt.Sscanf(res.Primary.ID, "%d", &id); err != nil {
				return fmt.Errorf("check id %q is not an integer: %w", res.Primary.ID, err)
			}
			projectID := res.Primary.Attributes["project_id"]
			_, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
				Project: &projectID, Id: &id,
			})
			if err == nil {
				return fmt.Errorf("check %d still exists in project %s", id, projectID)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up check %d: %w", id, err)
			}
		}
		return nil
	})
}

// checkRestAPICaptureEvidence records the service's own answer for the check once per run.
func checkRestAPICaptureEvidence(tfNode string) resource.TestCheckFunc {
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
		check, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
			Project: &projectID, Id: &id, Expand: converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%d?$expand=settings", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-check-rest-api", url, check)
		return nil
	}
}

// checkRestAPIComputedChecks asserts the server-assigned attributes are set; the service reports no issue for a healthy check.
func checkRestAPIComputedChecks(tfNode string) resource.TestCheckFunc {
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

func TestAccCheckRestAPI_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceConnectionName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRestAPIDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckRestAPIResourceBasic(projectID, serviceConnectionName, displayName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(checkRestAPINode, displayName),
					checkRestAPICaptureEvidence(checkRestAPINode),
					resource.TestCheckResourceAttr(checkRestAPINode, "project_id", projectID),
					resource.TestCheckResourceAttr(checkRestAPINode, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttrPair(checkRestAPINode, "target_resource_id", "betterado_serviceendpoint_generic.test", "id"),
					resource.TestCheckResourceAttrPair(checkRestAPINode, "target_resource_name", "betterado_serviceendpoint_generic.test", "service_endpoint_name"),
					resource.TestCheckResourceAttr(checkRestAPINode, "display_name", displayName),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name_selector", "connectedServiceName"),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name", "se_"+serviceConnectionName),
					resource.TestCheckResourceAttr(checkRestAPINode, "method", "GET"),
					resource.TestCheckResourceAttr(checkRestAPINode, "completion_event", "Callback"),
					resource.TestCheckResourceAttr(checkRestAPINode, "timeout", "1440"),
					resource.TestCheckResourceAttr(checkRestAPINode, "retry_interval", "0"),
					resource.TestCheckResourceAttr(checkRestAPINode, "body", ""),
					resource.TestCheckResourceAttr(checkRestAPINode, "headers", ""),
					resource.TestCheckResourceAttr(checkRestAPINode, "success_criteria", ""),
					resource.TestCheckResourceAttr(checkRestAPINode, "url_suffix", ""),
					resource.TestCheckResourceAttr(checkRestAPINode, "variable_group_name", ""),
					checkRestAPIComputedChecks(checkRestAPINode),
				),
			},
			{
				Config:             hclCheckRestAPIResourceBasic(projectID, serviceConnectionName, displayName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      checkRestAPINode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(checkRestAPINode),
			},
		},
	})
}

func TestAccCheckRestAPI_complete(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	variableGroupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	serviceConnectionName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRestAPIDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckRestAPIResourceComplete(projectID, serviceConnectionName, displayName, variableGroupName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(checkRestAPINode, displayName),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name_selector", "connectedServiceName"),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name", "se_"+serviceConnectionName),
					resource.TestCheckResourceAttr(checkRestAPINode, "method", "POST"),
					resource.TestCheckResourceAttr(checkRestAPINode, "headers", "{\"contentType\":\"application/json\"}"),
					resource.TestCheckResourceAttr(checkRestAPINode, "body", "{\"params\":\"value\"}"),
					resource.TestCheckResourceAttr(checkRestAPINode, "completion_event", "ApiResponse"),
					resource.TestCheckResourceAttr(checkRestAPINode, "success_criteria", "eq(root['status'], '200')"),
					resource.TestCheckResourceAttr(checkRestAPINode, "url_suffix", "user/1"),
					resource.TestCheckResourceAttr(checkRestAPINode, "retry_interval", "4000"),
					resource.TestCheckResourceAttr(checkRestAPINode, "variable_group_name", variableGroupName),
					resource.TestCheckResourceAttr(checkRestAPINode, "timeout", "40000"),
					checkRestAPIComputedChecks(checkRestAPINode),
				),
			},
			{
				Config:             hclCheckRestAPIResourceComplete(projectID, serviceConnectionName, displayName, variableGroupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      checkRestAPINode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(checkRestAPINode),
			},
		},
	})
}

func TestAccCheckRestAPI_update(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	variableGroupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	serviceConnectionName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRestAPIDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckRestAPIResourceBasic(projectID, serviceConnectionName, displayName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(checkRestAPINode, displayName),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name_selector", "connectedServiceName"),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name", "se_"+serviceConnectionName),
					resource.TestCheckResourceAttr(checkRestAPINode, "method", "GET"),
					checkRestAPIComputedChecks(checkRestAPINode),
				),
			},
			{
				Config: hclCheckRestAPIResourceComplete(projectID, serviceConnectionName, displayName, variableGroupName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(checkRestAPINode, displayName),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name_selector", "connectedServiceName"),
					resource.TestCheckResourceAttr(checkRestAPINode, "connected_service_name", "se_"+serviceConnectionName),
					resource.TestCheckResourceAttr(checkRestAPINode, "method", "POST"),
					resource.TestCheckResourceAttr(checkRestAPINode, "headers", "{\"contentType\":\"application/json\"}"),
					resource.TestCheckResourceAttr(checkRestAPINode, "body", "{\"params\":\"value\"}"),
					resource.TestCheckResourceAttr(checkRestAPINode, "completion_event", "ApiResponse"),
					resource.TestCheckResourceAttr(checkRestAPINode, "success_criteria", "eq(root['status'], '200')"),
					resource.TestCheckResourceAttr(checkRestAPINode, "url_suffix", "user/1"),
					resource.TestCheckResourceAttr(checkRestAPINode, "retry_interval", "4000"),
					resource.TestCheckResourceAttr(checkRestAPINode, "variable_group_name", variableGroupName),
					resource.TestCheckResourceAttr(checkRestAPINode, "timeout", "40000"),
					checkRestAPIComputedChecks(checkRestAPINode),
				),
			},
			{
				// A second update changes the name and two settings; modified_* move, created_* stay.
				Config: hclCheckRestAPIResourceCompleteWith(projectID, serviceConnectionName, renamed, variableGroupName, "PUT", 5000, 30000),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(checkRestAPINode, renamed),
					resource.TestCheckResourceAttr(checkRestAPINode, "display_name", renamed),
					resource.TestCheckResourceAttr(checkRestAPINode, "method", "PUT"),
					resource.TestCheckResourceAttr(checkRestAPINode, "retry_interval", "5000"),
					resource.TestCheckResourceAttr(checkRestAPINode, "timeout", "30000"),
					checkRestAPIComputedChecks(checkRestAPINode),
				),
			},
			{
				Config:             hclCheckRestAPIResourceCompleteWith(projectID, serviceConnectionName, renamed, variableGroupName, "PUT", 5000, 30000),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkRestAPIValidationInput is a check configuration with one field the schema must reject.
type checkRestAPIValidationInput struct {
	projectID, targetType, selector, method, completionEvent, successCriteria, displayName string
	retryInterval, timeout                                                                 int
}

func checkRestAPIValidInput(projectID string) checkRestAPIValidationInput {
	return checkRestAPIValidationInput{
		projectID: projectID, targetType: "endpoint", selector: "connectedServiceName", method: "POST",
		completionEvent: "ApiResponse", successCriteria: "eq(root['status'], '200')", displayName: "Contoso gate",
		retryInterval: 4000, timeout: 40000,
	}
}

func hclCheckRestAPIResourceValidation(in checkRestAPIValidationInput) string {
	return fmt.Sprintf(`
resource "betterado_check_rest_api" "test" {
  project_id                      = %q
  target_resource_id              = "1"
  target_resource_type            = %q
  display_name                    = %q
  connected_service_name_selector = %q
  connected_service_name          = "AdventureWorks"
  method                          = %q
  completion_event                = %q
  success_criteria                = %q
  retry_interval                  = %d
  timeout                         = %d
}`, in.projectID, in.targetType, in.displayName, in.selector, in.method, in.completionEvent, in.successCriteria, in.retryInterval, in.timeout)
}

// TestAccCheckRestAPI_validation proves the schema rejects, at plan time, what the service or the task would reject.
func TestAccCheckRestAPI_validation(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	rejected := []struct {
		name   string
		mutate func(*checkRestAPIValidationInput)
		expect string
	}{
		{"project_id", func(in *checkRestAPIValidationInput) { in.projectID = "Fabrikam" }, `"Fabrikam"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
		{"target_resource_type", func(in *checkRestAPIValidationInput) { in.targetType = "pool" }, "must be one of"},
		{"method", func(in *checkRestAPIValidationInput) { in.method = "CONNECT" }, "must be one of"},
		{"connected_service_name_selector", func(in *checkRestAPIValidationInput) { in.selector = "other" }, "must be one of"},
		{"completion_event", func(in *checkRestAPIValidationInput) { in.completionEvent = "Poll" }, "must be one of"},
		{"timeout", func(in *checkRestAPIValidationInput) { in.timeout = 0 }, "must be between"},
		{"retry_interval", func(in *checkRestAPIValidationInput) { in.retryInterval = -1 }, "must be at least"},
		{"display_name", func(in *checkRestAPIValidationInput) { in.displayName = "" }, "string length must be at least"},
		{"success_criteria_with_callback", func(in *checkRestAPIValidationInput) { in.completionEvent = "Callback"; in.retryInterval = 0 }, "success_criteria can only be set"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			in := checkRestAPIValidInput(projectID)
			tc.mutate(&in)
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{
					{Config: hclCheckRestAPIResourceValidation(in), PlanOnly: true, ExpectError: regexp.MustCompile(tc.expect)},
				},
			})
		})
	}
}

func hclCheckRestAPIResourceBasic(projectID, serviceConnectionName, displayName string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  server_url            = "https://dev.azure.com/"
  username              = "username"
  password              = "dummy"
}

resource "betterado_serviceendpoint_generic" "test2" {
  project_id            = %q
  service_endpoint_name = "se_%s"
  server_url            = "https://dev.azure.com/"
  username              = "username"
  password              = "dummy"
}

resource "betterado_check_rest_api" "test" {
  project_id                      = %q
  target_resource_id              = betterado_serviceendpoint_generic.test.id
  target_resource_type            = "endpoint"
  display_name                    = "%s"
  connected_service_name_selector = "connectedServiceName"
  connected_service_name          = betterado_serviceendpoint_generic.test2.service_endpoint_name
  method                          = "GET"
}`, projectID, serviceConnectionName, projectID, serviceConnectionName, projectID, displayName)
}

func hclCheckRestAPIResourceComplete(projectID, serviceConnectionName, displayName, variableGroupName string) string {
	return hclCheckRestAPIResourceCompleteWith(projectID, serviceConnectionName, displayName, variableGroupName, "POST", 4000, 40000)
}

func hclCheckRestAPIResourceCompleteWith(projectID, serviceConnectionName, displayName, variableGroupName, method string, retryInterval, timeout int) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %[1]q
  service_endpoint_name = "%[2]s"
  server_url            = "https://dev.azure.com/"
  username              = "username"
  password              = "dummy"
}

resource "betterado_serviceendpoint_generic" "test2" {
  project_id            = %[1]q
  service_endpoint_name = "se_%[2]s"
  server_url            = "https://dev.azure.com/"
  username              = "username"
  password              = "dummy"
}

resource "betterado_variable_group" "test" {
  project_id   = %[1]q
  name         = "%[3]s"
  allow_access = true
  variable {
    name  = "FOO"
    value = "BAR"
  }
}

resource "betterado_check_rest_api" "test" {
  project_id           = %[1]q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"

  display_name                    = "%[4]s"
  connected_service_name_selector = "connectedServiceName"
  connected_service_name          = betterado_serviceendpoint_generic.test2.service_endpoint_name
  method                          = %[5]q
  headers                         = "{\"contentType\":\"application/json\"}"
  body                            = "{\"params\":\"value\"}"
  completion_event                = "ApiResponse"
  success_criteria                = "eq(root['status'], '200')"
  url_suffix                      = "user/1"
  retry_interval                  = %[6]d
  variable_group_name             = betterado_variable_group.test.name
  timeout                         = %[7]d
}`, projectID, serviceConnectionName, variableGroupName, displayName, method, retryInterval, timeout)
}
