//go:build all || resource_check_task || resource_check_azure_function || resource_check_azure_monitor || data_check_task || data_check_azure_function || data_check_azure_monitor || resource_check_evaluate_artifact || data_check_evaluate_artifact || resource_pipeline_permissions || data_pipeline_permissions

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// checkTaskAzureFunctionDefinitionID is the task definition of the Invoke Azure Function check.
const checkTaskAzureFunctionDefinitionID = "537fdb7a-a601-4537-aa70-92645a2b5ce4"

// checkTaskQueryWorkItemsDefinitionID is the task definition of the Query work items gate, which no typed
// check type owns: betterado_check_task manages it. checkTaskQueryWorkItemsQueryID is a placeholder query id
// (the service does not evaluate it until a pipeline runs).
const (
	checkTaskQueryWorkItemsDefinitionID = "f1e4b0e6-017e-4819-8a48-ef19ae96e289"
	checkTaskQueryWorkItemsQueryID      = "11111111-2222-4333-8444-555555555555"
)

// checkTaskLiveCheck reads the check behind a resource node straight from the API.
func checkTaskLiveCheck(s *terraform.State, node string) (*pipelineschecksextras.CheckConfiguration, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", node)
	}
	id, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("resource %s has a non-integer id %q: %w", node, res.Primary.ID, err)
	}
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		return nil, err
	}
	projectID := res.Primary.Attributes["project_id"]
	return clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
		Project: &projectID,
		Id:      &id,
		Expand:  converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
	})
}

// checkTaskLiveSettings is the settings object of the live check as a generic map.
func checkTaskLiveSettings(check *pipelineschecksextras.CheckConfiguration) (map[string]interface{}, error) {
	raw, err := json.Marshal(check.Settings)
	if err != nil {
		return nil, err
	}
	var settings map[string]interface{}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, err
	}
	return settings, nil
}

// checkTaskLiveInputs asserts the live check carries the given task inputs (as strings), the
// given definition id, and the given top-level settings values.
func checkTaskLiveInputs(node, definitionID string, wantInputs map[string]string, wantSettings map[string]interface{}) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		check, err := checkTaskLiveCheck(s, node)
		if err != nil {
			return err
		}
		settings, err := checkTaskLiveSettings(check)
		if err != nil {
			return err
		}
		def, _ := settings["definitionRef"].(map[string]interface{})
		if got, _ := def["id"].(string); !strings.EqualFold(got, definitionID) {
			return fmt.Errorf("live definitionRef.id = %q, want %q", got, definitionID)
		}
		inputs, _ := settings["inputs"].(map[string]interface{})
		for k, want := range wantInputs {
			if got := fmt.Sprint(inputs[k]); got != want {
				return fmt.Errorf("live input %s = %q, want %q (inputs %v)", k, got, want, inputs)
			}
		}
		for k, want := range wantSettings {
			if got := fmt.Sprint(settings[k]); got != fmt.Sprint(want) {
				return fmt.Errorf("live settings.%s = %q, want %q", k, got, fmt.Sprint(want))
			}
		}
		return nil
	}
}

// checkTaskLiveEvidence stores the live check as demo evidence; capturing never fails a test.
func checkTaskLiveEvidence(label, node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		check, err := checkTaskLiveCheck(s, node)
		if err != nil || check == nil {
			return nil
		}
		res := s.RootModule().Resources[node]
		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%s?$expand=settings&api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), res.Primary.Attributes["project_id"], res.Primary.ID)
		_ = testutils.CaptureLiveEvidence(label, url, check)
		return nil
	}
}

// checkTaskLiveDestroyed passes once every check of the type in the state is gone; the service
// can serve a deleted check for a few seconds, so the lookup is retried.
func checkTaskLiveDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			return testutils.CheckPipelineCheckDestroyed(resourceType)(s)
		})
	}
}

// checkTaskEndpointHCL is the endpoint every task check test puts its check on.
func checkTaskEndpointHCL(projectID, endpointName string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = %q
  description           = "task check target"
  server_url            = "https://contoso.example/"
  username              = "test"
  password              = "test"
}
`, projectID, endpointName)
}

// checkTaskVariableGroupHCL is a variable group a check can link.
func checkTaskVariableGroupHCL(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_variable_group" "test" {
  project_id   = %q
  name         = %q
  allow_access = true
  variable {
    name  = "FOO"
    value = "BAR"
  }
}
`, projectID, name)
}

// checkTaskImportID is the import id of a check: "<project_id>/<check_id>".
func checkTaskImportID(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", node)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// checkTaskLiveTimeout asserts the live check holds the given timeout (minutes).
func checkTaskLiveTimeout(node string, want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		check, err := checkTaskLiveCheck(s, node)
		if err != nil {
			return err
		}
		if check.Timeout == nil || *check.Timeout != want {
			return fmt.Errorf("live timeout = %v, want %d", check.Timeout, want)
		}
		return nil
	}
}

// checkTaskHCLString renders a Go string as an HCL string literal, or null when it is empty.
func checkTaskHCLString(v string) string {
	if v == "" {
		return "null"
	}
	return strconv.Quote(v)
}

var checkTaskQueryWorkItemsVersion = func() string {
	if v := os.Getenv("C19S_QW_VERSION"); v != "" {
		return v
	}
	return "0.1.0"
}()
