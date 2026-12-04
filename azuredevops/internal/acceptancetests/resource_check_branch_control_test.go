//go:build (all || resource_check_branch_control) && !exclude_resource_check_branch_control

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const branchControlResourceType = "betterado_check_branch_control"

// branchControlLive reads the check behind a resource node straight from the API.
func branchControlLive(res *terraform.ResourceState) (*pipelineschecksextras.CheckConfiguration, error) {
	checkID, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return nil, err
	}
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		return nil, err
	}
	projectID := res.Primary.Attributes["project_id"]
	return clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
		Project: &projectID, Id: &checkID,
		Expand: converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
	})
}

// checkBranchControlDestroyed asserts every branch control check of the state is gone from the
// service. The service can still serve a deleted check for a few seconds, so each lookup is retried.
func checkBranchControlDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			err := testutils.EventuallyGone(func() error {
				_, err := branchControlLive(res)
				if err == nil {
					return fmt.Errorf("check %s still exists after destroy", res.Primary.ID)
				}
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}

// checkBranchControlLive asserts the check read back from the service matches what the
// state holds, and captures the response once as live evidence.
func checkBranchControlLive(tfNode, displayName string, retryInterval int, linkedVariableGroup string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		check, err := branchControlLive(res)
		if err != nil {
			return err
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%s?$expand=settings&api-version=7.1-preview.1", orgURL, res.Primary.Attributes["project_id"], res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-check_branch_control", url, check)

		settings, ok := check.Settings.(map[string]interface{})
		if !ok {
			return fmt.Errorf("settings of the check are %T, want an object", check.Settings)
		}
		if got := settings["displayName"]; got != displayName {
			return fmt.Errorf("displayName on the service is %v, want %s", got, displayName)
		}
		if retryInterval > 0 {
			if got, ok := settings["retryInterval"].(float64); !ok || int(got) != retryInterval {
				return fmt.Errorf("retryInterval on the service is %v, want %d", settings["retryInterval"], retryInterval)
			}
		}
		if linkedVariableGroup != "" {
			if got := settings["linkedVariableGroup"]; got != linkedVariableGroup {
				return fmt.Errorf("linkedVariableGroup on the service is %v, want %s", got, linkedVariableGroup)
			}
		}
		return nil
	}
}

func branchControlImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("%s not found in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// branchControlComputedChecks asserts what the service fills in is populated.
func branchControlComputedChecks(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(tfNode, "id"),
		resource.TestCheckResourceAttrSet(tfNode, "target_resource_name"),
		resource.TestCheckResourceAttrSet(tfNode, "check_type_name"),
		resource.TestCheckResourceAttrSet(tfNode, "created_by"),
		resource.TestCheckResourceAttrSet(tfNode, "created_on"),
		resource.TestCheckResourceAttrSet(tfNode, "modified_by"),
		resource.TestCheckResourceAttrSet(tfNode, "modified_on"),
		resource.TestCheckNoResourceAttr(tfNode, "issue.type"),
	)
}

func TestAccCheckBranchControl_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	checkName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	branches := "refs/heads/main"

	tfCheckNode := branchControlResourceType + ".test"
	config := hclBranchControlCheckResourceBasic(projectID, serviceEndpointName, checkName, branches)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBranchControlDestroyed(branchControlResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkName),
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "allowed_branches", branches),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", checkName),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "1440"),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "1"),
					resource.TestCheckResourceAttr(tfCheckNode, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttrPair(tfCheckNode, "target_resource_id", "betterado_serviceendpoint_generic.test", "id"),
					branchControlComputedChecks(tfCheckNode),
					checkBranchControlLive(tfCheckNode, checkName, 0, ""),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateIdFunc: branchControlImportID(tfCheckNode),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccCheckBranchControl_complete(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	checkName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	variableGroupName := testutils.GenerateResourceName()
	variableGroupSecond := testutils.GenerateResourceName()
	branches := "refs/heads/main"
	renamed := testutils.GenerateResourceName()

	tfCheckNode := branchControlResourceType + ".test"
	config := hclBranchControlCheckResourceComplete(projectID, serviceEndpointName, variableGroupName, variableGroupSecond, "vg", checkName, branches, "true", 5, 50000)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBranchControlDestroyed(branchControlResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkName),
					resource.TestCheckResourceAttr(tfCheckNode, "allowed_branches", branches),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", checkName),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "50000"),
					resource.TestCheckResourceAttr(tfCheckNode, "verify_branch_protection", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "ignore_unknown_protection_status", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "linked_variable_group", variableGroupName),
					resource.TestCheckResourceAttr(tfCheckNode, "retry_interval", "5"),
					branchControlComputedChecks(tfCheckNode),
					checkBranchControlLive(tfCheckNode, checkName, 5, variableGroupName),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Update every optional setting: the version moves with the write.
			{
				Config: hclBranchControlCheckResourceComplete(projectID, serviceEndpointName, variableGroupName, variableGroupSecond, "vg2", renamed, branches, "false", 9, 60000),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, renamed),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", renamed),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "60000"),
					resource.TestCheckResourceAttr(tfCheckNode, "ignore_unknown_protection_status", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "retry_interval", "9"),
					resource.TestCheckResourceAttr(tfCheckNode, "linked_variable_group", variableGroupSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "2"),
					checkBranchControlLive(tfCheckNode, renamed, 9, variableGroupSecond),
				),
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateIdFunc: branchControlImportID(tfCheckNode),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccCheckBranchControl_update(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	checkNameFirst := testutils.GenerateResourceName()
	branchesFirst := "refs/heads/main"

	checkNameSecond := testutils.GenerateResourceName()
	branchesSecond := "refs/heads/master"

	tfCheckNode := branchControlResourceType + ".test"
	updated := hclBranchControlCheckResourceUpdate(projectID, serviceEndpointName, checkNameSecond, branchesSecond)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBranchControlDestroyed(branchControlResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclBranchControlCheckResourceBasic(projectID, serviceEndpointName, checkNameFirst, branchesFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkNameFirst),
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "allowed_branches", branchesFirst),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", checkNameFirst),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkNameSecond),
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "allowed_branches", branchesSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", checkNameSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "50000"),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "2"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// ignore_unknown_protection_status = true without verify_branch_protection used to apply and then
// fail with "Provider produced inconsistent result after apply"; it is now refused at plan time.
func TestAccCheckBranchControl_ignoreUnknownNeedsVerify(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_check_branch_control" "test" {
  project_id                       = %q
  target_resource_id               = "1"
  target_resource_type             = "endpoint"
  verify_branch_protection         = false
  ignore_unknown_protection_status = true
}`, projectID),
				ExpectError: regexp.MustCompile(`can only be true when\s+verify_branch_protection is true`),
			},
		},
	})
}

func hclBranchControlCheckResourceBasic(projectID string, serviceEndpointName string, checkName string, branches string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_branch_control" "test" {
  project_id           = %q
  display_name         = "%s"
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  allowed_branches     = "%s"
  target_resource_type = "endpoint"
}`, projectID, serviceEndpointName, projectID, checkName, branches)
}

// hclBranchControlCheckResourceComplete sets every optional attribute to a non-default value.
// Two variable groups exist; linkedGroup ("vg" or "vg2") names the one the check links to.
func hclBranchControlCheckResourceComplete(projectID, serviceEndpointName, variableGroupName, variableGroupSecond, linkedGroup, checkName, branches, ignoreUnknown string, retryInterval, timeout int) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %[1]q
  service_endpoint_name = "%[2]s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_variable_group" "vg" {
  project_id   = %[1]q
  name         = "%[3]s"
  description  = "linked to the branch control check"
  allow_access = true
  variable = [
    {
      name  = "key1"
      value = "value1"
    },
  ]
}

resource "betterado_variable_group" "vg2" {
  project_id   = %[1]q
  name         = "%[4]s"
  description  = "second group the branch control check is re-linked to"
  allow_access = true
  variable = [
    {
      name  = "key2"
      value = "value2"
    },
  ]
}

resource "betterado_check_branch_control" "test" {
  project_id                       = %[1]q
  display_name                     = "%[5]s"
  target_resource_id               = betterado_serviceendpoint_generic.test.id
  target_resource_type             = "endpoint"
  allowed_branches                 = "%[6]s"
  verify_branch_protection         = true
  ignore_unknown_protection_status = %[7]s
  linked_variable_group            = betterado_variable_group.%[8]s.name
  retry_interval                   = %[9]d
  timeout                          = %[10]d
}`, projectID, serviceEndpointName, variableGroupName, variableGroupSecond, checkName, branches, ignoreUnknown, linkedGroup, retryInterval, timeout)
}

func hclBranchControlCheckResourceUpdate(projectID string, serviceEndpointName string, checkName string, branches string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_branch_control" "test" {
  project_id                       = %q
  display_name                     = "%s"
  target_resource_id               = betterado_serviceendpoint_generic.test.id
  target_resource_type             = "endpoint"
  allowed_branches                 = "%s"
  verify_branch_protection         = true
  ignore_unknown_protection_status = false
  timeout                          = 50000
}`, projectID, serviceEndpointName, projectID, checkName, branches)
}
