// The suite helpers are shared with resource_test_plan_test.go (tag resource_test_plan),
// so both tags compile this file.

//go:build (all || resource_test_suite || resource_test_plan) && !exclude_resource_test_suite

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// testSuiteLicenceEnvVar names the opt-in for every test that creates a test
// suite: a suite lives in a test plan, and the service refuses plan creation
// ("You are not authorized to access this API") unless the caller holds the
// Basic + Test Plans access level, a paid licence this suite never buys. Set it
// to 1 where the PAT owner has it.
const testSuiteLicenceEnvVar = "AZDO_TEST_TESTPLAN_LICENCE"

func testSuiteRequireLicence(t *testing.T) {
	t.Helper()
	if os.Getenv(testSuiteLicenceEnvVar) == "" {
		t.Skipf("creating a test suite needs a test plan, which needs the Basic + Test Plans access level; %s not set", testSuiteLicenceEnvVar)
	}
}

// testSuiteImportID builds "<project_id>/<plan_id>/<suite_id>" from the planned resource.
func testSuiteImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("testSuiteImportID: %s not in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.Attributes["plan_id"] + "/" + res.Primary.ID, nil
	}
}

// testSuiteCallerID returns the ID of the identity the PAT authenticates as,
// from the connection data (a GET), to use as a default tester.
func testSuiteCallerID(t *testing.T) string {
	t.Helper()
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	req, err := http.NewRequest(http.MethodGet, orgURL+"/_apis/connectionData", nil)
	if err != nil {
		t.Fatalf("testSuiteCallerID: build request: %v", err)
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("testSuiteCallerID: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("testSuiteCallerID: connectionData returned %s", resp.Status)
	}
	var data struct {
		AuthenticatedUser struct {
			ID string `json:"id"`
		} `json:"authenticatedUser"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		t.Fatalf("testSuiteCallerID: decode: %v", err)
	}
	if data.AuthenticatedUser.ID == "" {
		t.Fatal("testSuiteCallerID: connectionData carries no authenticated user id")
	}
	return data.AuthenticatedUser.ID
}

// testSuiteLive reads the suite behind tfNode from the service, with the given
// expansion, and hands it to check: the read-back assertion goes to the API,
// not only to Terraform's state.
func testSuiteLive(tfNode string, expand testplan.SuiteExpand, check func(*testplan.TestSuite) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testSuiteLive: %s not in state", tfNode)
		}
		suiteID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("testSuiteLive: suite ID %q: %w", res.Primary.ID, err)
		}
		planID, err := strconv.Atoi(res.Primary.Attributes["plan_id"])
		if err != nil {
			return fmt.Errorf("testSuiteLive: plan_id %q: %w", res.Primary.Attributes["plan_id"], err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testSuiteLive: build client: %w", err)
		}
		suite, err := clients.TestPlanClient.GetTestSuiteById(context.Background(), testplan.GetTestSuiteByIdArgs{
			Project: &projectID,
			PlanId:  &planID,
			SuiteId: &suiteID,
			Expand:  &expand,
		})
		if err != nil {
			return fmt.Errorf("testSuiteLive: GetTestSuiteById(%d): %w", suiteID, err)
		}
		if suite == nil {
			return fmt.Errorf("testSuiteLive: GetTestSuiteById(%d) returned nil", suiteID)
		}
		return check(suite)
	}
}

// ── TestAccTestSuite_fields ────────────────────────────────────────────────────

// TestAccTestSuite_fields sets the default configurations, default testers and
// the inherit flag to non-default values, asserts them against the service,
// changes them, and imports the result.
func TestAccTestSuite_fields(t *testing.T) {
	testSuiteRequireLicence(t)
	name := testutils.GenerateResourceName()
	tester := testSuiteCallerID(t)
	tfSuite := "betterado_test_suite.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestSuiteDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSuiteFields(name, "one", tester),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfSuite, "inherit_default_configurations", "false"),
					resource.TestCheckResourceAttr(tfSuite, "default_configuration_ids.#", "1"),
					resource.TestCheckResourceAttrPair(tfSuite, "default_configuration_ids.0", "betterado_test_configuration.a", "id"),
					resource.TestCheckResourceAttr(tfSuite, "default_testers.#", "1"),
					resource.TestCheckResourceAttr(tfSuite, "default_testers.0", tester),
					testSuiteLive(tfSuite, testplan.SuiteExpandValues.DefaultTesters, func(suite *testplan.TestSuite) error {
						if suite.DefaultTesters == nil || len(*suite.DefaultTesters) != 1 {
							return fmt.Errorf("the service holds %v default testers, want 1", suite.DefaultTesters)
						}
						if suite.InheritDefaultConfigurations == nil || *suite.InheritDefaultConfigurations {
							return fmt.Errorf("the service holds inheritDefaultConfigurations %v, want false", suite.InheritDefaultConfigurations)
						}
						return nil
					}),
				),
			},
			{Config: hclTestSuiteFields(name, "one", tester), PlanOnly: true, ExpectNonEmptyPlan: false},
			// Update: both configurations, no testers.
			{
				Config: hclTestSuiteFields(name, "both", tester),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfSuite, "default_configuration_ids.#", "2"),
					resource.TestCheckResourceAttr(tfSuite, "default_testers.#", "0"),
					resource.TestCheckResourceAttr(tfSuite, "name", name+"-fields-updated"),
				),
			},
			{Config: hclTestSuiteFields(name, "both", tester), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfSuite,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testSuiteImportID(tfSuite),
			},
		},
	})
}

// ── TestAccTestSuite_move ──────────────────────────────────────────────────────

// TestAccTestSuite_move changes parent_suite_id and asserts the suite is moved
// in place: it keeps its ID, and the old parent loses the child.
func TestAccTestSuite_move(t *testing.T) {
	testSuiteRequireLicence(t)
	name := testutils.GenerateResourceName()
	tfChild := "betterado_test_suite.child"
	var childID string
	recordID := func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfChild]
		if !ok {
			return fmt.Errorf("%s not in state", tfChild)
		}
		childID = res.Primary.ID
		return nil
	}
	sameID := func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfChild]
		if !ok {
			return fmt.Errorf("%s not in state", tfChild)
		}
		if res.Primary.ID != childID {
			return fmt.Errorf("the suite was replaced: id %s became %s", childID, res.Primary.ID)
		}
		return nil
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestSuiteDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSuiteMove(name, "a"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfChild, "parent_suite_id", "betterado_test_suite.a", "id"),
					resource.TestCheckResourceAttrPair(tfChild, "parent_suite_name", "betterado_test_suite.a", "name"),
					recordID,
				),
			},
			{
				Config: hclTestSuiteMove(name, "b"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfChild, "parent_suite_id", "betterado_test_suite.b", "id"),
					resource.TestCheckResourceAttrPair(tfChild, "parent_suite_name", "betterado_test_suite.b", "name"),
					sameID,
				),
			},
			{Config: hclTestSuiteMove(name, "b"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfChild,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testSuiteImportID(tfChild),
			},
		},
	})
}

// ── TestAccTestSuite_dynamic ───────────────────────────────────────────────────

func TestAccTestSuite_dynamic(t *testing.T) {
	testSuiteRequireLicence(t)
	name := testutils.GenerateResourceName()
	tfSuite := "betterado_test_suite.test"
	first := "SELECT [System.Id] FROM WorkItems WHERE [System.WorkItemType] = 'Issue'"
	second := "SELECT [System.Id] FROM WorkItems WHERE [System.WorkItemType] = 'Task'"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestSuiteDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSuiteDynamic(name, first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfSuite, "suite_type", "dynamicTestSuite"),
					resource.TestCheckResourceAttr(tfSuite, "query_string", first),
					resource.TestCheckResourceAttrSet(tfSuite, "revision"),
				),
			},
			{Config: hclTestSuiteDynamic(name, first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclTestSuiteDynamic(name, second),
				Check:  resource.TestCheckResourceAttr(tfSuite, "query_string", second),
			},
			{
				ResourceName:      tfSuite,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testSuiteImportID(tfSuite),
			},
		},
	})
}

// ── TestAccTestSuite_requirement ───────────────────────────────────────────────

func TestAccTestSuite_requirement(t *testing.T) {
	testSuiteRequireLicence(t)
	name := testutils.GenerateResourceName()
	tfSuite := "betterado_test_suite.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestSuiteDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSuiteRequirement(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfSuite, "suite_type", "requirementTestSuite"),
					resource.TestCheckResourceAttrPair(tfSuite, "requirement_id", "betterado_workitem.requirement", "id"),
					resource.TestCheckResourceAttrSet(tfSuite, "revision"),
				),
			},
			{Config: hclTestSuiteRequirement(name), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfSuite,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testSuiteImportID(tfSuite),
			},
		},
	})
}

// ── TestAccTestSuite_validation ────────────────────────────────────────────────

// TestAccTestSuite_validation checks, through a real plan, what the schema
// rejects before anything reaches the service. It creates nothing, so it needs
// no licence.
func TestAccTestSuite_validation(t *testing.T) {
	// suite renders one suite with the given values; extra is raw HCL.
	suite := func(name, planID, parentID, suiteType, extra string) string {
		return fmt.Sprintf(`
resource "betterado_test_suite" "test" {
  project_id      = "00000000-0000-0000-0000-000000000000"
  plan_id         = %q
  parent_suite_id = %q
  name            = %q
  suite_type      = %q
  %s
}
`, planID, parentID, name, suiteType, extra)
	}
	static := func(extra string) string { return suite("suite", "1", "1", "staticTestSuite", extra) }
	rejects := func(config, message string) resource.TestStep {
		return resource.TestStep{Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(message)}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestSuiteDestroyed,
		Steps: []resource.TestStep{
			rejects(suite("   ", "1", "1", "staticTestSuite", ""), `(?s)must\s+not\s+be\s+blank`),
			rejects(suite(strings.Repeat("x", 256), "1", "1", "staticTestSuite", ""), `(?s)at\s+most\s+255`),
			rejects(suite("suite", "abc", "1", "staticTestSuite", ""), `(?s)positive\s+integer`),
			rejects(suite("suite", "1", "root", "staticTestSuite", ""), `(?s)positive\s+integer`),
			rejects(static(`query_string = "SELECT [System.Id] FROM WorkItems"`), `(?s)applies\s+to\s+.dynamicTestSuite.\s+suites\s+only`),
			rejects(static(`requirement_id = 7`), `(?s)applies\s+to\s+.requirementTestSuite.\s+suites\s+only`),
			rejects(static(`default_configuration_ids = ["x"]`), `(?s)positive\s+integer`),
			rejects(static(`default_testers = ["me"]`), `(?s)Invalid\s+UUID.*"me"\s+given\s+for\s+"default_testers"\s+is\s+not\s+a\s+UUID`),
			rejects(suite("suite", "1", "1", "dynamicTestSuite", ""), `(?s)query_string\s+is\s+required`),
			rejects(suite("suite", "1", "1", "requirementTestSuite", ""), `(?s)requirement_id\s+is\s+required`),
		},
	})
}

// ── HCL configs ───────────────────────────────────────────────────────────────

// hclTestSuiteHeader is the shared project and a plan; the suites hang off its root suite.
func hclTestSuiteHeader(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_test_plan" "suite_parent" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}
`, name, SharedFixtureProjectName)
}

func hclTestSuiteRenamed(name string) string {
	return hclTestSuiteHeader(name) + fmt.Sprintf(`
resource "betterado_test_suite" "test" {
  project_id      = data.betterado_project.test.id
  plan_id         = betterado_test_plan.suite_parent.id
  parent_suite_id = betterado_test_plan.suite_parent.root_suite_id
  name            = "%[1]s-renamed"
  suite_type      = "staticTestSuite"
}
`, name)
}

// hclTestSuiteFields: variant "one" sets one configuration, a tester and no
// inheritance; variant "both" sets both configurations, no testers, a new name.
func hclTestSuiteFields(name, variant, tester string) string {
	configs, testers, suiteName := "[betterado_test_configuration.a.id]", fmt.Sprintf("[%q]", tester), name+"-fields"
	if variant == "both" {
		configs = "[betterado_test_configuration.a.id, betterado_test_configuration.b.id]"
		testers = "[]"
		suiteName = name + "-fields-updated"
	}
	return hclTestSuiteHeader(name) + fmt.Sprintf(`
resource "betterado_test_configuration" "a" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s-a"
  values     = { "Browser" = "Chrome" }
}

resource "betterado_test_configuration" "b" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s-b"
  values     = { "Browser" = "Edge" }
}

resource "betterado_test_suite" "test" {
  project_id                     = data.betterado_project.test.id
  plan_id                        = betterado_test_plan.suite_parent.id
  parent_suite_id                = betterado_test_plan.suite_parent.root_suite_id
  name                           = %[2]q
  suite_type                     = "staticTestSuite"
  inherit_default_configurations = false
  default_configuration_ids      = %[3]s
  default_testers                = %[4]s
}
`, name, suiteName, configs, testers)
}

// hclTestSuiteMove: suites a and b under the root; child sits under a or b.
func hclTestSuiteMove(name, parent string) string {
	return hclTestSuiteHeader(name) + fmt.Sprintf(`
resource "betterado_test_suite" "a" {
  project_id      = data.betterado_project.test.id
  plan_id         = betterado_test_plan.suite_parent.id
  parent_suite_id = betterado_test_plan.suite_parent.root_suite_id
  name            = "%[1]s-a"
  suite_type      = "staticTestSuite"
}

resource "betterado_test_suite" "b" {
  project_id      = data.betterado_project.test.id
  plan_id         = betterado_test_plan.suite_parent.id
  parent_suite_id = betterado_test_plan.suite_parent.root_suite_id
  name            = "%[1]s-b"
  suite_type      = "staticTestSuite"
}

resource "betterado_test_suite" "child" {
  project_id      = data.betterado_project.test.id
  plan_id         = betterado_test_plan.suite_parent.id
  parent_suite_id = betterado_test_suite.%[2]s.id
  name            = "%[1]s-child"
  suite_type      = "staticTestSuite"
}
`, name, parent)
}

func hclTestSuiteDynamic(name, query string) string {
	return hclTestSuiteHeader(name) + fmt.Sprintf(`
resource "betterado_test_suite" "test" {
  project_id      = data.betterado_project.test.id
  plan_id         = betterado_test_plan.suite_parent.id
  parent_suite_id = betterado_test_plan.suite_parent.root_suite_id
  name            = "%[1]s-dynamic"
  suite_type      = "dynamicTestSuite"
  query_string    = %[2]q
}
`, name, query)
}

func hclTestSuiteRequirement(name string) string {
	return hclTestSuiteHeader(name) + fmt.Sprintf(`
resource "betterado_workitem" "requirement" {
  project_id = data.betterado_project.test.id
  type       = "User Story"
  title      = "%[1]s-requirement"
}

resource "betterado_test_suite" "test" {
  project_id      = data.betterado_project.test.id
  plan_id         = betterado_test_plan.suite_parent.id
  parent_suite_id = betterado_test_plan.suite_parent.root_suite_id
  name            = "%[1]s-requirement"
  suite_type      = "requirementTestSuite"
  requirement_id  = tonumber(betterado_workitem.requirement.id)
}
`, name)
}
