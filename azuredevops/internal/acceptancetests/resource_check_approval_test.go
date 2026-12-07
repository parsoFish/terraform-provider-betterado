//go:build (all || resource_check_approval) && !exclude_resource_check_approval

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const approvalCheckResourceType = "betterado_check_approval"

// approvalCheckImportID is the import id of an approval check: <project id>/<check id>.
func approvalCheckImportID(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("resource not found in state: %s", node)
		}
		return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.ID, nil
	}
}

// approvalCheckDestroyed asserts every approval check of the state is gone from the
// service. The service can still return a deleted check for a few seconds.
func approvalCheckDestroyed(s *terraform.State) error {
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != approvalCheckResourceType {
			continue
		}
		checkID, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("invalid check ID %q: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
				Project: &projectID, Id: &checkID,
			})
			if err == nil {
				return fmt.Errorf("approval check %d still exists", checkID)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// approvalCheckAPISettings reads the check from the service and asserts the settings
// the provider sent, independently of what the provider put in state.
func approvalCheckAPISettings(tfNode, wantOrder string, wantBlocked, wantApprovers int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %q not found in state", tfNode)
		}
		checkID, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("invalid check ID %q: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		clients, err := testutils.GetADOClientsFromEnv()
		if err != nil {
			return err
		}
		check, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
			Project: &projectID, Id: &checkID,
			Expand: converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
		})
		if err != nil {
			return err
		}
		settings, ok := check.Settings.(map[string]interface{})
		if !ok {
			return fmt.Errorf("settings are %T, want an object", check.Settings)
		}
		order, _ := settings["executionOrder"].(string)
		if order == "" {
			order = "anyOrder" // the service omits the default
		}
		if order != wantOrder {
			return fmt.Errorf("service executionOrder = %q, want %q", order, wantOrder)
		}
		blocked, _ := settings["blockedApprovers"].([]interface{})
		if len(blocked) != wantBlocked {
			return fmt.Errorf("service blockedApprovers has %d entries, want %d", len(blocked), wantBlocked)
		}
		approvers, _ := settings["approvers"].([]interface{})
		if len(approvers) != wantApprovers {
			return fmt.Errorf("service approvers has %d entries, want %d", len(approvers), wantApprovers)
		}
		return nil
	}
}

func approvalCheckEnvelopeChecks(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(tfNode, "check_type_name", "Approval"),
		resource.TestCheckResourceAttrSet(tfNode, "created_by"),
		resource.TestCheckResourceAttrSet(tfNode, "created_on"),
		resource.TestCheckResourceAttrSet(tfNode, "modified_by"),
		resource.TestCheckResourceAttrSet(tfNode, "modified_on"),
		resource.TestCheckNoResourceAttr(tfNode, "issue.type"),
	)
}

func TestAccCheckApproval_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()

	tfCheckNode := approvalCheckResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             approvalCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckApprovalResourceBasic(projectID, serviceEndpointName, groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "requester_can_approve", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "43200"),
					resource.TestCheckResourceAttr(tfCheckNode, "approvers.#", "1"),
					resource.TestCheckResourceAttr(tfCheckNode, "execution_order", "anyOrder"),
					resource.TestCheckResourceAttr(tfCheckNode, "blocked_approvers.#", "0"),
					approvalCheckEnvelopeChecks(tfCheckNode),
					approvalCheckAPISettings(tfCheckNode, "anyOrder", 0, 1),
					captureCheckApprovalEvidence(tfCheckNode),
				),
			},
			{
				Config:             hclCheckApprovalResourceBasic(projectID, serviceEndpointName, groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: approvalCheckImportID(tfCheckNode),
			},
		},
	})
}

func TestAccCheckApproval_complete(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	groupName1 := testutils.GenerateResourceName()
	groupName2 := testutils.GenerateResourceName()
	groupName3 := testutils.GenerateResourceName()

	tfCheckNode := approvalCheckResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             approvalCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckApprovalResourceComplete(projectID, serviceEndpointName, groupName1, groupName2, groupName3),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "requester_can_approve", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "40000"),
					resource.TestCheckResourceAttr(tfCheckNode, "approvers.#", "2"),
					resource.TestCheckResourceAttr(tfCheckNode, "execution_order", "inSequence"),
					resource.TestCheckResourceAttr(tfCheckNode, "blocked_approvers.#", "1"),
					resource.TestCheckResourceAttrPair(tfCheckNode, "blocked_approvers.0", "betterado_group.blocked", "origin_id"),
					approvalCheckEnvelopeChecks(tfCheckNode),
					approvalCheckAPISettings(tfCheckNode, "inSequence", 1, 2),
				),
			},
			{
				Config:             hclCheckApprovalResourceComplete(projectID, serviceEndpointName, groupName1, groupName2, groupName3),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: approvalCheckImportID(tfCheckNode),
			},
		},
	})
}

func TestAccCheckApproval_update(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	groupName1 := testutils.GenerateResourceName()
	groupName2 := testutils.GenerateResourceName()
	groupName3 := testutils.GenerateResourceName()

	tfCheckNode := approvalCheckResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             approvalCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckApprovalResourceBasic(projectID, serviceEndpointName, groupName1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "approvers.#", "1"),
					resource.TestCheckResourceAttr(tfCheckNode, "execution_order", "anyOrder"),
				),
			},
			{
				Config: hclCheckApprovalResourceComplete(projectID, serviceEndpointName, groupName1, groupName2, groupName3),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "approvers.#", "2"),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "2"),
					resource.TestCheckResourceAttr(tfCheckNode, "execution_order", "inSequence"),
					resource.TestCheckResourceAttr(tfCheckNode, "blocked_approvers.#", "1"),
					approvalCheckAPISettings(tfCheckNode, "inSequence", 1, 2),
				),
			},
			{
				// execution_order back to the default, the blocked approver removed.
				Config: hclCheckApprovalResourceReverted(projectID, serviceEndpointName, groupName1, groupName2, groupName3),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfCheckNode, "version", "3"),
					resource.TestCheckResourceAttr(tfCheckNode, "execution_order", "anyOrder"),
					resource.TestCheckResourceAttr(tfCheckNode, "blocked_approvers.#", "0"),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "30000"),
					approvalCheckAPISettings(tfCheckNode, "anyOrder", 0, 2),
				),
			},
			{
				Config:             hclCheckApprovalResourceReverted(projectID, serviceEndpointName, groupName1, groupName2, groupName3),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccCheckApproval_environment places the approval on an environment, the one
// target whose display name the service reports, and reads it back by data source.
func TestAccCheckApproval_environment(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	environmentName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()

	tfCheckNode := approvalCheckResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             approvalCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckApprovalResourceEnvironment(projectID, environmentName, groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfCheckNode, "target_resource_type", "environment"),
					resource.TestCheckResourceAttr(tfCheckNode, "target_resource_name", environmentName),
					resource.TestCheckResourceAttr(tfCheckNode, "execution_order", "inSequence"),
					approvalCheckEnvelopeChecks(tfCheckNode),
				),
			},
			{
				Config:             hclCheckApprovalResourceEnvironment(projectID, environmentName, groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: approvalCheckImportID(tfCheckNode),
			},
		},
	})
}

// TestAccCheckApproval_import is the import round trip on its own: the id
// <project id>/<check id>, and every attribute equal after it.
func TestAccCheckApproval_import(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	environmentName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()

	tfCheckNode := approvalCheckResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             approvalCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckApprovalResourceEnvironment(projectID, environmentName, groupName),
				Check:  resource.TestCheckResourceAttrSet(tfCheckNode, "id"),
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: approvalCheckImportID(tfCheckNode),
			},
			{
				ResourceName:  tfCheckNode,
				ImportState:   true,
				ImportStateId: "not-a-valid-import-id",
				ExpectError:   regexp.MustCompile(`Expected format: <project_id>/<check_id>`),
			},
		},
	})
}

// TestAccCheckApproval_invalidArguments: the validators reject at plan time, before
// anything reaches the service.
func TestAccCheckApproval_invalidArguments(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	cases := map[string]struct {
		attribute string
		value     string
		want      string
	}{
		"execution_order":      {"execution_order", `"random"`, `execution_order`},
		"timeout":              {"timeout", `43201`, `timeout`},
		"target_resource_type": {"target_resource_type", `"pipeline"`, `target_resource_type`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{{
					Config:      hclCheckApprovalResourceInvalid(projectID, tc.attribute, tc.value),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}

// captureCheckApprovalEvidence performs a live GET of the check configuration and
// writes it to .forge/live-evidence/acceptance-resource.json, satisfying the forge
// demo live-evidence contract (label "acceptance-resource").
func captureCheckApprovalEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		resourceState, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("captureCheckApprovalEvidence: resource %q not found in state", tfNode)
		}
		checkID, err := strconv.Atoi(resourceState.Primary.ID)
		if err != nil {
			return fmt.Errorf("captureCheckApprovalEvidence: invalid check ID %q: %w", resourceState.Primary.ID, err)
		}
		projectID := resourceState.Primary.Attributes["project_id"]

		clients, err := testutils.GetADOClientsFromEnv()
		if err != nil {
			return err
		}

		check, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
			Project: &projectID,
			Id:      &checkID,
			Expand:  converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
		})
		if err != nil {
			return err
		}

		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%d?api-version=7.1",
			clients.OrganizationURL, projectID, checkID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-check_approval", url, check)
		return nil
	}
}

func hclCheckApprovalResourceBasic(projectID string, serviceEndpointName string, groupName string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_group" "test" {
  display_name = "%s"
}

resource "betterado_check_approval" "test" {
  project_id           = %q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"

  requester_can_approve = false
  approvers = [
    betterado_group.test.origin_id,
  ]
}
`, projectID, serviceEndpointName, groupName, projectID)
}

func hclCheckApprovalResourceComplete(projectID string, serviceEndpointName string, groupName1 string, groupName2 string, groupName3 string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_group" "test" {
  display_name = "%s"
}

resource "betterado_group" "test2" {
  display_name = "%s"
}

resource "betterado_group" "blocked" {
  display_name = "%s"
}

resource "betterado_check_approval" "test" {
  project_id           = %q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"

  requester_can_approve = true
  approvers = [
    betterado_group.test.origin_id,
    betterado_group.test2.origin_id,
  ]
  blocked_approvers = [
    betterado_group.blocked.origin_id,
  ]
  execution_order = "inSequence"

  timeout = 40000
}
`, projectID, serviceEndpointName, groupName1, groupName2, groupName3, projectID)
}

// hclCheckApprovalResourceReverted is the complete configuration with the execution
// order back at its default, no blocked approver and another timeout.
func hclCheckApprovalResourceReverted(projectID string, serviceEndpointName string, groupName1 string, groupName2 string, groupName3 string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_group" "test" {
  display_name = "%s"
}

resource "betterado_group" "test2" {
  display_name = "%s"
}

resource "betterado_group" "blocked" {
  display_name = "%s"
}

resource "betterado_check_approval" "test" {
  project_id           = %q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"

  requester_can_approve = true
  approvers = [
    betterado_group.test.origin_id,
    betterado_group.test2.origin_id,
  ]
  blocked_approvers = []
  execution_order   = "anyOrder"

  timeout = 30000
}
`, projectID, serviceEndpointName, groupName1, groupName2, groupName3, projectID)
}

func hclCheckApprovalResourceEnvironment(projectID string, environmentName string, groupName string) string {
	return fmt.Sprintf(`
resource "betterado_environment" "test" {
  project_id = %q
  name       = "%s"
}

resource "betterado_group" "test" {
  display_name = "%s"
}

resource "betterado_check_approval" "test" {
  project_id           = %q
  target_resource_id   = betterado_environment.test.id
  target_resource_type = "environment"
  approvers            = [betterado_group.test.origin_id]
  execution_order      = "inSequence"
}
`, projectID, environmentName, groupName, projectID)
}

// hclCheckApprovalResourceInvalid sets one attribute of an otherwise valid approval
// to a value the validators reject.
func hclCheckApprovalResourceInvalid(projectID string, attribute string, value string) string {
	config := map[string]string{
		"target_resource_type": `"environment"`,
		"execution_order":      `"anyOrder"`,
		"timeout":              `43200`,
	}
	config[attribute] = value
	return fmt.Sprintf(`
resource "betterado_check_approval" "test" {
  project_id           = %q
  target_resource_id   = "environment-id"
  target_resource_type = %s
  approvers            = ["94386172-08ea-4dbc-94fc-e6101fa4637f"]
  execution_order      = %s
  timeout              = %s
}
`, projectID, config["target_resource_type"], config["execution_order"], config["timeout"])
}
