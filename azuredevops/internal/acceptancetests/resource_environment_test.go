//go:build (all || resource_environment || data_environment) && !(exclude_resource_environment && exclude_data_environment)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Verifies that the following sequence of events occurs without error:
//
//	(1) TF apply creates environment in the standing fixture project
//	(2) TF state values are set
//	(3) Environment can be queried by ID and has expected name
//	(4) TF apply updates environment with new name
//	(5) Environment can be queried by ID and has expected name (live evidence captured)
//	(6) Idempotency re-plan produces no diff
//	(7) Import round-trip succeeds
//	(8) TF destroy deletes environment
//	(9) Environment can no longer be queried by ID
func TestAccEnvironment_CreateAndUpdate(t *testing.T) {
	environmentNameFirst := testutils.GenerateResourceName()
	environmentNameSecond := testutils.GenerateResourceName()
	tfNode := "betterado_environment.environment"
	var firstCreatedOn, firstModifiedOn string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentResource(environmentNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", environmentNameFirst),
					resource.TestCheckResourceAttr(tfNode, "description", ""),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					checkEnvironmentExists(environmentNameFirst),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_by"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_on"),
					resource.TestCheckResourceAttr(tfNode, "resources.#", "0"),
					checkEnvironmentComputedFieldsMatchAPI(tfNode),
					captureAttr(tfNode, "created_on", &firstCreatedOn),
					captureAttr(tfNode, "last_modified_on", &firstModifiedOn),
				),
			},
			{
				Config: hclEnvironmentResource(environmentNameSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", environmentNameSecond),
					resource.TestCheckResourceAttr(tfNode, "description", ""),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					checkEnvironmentExists(environmentNameSecond),
					checkEnvironmentComputedFieldsMatchAPI(tfNode),
					resource.TestCheckResourceAttrPtr(tfNode, "created_on", &firstCreatedOn),
					checkNotBefore(tfNode, "last_modified_on", &firstModifiedOn),
					captureEnvironmentEvidence(tfNode),
				),
			},
			// Idempotency — no perpetual diff
			{
				Config:             hclEnvironmentResource(environmentNameSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Resource Acceptance Testing https://www.terraform.io/docs/extend/resources/import.html#resource-acceptance-testing-implementation
				ResourceName:      tfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// hclEnvironmentResource creates an environment in the standing fixture project.
// Uses an existing project instead of creating a new one to avoid the 1000-project org limit.
func hclEnvironmentResource(environmentName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_environment" "environment" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = ""
}
`, environmentName, SharedFixtureProjectName)
}

// checkEnvironmentExists verifies the environment exists in AzDO with the expected name.
func checkEnvironmentExists(expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_environment.environment"]
		if !ok {
			return fmt.Errorf("Did not find an environment in the TF state")
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("parse ID error, ID: %v. Error= %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]

		environment, err := clients.TaskAgentClient.GetEnvironmentById(context.Background(), taskagent.GetEnvironmentByIdArgs{
			Project:       converter.String(projectID),
			EnvironmentId: &id,
		})
		if err != nil {
			return fmt.Errorf("Environment with ID=%d cannot be found!. Error=%v", id, err)
		}

		if *environment.Name != expectedName {
			return fmt.Errorf("Environment with ID=%d has Name=%s, but expected Name=%s", id, *environment.Name, expectedName)
		}

		return nil
	}
}

// checkEnvironmentDestroyed verifies that environments referenced in the state are gone.
func checkEnvironmentDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_environment" {
			continue
		}

		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Environment ID=%s cannot be parsed. Error=%v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]

		// indicates the environment still exists - this should fail the test
		if err := testutils.EventuallyGone(func() error {
			if _, err := clients.TaskAgentClient.GetEnvironmentById(context.Background(), taskagent.GetEnvironmentByIdArgs{
				Project:       converter.String(projectID),
				EnvironmentId: &id,
			}); err == nil {
				return fmt.Errorf("Environment ID %d should not exist", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}

	return nil
}

// captureEnvironmentEvidence performs a real live API GET and writes forge demo
// live-evidence to .forge/live-evidence/acceptance-resource-environment.json (AC3).
// Best-effort: never fails the test.
func captureEnvironmentEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		envIDStr := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		envID, err := strconv.Atoi(envIDStr)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		env, err := clients.TaskAgentClient.GetEnvironmentById(context.Background(), taskagent.GetEnvironmentByIdArgs{
			EnvironmentId: &envID,
			Project:       &projectID,
		})
		if err != nil || env == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/environments/%s?api-version=7.1", orgURL, projectID, envIDStr)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-environment", url, env)
		return nil
	}
}

// checkEnvironmentComputedFieldsMatchAPI compares the computed attributes in state with a direct API read.
func checkEnvironmentComputedFieldsMatchAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("Did not find %s in the TF state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("parse ID error, ID: %v. Error= %v", res.Primary.ID, err)
		}
		expand := taskagent.EnvironmentExpandsValues.ResourceReferences
		env, err := clients.TaskAgentClient.GetEnvironmentById(context.Background(), taskagent.GetEnvironmentByIdArgs{
			Project:       converter.String(res.Primary.Attributes["project_id"]),
			EnvironmentId: &id,
			Expands:       &expand,
		})
		if err != nil {
			return fmt.Errorf("Environment with ID=%d cannot be found!. Error=%v", id, err)
		}
		attrs := res.Primary.Attributes
		if env.CreatedBy == nil || env.CreatedBy.DisplayName == nil || attrs["created_by"] != *env.CreatedBy.DisplayName {
			return fmt.Errorf("created_by in state is %q, API has %+v", attrs["created_by"], env.CreatedBy)
		}
		if env.LastModifiedBy == nil || env.LastModifiedBy.DisplayName == nil || attrs["last_modified_by"] != *env.LastModifiedBy.DisplayName {
			return fmt.Errorf("last_modified_by in state is %q, API has %+v", attrs["last_modified_by"], env.LastModifiedBy)
		}
		if env.CreatedOn == nil || !sameInstant(attrs["created_on"], env.CreatedOn.Time) {
			return fmt.Errorf("created_on in state is %q, API has %+v", attrs["created_on"], env.CreatedOn)
		}
		if env.LastModifiedOn == nil || !sameInstant(attrs["last_modified_on"], env.LastModifiedOn.Time) {
			return fmt.Errorf("last_modified_on in state is %q, API has %+v", attrs["last_modified_on"], env.LastModifiedOn)
		}
		want := 0
		if env.Resources != nil {
			want = len(*env.Resources)
		}
		if attrs["resources.#"] != strconv.Itoa(want) {
			return fmt.Errorf("resources.# in state is %q, API has %d", attrs["resources.#"], want)
		}
		return nil
	}
}

func sameInstant(stateValue string, apiValue time.Time) bool {
	parsed, err := time.Parse(time.RFC3339Nano, stateValue)
	return err == nil && parsed.Equal(apiValue)
}

// captureAttr stores the value of an attribute for a later step.
func captureAttr(tfNode, attr string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("Did not find %s in the TF state", tfNode)
		}
		*dst = res.Primary.Attributes[attr]
		return nil
	}
}

// checkNotBefore asserts that a timestamp attribute is not earlier than a value captured in an earlier step.
func checkNotBefore(tfNode, attr string, earlier *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("Did not find %s in the TF state", tfNode)
		}
		now, err := time.Parse(time.RFC3339Nano, res.Primary.Attributes[attr])
		if err != nil {
			return fmt.Errorf("%s is not a timestamp: %v", attr, err)
		}
		before, err := time.Parse(time.RFC3339Nano, *earlier)
		if err != nil {
			return fmt.Errorf("captured %s is not a timestamp: %v", attr, err)
		}
		if now.Before(before) {
			return fmt.Errorf("%s went backwards: %s < %s", attr, now, before)
		}
		return nil
	}
}

// TestAccEnvironment_invalidArguments checks that the resource rejects arguments the API rejects;
// none of these reach the API.
func TestAccEnvironment_invalidArguments(t *testing.T) {
	const projectID = "00000000-0000-0000-0000-000000000001"
	cases := map[string]struct {
		projectID string
		name      string
		expect    string
	}{
		"name with a forbidden character": {projectID, "bad/name", `(?s)Invalid environment name`},
		"empty name":                      {projectID, "", `(?s)must not be empty`},
		"name too long":                   {projectID, strings.Repeat("a", 128), `(?s)Invalid environment name`},
		"project id not a uuid":           {"not-a-uuid", "fine", `"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: fmt.Sprintf(`resource "betterado_environment" "test" {
  project_id = %q
  name       = %q
}`, tc.projectID, tc.name),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(tc.expect),
					},
				},
			})
		})
	}
}
