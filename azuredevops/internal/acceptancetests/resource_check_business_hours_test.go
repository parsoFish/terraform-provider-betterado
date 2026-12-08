//go:build (all || resource_check_business_hours) && !exclude_resource_check_business_hours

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

const businessHoursResourceType = "betterado_check_business_hours"

// businessHoursLive reads the check behind a resource node straight from the API.
func businessHoursLive(res *terraform.ResourceState) (*pipelineschecksextras.CheckConfiguration, error) {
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

// checkBusinessHoursDestroyed asserts every business hours check of the state is gone from the
// service. The service can still serve a deleted check for a few seconds, so each lookup is retried.
func checkBusinessHoursDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			err := testutils.EventuallyGone(func() error {
				_, err := businessHoursLive(res)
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

// checkBusinessHoursLive asserts the check read back from the service matches what was
// written, and captures the response once as live evidence.
func checkBusinessHoursLive(tfNode, displayName string, retryInterval int, linkedVariableGroup string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		check, err := businessHoursLive(res)
		if err != nil {
			return err
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%s?$expand=settings&api-version=7.1-preview.1", orgURL, res.Primary.Attributes["project_id"], res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-check_business_hours", url, check)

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

func businessHoursImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("%s not found in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// businessHoursComputedChecks asserts what the service fills in is populated.
func businessHoursComputedChecks(tfNode string) resource.TestCheckFunc {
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

func TestAccCheckBusinessHours_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	checkName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	startTime := "01:20"
	endTime := "03:20"

	tfCheckNode := businessHoursResourceType + ".test"
	config := hclCheckBusinessHoursResourceBasic(projectID, serviceEndpointName, checkName, startTime, endTime)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBusinessHoursDestroyed(businessHoursResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkName),
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttrPair(tfCheckNode, "target_resource_id", "betterado_serviceendpoint_generic.test", "id"),
					resource.TestCheckResourceAttr(tfCheckNode, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", checkName),
					resource.TestCheckResourceAttr(tfCheckNode, "start_time", startTime),
					resource.TestCheckResourceAttr(tfCheckNode, "end_time", endTime),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "1440"),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "1"),
					resource.TestCheckNoResourceAttr(tfCheckNode, "linked_variable_group"),
					resource.TestCheckNoResourceAttr(tfCheckNode, "retry_interval"),
					businessHoursComputedChecks(tfCheckNode),
					checkBusinessHoursLive(tfCheckNode, checkName, 0, ""),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateIdFunc: businessHoursImportID(tfCheckNode),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccCheckBusinessHours_complete(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	checkName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	variableGroupName := testutils.GenerateResourceName()
	variableGroupSecond := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()

	tfCheckNode := businessHoursResourceType + ".test"
	config := hclCheckBusinessHoursResourceComplete(projectID, serviceEndpointName, variableGroupName, variableGroupSecond, "vg", checkName, "01:20", "02:20", "UTC", "true", "false", 5, 50000)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBusinessHoursDestroyed(businessHoursResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkName),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", checkName),
					resource.TestCheckResourceAttr(tfCheckNode, "start_time", "01:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "end_time", "02:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "time_zone", "UTC"),
					resource.TestCheckResourceAttr(tfCheckNode, "monday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "tuesday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "wednesday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "thursday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "friday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "saturday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "sunday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "50000"),
					resource.TestCheckResourceAttr(tfCheckNode, "linked_variable_group", variableGroupName),
					resource.TestCheckResourceAttr(tfCheckNode, "retry_interval", "5"),
					businessHoursComputedChecks(tfCheckNode),
					checkBusinessHoursLive(tfCheckNode, checkName, 5, variableGroupName),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Update every optional setting: the version moves with the write.
			{
				Config: hclCheckBusinessHoursResourceComplete(projectID, serviceEndpointName, variableGroupName, variableGroupSecond, "vg2", renamed, "03:20", "04:20", "AUS Central Standard Time", "false", "true", 9, 60000),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, renamed),
					resource.TestCheckResourceAttr(tfCheckNode, "display_name", renamed),
					resource.TestCheckResourceAttr(tfCheckNode, "start_time", "03:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "end_time", "04:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "time_zone", "AUS Central Standard Time"),
					resource.TestCheckResourceAttr(tfCheckNode, "monday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "tuesday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "60000"),
					resource.TestCheckResourceAttr(tfCheckNode, "retry_interval", "9"),
					resource.TestCheckResourceAttr(tfCheckNode, "linked_variable_group", variableGroupSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "2"),
					checkBusinessHoursLive(tfCheckNode, renamed, 9, variableGroupSecond),
				),
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateIdFunc: businessHoursImportID(tfCheckNode),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccCheckBusinessHours_update(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	checkNameFirst := testutils.GenerateResourceName()
	checkNameSecond := testutils.GenerateResourceName()

	tfCheckNode := businessHoursResourceType + ".test"
	first := hclCheckBusinessHoursResourceBasic(projectID, serviceEndpointName, checkNameFirst, "01:20", "02:20")
	updated := hclCheckBusinessHoursResourceUpdate(projectID, serviceEndpointName, checkNameSecond, "03:20", "04:20", "AUS Central Standard Time")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBusinessHoursDestroyed(businessHoursResourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkNameFirst),
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "start_time", "01:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "end_time", "02:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "time_zone", "UTC"),
					resource.TestCheckResourceAttr(tfCheckNode, "monday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "sunday", "false"),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(tfCheckNode, checkNameSecond),
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "start_time", "03:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "end_time", "04:20"),
					resource.TestCheckResourceAttr(tfCheckNode, "time_zone", "AUS Central Standard Time"),
					resource.TestCheckResourceAttr(tfCheckNode, "monday", "false"),
					resource.TestCheckResourceAttr(tfCheckNode, "wednesday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "thursday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "friday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "saturday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "sunday", "true"),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", "50000"),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "2"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// The schema refuses what the API refuses, at plan time and before any call.
func TestAccCheckBusinessHours_validators(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	config := func(project, targetID, targetType, displayName, timeout string) string {
		return fmt.Sprintf(`
resource "betterado_check_business_hours" "test" {
  project_id           = %s
  target_resource_id   = %s
  target_resource_type = %s
  display_name         = %s
  time_zone            = "UTC"
  start_time           = "09:00"
  end_time             = "17:00"
  monday               = true
  timeout              = %s
}`, project, targetID, targetType, displayName, timeout)
	}
	valid := func() (string, string, string, string, string) {
		return fmt.Sprintf("%q", projectID), `"1"`, `"endpoint"`, `"hours"`, "1440"
	}
	p, i, ty, d, to := valid()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config(`"not-a-uuid"`, i, ty, d, to), PlanOnly: true, ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`)},
			{Config: config(p, `"  "`, ty, d, to), PlanOnly: true, ExpectError: regexp.MustCompile(`must not be blank`)},
			{Config: config(p, i, `"pipeline"`, d, to), PlanOnly: true, ExpectError: regexp.MustCompile(`target_resource_type value must be one of`)},
			{Config: config(p, i, ty, `""`, to), PlanOnly: true, ExpectError: regexp.MustCompile(`display_name string length must be at least 1`)},
			{Config: config(p, i, ty, d, "0"), PlanOnly: true, ExpectError: regexp.MustCompile(`timeout value must be between 1 and`)},
		},
	})
}

func hclCheckBusinessHoursResourceBasic(projectID string, serviceEndpointName string, checkName string, startTime string, endTime string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_business_hours" "test" {
  project_id           = %q
  display_name         = "%s"
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  time_zone            = "UTC"
  start_time           = "%s"
  end_time             = "%s"
  monday               = true
}`, projectID, serviceEndpointName, projectID, checkName, startTime, endTime)
}

// hclCheckBusinessHoursResourceComplete sets every optional attribute to a non-default value.
// Two variable groups exist; linkedGroup ("vg" or "vg2") names the one the check links to.
func hclCheckBusinessHoursResourceComplete(projectID, serviceEndpointName, variableGroupName, variableGroupSecond, linkedGroup, checkName, startTime, endTime, timeZone, monday, tuesday string, retryInterval, timeout int) string {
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
  description  = "linked to the business hours check"
  allow_access = true
  variable {
    name  = "key1"
    value = "value1"
  }
}

resource "betterado_variable_group" "vg2" {
  project_id   = %[1]q
  name         = "%[4]s"
  description  = "second group the business hours check is re-linked to"
  allow_access = true
  variable {
    name  = "key2"
    value = "value2"
  }
}

resource "betterado_check_business_hours" "test" {
  project_id            = %[1]q
  display_name          = "%[5]s"
  target_resource_id    = betterado_serviceendpoint_generic.test.id
  target_resource_type  = "endpoint"
  start_time            = "%[6]s"
  end_time              = "%[7]s"
  time_zone             = "%[8]s"
  monday                = %[9]s
  tuesday               = %[10]s
  linked_variable_group = betterado_variable_group.%[11]s.name
  retry_interval        = %[12]d
  timeout               = %[13]d
}`, projectID, serviceEndpointName, variableGroupName, variableGroupSecond, checkName, startTime, endTime, timeZone, monday, tuesday, linkedGroup, retryInterval, timeout)
}

func hclCheckBusinessHoursResourceUpdate(projectID string, serviceEndpointName string, checkName string, startTime string, endTime string, timeZone string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_business_hours" "test" {
  project_id           = %q
  display_name         = "%s"
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  start_time           = "%s"
  end_time             = "%s"
  time_zone            = "%s"
  monday               = false
  tuesday              = false
  wednesday            = true
  thursday             = true
  friday               = true
  saturday             = true
  sunday               = true
  timeout              = 50000
}`, projectID, serviceEndpointName, projectID, checkName, startTime, endTime, timeZone)
}
