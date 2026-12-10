//go:build (all || resource_test_plan) && !exclude_resource_test_plan

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// testPlanLicenceEnvVar names the opt-in for every test that creates a test
// plan. The service refuses plan creation ("You are not authorized to access
// this API") unless the caller holds the Basic + Test Plans access level, a
// paid licence this suite never buys. Set it to 1 where the PAT owner has it.
const testPlanLicenceEnvVar = "AZDO_TEST_TESTPLAN_LICENCE"

func testPlanRequireLicence(t *testing.T) {
	t.Helper()
	if os.Getenv(testPlanLicenceEnvVar) == "" {
		t.Skipf("creating a test plan needs the Basic + Test Plans access level; %s not set", testPlanLicenceEnvVar)
	}
}

// testPlanImportID builds "<project_id>/<plan_id>" from the planned resource.
func testPlanImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("testPlanImportID: %s not in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// testPlanCallerID returns the ID of the identity the PAT authenticates as,
// from the connection data (a GET), for the owner attribute.
func testPlanCallerID(t *testing.T) string {
	t.Helper()
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	req, err := http.NewRequest(http.MethodGet, orgURL+"/_apis/connectionData", nil)
	if err != nil {
		t.Fatalf("testPlanCallerID: build request: %v", err)
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("testPlanCallerID: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("testPlanCallerID: connectionData returned %s", resp.Status)
	}
	var data struct {
		AuthenticatedUser struct {
			ID string `json:"id"`
		} `json:"authenticatedUser"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		t.Fatalf("testPlanCallerID: decode: %v", err)
	}
	if data.AuthenticatedUser.ID == "" {
		t.Fatal("testPlanCallerID: connectionData carries no authenticated user id")
	}
	return data.AuthenticatedUser.ID
}

// testPlanCompletedBuildID returns the ID of a completed build in the shared
// fixture project; the plan only references it, nothing is queued. It skips
// the test when the project holds none.
func testPlanCompletedBuildID(t *testing.T) int {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("testPlanCompletedBuildID: build client: %v", err)
	}
	project := SharedFixtureProjectName
	status := build.BuildStatusValues.Completed
	top := 1
	result, err := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{
		Project:      &project,
		StatusFilter: &status,
		Top:          &top,
	})
	if err != nil {
		t.Fatalf("testPlanCompletedBuildID: GetBuilds: %v", err)
	}
	if result == nil || len(result.Value) == 0 || result.Value[0].Id == nil {
		t.Skip("testPlanCompletedBuildID: the shared fixture project holds no completed build")
	}
	return *result.Value[0].Id
}

// ── TestAccTestPlan_fields ────────────────────────────────────────────────────

// TestAccTestPlan_fields sets the optional plan attributes to non-default
// values, asserts them on read-back, changes them, and imports the result.
func TestAccTestPlan_fields(t *testing.T) {
	testPlanRequireLicence(t)
	name := testutils.GenerateResourceName()
	owner := testPlanCallerID(t)
	tfNode := "betterado_test_plan.fields"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestPlanFields(name, owner, "first description", "Active", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "first description"),
					resource.TestCheckResourceAttr(tfNode, "state", "Active"),
					resource.TestCheckResourceAttr(tfNode, "owner", owner),
					resource.TestCheckResourceAttr(tfNode, "sync_outcome_across_suites", "true"),
					resource.TestCheckResourceAttr(tfNode, "start_date", "2031-02-01T00:00:00Z"),
					resource.TestCheckResourceAttr(tfNode, "end_date", "2031-03-01T00:00:00Z"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
					resource.TestCheckResourceAttrSet(tfNode, "updated_by"),
					resource.TestCheckResourceAttrSet(tfNode, "updated_date"),
					testPlanCheckAgainstAPI(tfNode, func(got testPlanAPIView) error {
						if got.description != "first description" || !got.syncOutcome {
							return fmt.Errorf("the service holds description %q and sync_outcome_across_suites %v", got.description, got.syncOutcome)
						}
						return nil
					}),
				),
			},
			{Config: hclTestPlanFields(name, owner, "first description", "Active", true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclTestPlanFields(name, owner, "second description", "Inactive", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "second description"),
					resource.TestCheckResourceAttr(tfNode, "state", "Inactive"),
					resource.TestCheckResourceAttr(tfNode, "sync_outcome_across_suites", "false"),
				),
			},
			{Config: hclTestPlanFields(name, owner, "second description", "Inactive", false), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testPlanImportID(tfNode),
			},
		},
	})
}

// TestAccTestPlan_buildReference points a plan at a build definition and a
// completed build; the plan reads the build definition's name back.
func TestAccTestPlan_buildReference(t *testing.T) {
	testPlanRequireLicence(t)
	name := testutils.GenerateResourceName()
	buildID := testPlanCompletedBuildID(t)
	tfNode := "betterado_test_plan.build_ref"
	tfDef := "betterado_build_definition.build_ref"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestPlanBuildReference(name, buildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "build_id", strconv.Itoa(buildID)),
					resource.TestCheckResourceAttrPair(tfNode, "build_definition_id", tfDef, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "build_definition_name", tfDef, "name"),
				),
			},
			{Config: hclTestPlanBuildReference(name, buildID), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testPlanImportID(tfNode),
			},
		},
	})
}

// TestAccTestPlan_releaseReference points a plan at a release definition and
// one of its environments.
func TestAccTestPlan_releaseReference(t *testing.T) {
	testPlanRequireLicence(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_test_plan.release_ref"
	tfRel := "betterado_release_definition.release_ref"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestPlanReleaseReference(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "release_definition_id", tfRel, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "release_environment_definition_id", tfRel, "stages.0.id"),
				),
			},
			{Config: hclTestPlanReleaseReference(name), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testPlanImportID(tfNode),
			},
		},
	})
}

// TestAccTestPlan_validation proves the plan-time validators against the real
// provider. It creates nothing (every step is a plan that must fail), so it
// needs no Test Plans licence.
func TestAccTestPlan_validation(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclTestPlanDates(name, "2031-02-01", "2031-03-01T00:00:00Z"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`not an RFC 3339 timestamp`),
			},
			{
				Config:      hclTestPlanDates(name, "2031-02-01T00:00:00Z", "next month"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`not an RFC 3339 timestamp`),
			},
			{
				Config:      hclTestPlanDates(name, "2031-03-01T00:00:00Z", "2031-02-01T00:00:00Z"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`is before start_date`),
			},
			{
				Config:      hclTestPlanDates("   ", "2031-02-01T00:00:00Z", "2031-03-01T00:00:00Z"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`whitespace`),
			},
			{
				Config:      hclTestPlanDates("", "2031-02-01T00:00:00Z", "2031-03-01T00:00:00Z"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`at least 1`),
			},
		},
	})
}

// testPlanAPIView is the part of a plan the field checks compare with the service.
type testPlanAPIView struct {
	description string
	syncOutcome bool
}

// testPlanCheckAgainstAPI reads the plan through the API and hands the fields
// to check: read-back by the service, not by Terraform state.
func testPlanCheckAgainstAPI(tfNode string, check func(testPlanAPIView) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testPlanCheckAgainstAPI: %s not in state", tfNode)
		}
		planID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("testPlanCheckAgainstAPI: plan id %q: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testPlanCheckAgainstAPI: build client: %w", err)
		}
		plan, err := clients.TestPlanClient.GetTestPlanById(context.Background(), testplan.GetTestPlanByIdArgs{
			Project: &projectID,
			PlanId:  &planID,
		})
		if err != nil {
			return fmt.Errorf("testPlanCheckAgainstAPI: GetTestPlanById(%d): %w", planID, err)
		}
		if plan == nil {
			return fmt.Errorf("testPlanCheckAgainstAPI: GetTestPlanById(%d) returned nil", planID)
		}
		view := testPlanAPIView{}
		if plan.Description != nil {
			view.description = *plan.Description
		}
		if plan.TestOutcomeSettings != nil && plan.TestOutcomeSettings.SyncOutcomeAcrossSuites != nil {
			view.syncOutcome = *plan.TestOutcomeSettings.SyncOutcomeAcrossSuites
		}
		return check(view)
	}
}

// ── HCL ───────────────────────────────────────────────────────────────────────

func hclTestPlanFields(name, owner, description, state string, syncOutcome bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_test_plan" "fields" {
  project_id                 = data.betterado_project.test.id
  name                       = %[1]q
  description                = %[3]q
  state                      = %[4]q
  owner                      = %[5]q
  start_date                 = "2031-02-01T00:00:00Z"
  end_date                   = "2031-03-01T00:00:00Z"
  sync_outcome_across_suites = %[6]t
}
`, name, SharedFixtureProjectName, description, state, owner, syncOutcome)
}

func hclTestPlanDates(name, start, end string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_test_plan" "dates" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
  start_date = %[3]q
  end_date   = %[4]q
}
`, name, SharedFixtureProjectName, start, end)
}

func hclTestPlanBuildReference(name string, buildID int) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "build_ref" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_test_plan" "build_ref" {
  project_id          = data.betterado_project.test.id
  name                = %[1]q
  build_id            = %[3]d
  build_definition_id = betterado_build_definition.build_ref.id
}
`, name, SharedFixtureProjectName, buildID)
}

func hclTestPlanReleaseReference(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_release_definition" "release_ref" {
  name       = %[1]q
  project_id = data.betterado_project.test.id

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}

resource "betterado_test_plan" "release_ref" {
  project_id                        = data.betterado_project.test.id
  name                              = %[1]q
  release_definition_id             = betterado_release_definition.release_ref.id
  release_environment_definition_id = betterado_release_definition.release_ref.stages[0].id
}
`, name, SharedFixtureProjectName)
}
