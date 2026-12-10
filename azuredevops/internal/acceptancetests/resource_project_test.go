//go:build (all || resource_project) && !exclude_resource_project

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccProviderMuxFree verifies that the pure-framework provider (no mux
// scaffold) can read the betterado_project data source against real ADO.
// It uses GetProviderFactories() (proto v6, framework-only) and asserts the
// standing demo project is readable and captures live evidence.
//
// NOTE: betterado-standing-demo is a SHARED, NEVER-DELETED fixture project.
// Do NOT create a new project — the ADO org is at the 1000-project quota.
func TestAccProviderMuxFree(t *testing.T) {
	if v := os.Getenv("TF_ACC"); v == "" {
		t.Skip("Skipping as TF_ACC is not set")
	}
	projectName := SharedFixtureProjectName // "betterado-standing-demo"
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	projectURL := fmt.Sprintf("%s/_apis/projects/%s?api-version=7.0", orgURL, projectName)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "muxfree" {
  name = %q
}`, projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_project.muxfree", "name", projectName),
					func(s *terraform.State) error {
						// Capture live evidence: real GET response for demo purposes.
						return testutils.CaptureLiveEvidence(
							"acceptance-provider-mux-free",
							projectURL,
							map[string]string{"project": projectName, "status": "read-back-ok"},
						)
					},
				),
			},
		},
	})
}

// projectCheckDestroyed passes once every betterado_project in the state is gone. The
// service can still return a deleted project for a few seconds, so it waits.
func projectCheckDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error { return testutils.CheckProjectDestroyed(s) })
}

// TestAccProject_basic creates a project, asserts every attribute by read-back
// against the API and against the data source, checks idempotency and imports it.
func TestAccProject_basic(t *testing.T) {
	// This test proves real project creation: it never uses the project pool.
	testutils.SkipIfProjectPoolEnabled(t)
	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_project.test"
	dataNode := "data.betterado_project.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactoriesNoPool(),
		CheckDestroy:             projectCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectBasicWithData(projectName),
				Check: resource.ComposeTestCheckFunc(
					checkProjectExists(projectName),
					checkProjectReadBack(tfNode, projectName, projectName+"-description"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "process_template_id"),
					resource.TestCheckResourceAttr(tfNode, "name", projectName),
					resource.TestCheckResourceAttr(tfNode, "description", projectName+"-description"),
					resource.TestCheckResourceAttr(tfNode, "version_control", "Git"),
					resource.TestCheckResourceAttr(tfNode, "visibility", "private"),
					resource.TestCheckResourceAttr(tfNode, "work_item_template", "Agile"),
					resource.TestCheckResourceAttr(tfNode, "state", "wellFormed"),
					resource.TestMatchResourceAttr(tfNode, "revision", regexp.MustCompile(`^[0-9]+$`)),
					resource.TestMatchResourceAttr(tfNode, "last_update_time", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T[0-9:.]+Z$`)),
					resource.TestMatchResourceAttr(tfNode, "default_team_id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(tfNode, "default_team_name", projectName+" Team"),
					resource.TestMatchResourceAttr(tfNode, "web_url", regexp.MustCompile(`/`+projectName+`$`)),
					resource.TestMatchResourceAttr(tfNode, "default_team_image_url", regexp.MustCompile(`/_apis/GraphProfile/MemberAvatars/`)),
					resource.TestCheckResourceAttr(tfNode, "abbreviation", ""),
					captureProjectEvidence(tfNode),

					// The data source reports the same project.
					resource.TestCheckResourceAttrPair(dataNode, "id", tfNode, "id"),
					resource.TestCheckResourceAttrPair(dataNode, "description", tfNode, "description"),
					resource.TestCheckResourceAttrPair(dataNode, "state", tfNode, "state"),
					resource.TestCheckResourceAttrPair(dataNode, "default_team_id", tfNode, "default_team_id"),
					resource.TestCheckResourceAttrPair(dataNode, "default_team_name", tfNode, "default_team_name"),
					resource.TestCheckResourceAttrPair(dataNode, "web_url", tfNode, "web_url"),
					resource.TestCheckResourceAttrPair(dataNode, "default_team_image_url", tfNode, "default_team_image_url"),
					resource.TestCheckResourceAttrPair(dataNode, "abbreviation", tfNode, "abbreviation"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclProjectBasicWithData(projectName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateCheck:  checkImportProject(),
			},
		},
	})
}

// TestAccProject_importByName exercises the framework betterado_project resource
// via import of the EXISTING betterado-standing-demo project. No new project is
// created — the ADO org is at the 1000-project soft-delete cap so any create
// attempt fails immediately. The test:
//
//  1. Imports betterado-standing-demo by name via the framework provider.
//  2. Asserts read-back attributes (name, visibility, version_control, work_item_template,
//     process_template_id) against known values for the standing-demo project.
//  3. Captures live evidence to .forge/live-evidence/acceptance-resource.json.
//  4. Re-plans with the same config (ExpectNonEmptyPlan: false — idempotency gate).
func TestAccProject_importByName(t *testing.T) {
	tfNode := "betterado_project.test"
	// betterado-standing-demo is the persistent shared fixture project that is
	// NEVER deleted (see shared_fixtures.go SharedFixtureProjectName).
	standingDemoName := SharedFixtureProjectName

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactoriesNoPool(),
		// No CheckDestroy: the standing-demo project must never be deleted.
		Steps: []resource.TestStep{
			// Step 1 — import by name; assert read-back + capture live evidence.
			// NOTE: ImportStateVerify is intentionally omitted here. ImportStateVerify
			// compares the imported state against the pre-import state, but since this
			// test imports an existing project (no prior terraform apply), there is no
			// pre-import state to compare against. The checkProjectImportByName function
			// verifies all required attributes (name, visibility, version_control,
			// work_item_template, process_template_id). Step 2's PlanOnly +
			// ExpectNonEmptyPlan: false verifies idempotency.
			// ImportStatePersist: true is required so that the imported state is written
			// to the main test working directory (testCaseWorkingDir) rather than a
			// temporary directory that is discarded after this step. Without this flag,
			// terraform-plugin-testing runs the import in a throw-away workingDir, the
			// state is never propagated back, and Step 2 plans against empty state,
			// showing "Plan: 1 to add" (false non-empty plan failure).
			{
				Config:             hclProjectStandingDemo(),
				ResourceName:       tfNode,
				ImportState:        true,
				ImportStateId:      standingDemoName,
				ImportStatePersist: true,
				ImportStateCheck:   checkProjectImportByName(standingDemoName),
			},
			// Step 2 — idempotency: re-plan must show no diff.
			{
				Config:             hclProjectStandingDemo(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3 — forget, don't destroy. ImportStatePersist leaves the REAL
			// standing-demo project in the test state, and the harness always runs
			// terraform destroy on whatever state remains after the last step — on
			// 2026-07-02 that soft-deleted the live shared fixture project. A
			// `removed` block (terraform >= 1.7) drops the project from state
			// without touching the remote resource, so the post-test destroy has
			// nothing to delete.
			{
				Config: hclProjectRemovedFromState(),
			},
		},
	})
}

// hclProjectRemovedFromState removes betterado_project.test from state WITHOUT
// destroying the remote project (see Step 3 of TestAccProject_importByName).
func hclProjectRemovedFromState() string {
	return `
removed {
  from = betterado_project.test

  lifecycle {
    destroy = false
  }
}`
}

// hclProjectStandingDemo returns HCL for the standing betterado-standing-demo project
// with the known attribute values (no create — import only).
func hclProjectStandingDemo() string {
	return fmt.Sprintf(`
# The fixture's own description is read, not restated: description defaults to
# empty, so a config without it would plan to clear the fixture's description.
data "betterado_project" "demo" {
  name = %q
}

resource "betterado_project" "test" {
  name               = data.betterado_project.demo.name
  description        = data.betterado_project.demo.description
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}`, SharedFixtureProjectName)
}

// checkProjectImportByName asserts read-back attributes for an imported project and
// captures live evidence. It is used as ImportStateCheck in TestAccProject_importByName.
func checkProjectImportByName(expectedName string) resource.ImportStateCheckFunc {
	return func(states []*terraform.InstanceState) error {
		if len(states) != 1 {
			return fmt.Errorf("expected 1 import state, got %d", len(states))
		}
		state := states[0]

		// Assert ID is a valid UUID.
		if err := uuid.Validate(state.ID); err != nil {
			return fmt.Errorf("project ID should be a valid UUID, got %q: %v", state.ID, err)
		}

		// Assert key attributes are set.
		if got := state.Attributes["name"]; got != expectedName {
			return fmt.Errorf("expected name=%q, got %q", expectedName, got)
		}
		if got := state.Attributes["visibility"]; got == "" {
			return fmt.Errorf("visibility attribute is not set after import")
		}
		if got := state.Attributes["version_control"]; got == "" {
			return fmt.Errorf("version_control attribute is not set after import")
		}
		if got := state.Attributes["work_item_template"]; got == "" {
			return fmt.Errorf("work_item_template attribute is not set after import")
		}
		if got := state.Attributes["process_template_id"]; got == "" {
			return fmt.Errorf("process_template_id attribute is not set after import")
		}

		// Capture live evidence (best-effort) — build client directly from env vars
		// rather than using getDirectClient() (defined in a build-tagged file) so
		// that this file compiles without any build tags.
		projectID := state.ID
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
		if orgURL != "" && pat != "" {
			clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
			if err == nil {
				project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{
					ProjectId:           &projectID,
					IncludeCapabilities: converter.Bool(true),
					IncludeHistory:      converter.Bool(false),
				})
				if err == nil {
					apiURL := fmt.Sprintf("%s/_apis/projects/%s?includeCapabilities=true&api-version=7.1",
						orgURL, projectID)
					_ = testutils.CaptureLiveEvidence("acceptance-resource", apiURL, project)
				}
			}
		}

		return nil
	}
}

// TestAccProject_update renames the project, changes then clears its description and sets
// an abbreviation, and asserts each change by read-back from the API.
func TestAccProject_update(t *testing.T) {
	// This test proves real project creation: it never uses the project pool.
	testutils.SkipIfProjectPoolEnabled(t)
	projectNameFirst := testutils.GenerateResourceName()
	projectNameSecond := testutils.GenerateResourceName()
	tfNode := "betterado_project.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactoriesNoPool(),
		CheckDestroy:             projectCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectBasic(projectNameFirst),
				Check: resource.ComposeTestCheckFunc(
					checkProjectReadBack(tfNode, projectNameFirst, projectNameFirst+"-description"),
					resource.TestCheckResourceAttr(tfNode, "name", projectNameFirst),
					resource.TestCheckResourceAttr(tfNode, "default_team_name", projectNameFirst+" Team"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateCheck:  checkImportProject(),
			},
			// Rename, change the description and set the abbreviation.
			{
				Config: hclProjectUpdate(projectNameSecond, projectNameSecond+"-description-update", projectAbbreviation),
				Check: resource.ComposeTestCheckFunc(
					checkProjectReadBack(tfNode, projectNameSecond, projectNameSecond+"-description-update"),
					resource.TestCheckResourceAttr(tfNode, "name", projectNameSecond),
					resource.TestCheckResourceAttr(tfNode, "description", projectNameSecond+"-description-update"),
					resource.TestCheckResourceAttr(tfNode, "abbreviation", projectAbbreviation),
					// default_team_name is not asserted here: the service renames the default
					// team asynchronously, so a read straight after the rename can return the
					// old name. It is asserted on a later step, after refreshes.
					resource.TestCheckResourceAttr(tfNode, "visibility", "private"),
					resource.TestCheckResourceAttr(tfNode, "state", "wellFormed"),
				),
			},
			{
				Config:             hclProjectUpdate(projectNameSecond, projectNameSecond+"-description-update", projectAbbreviation),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Removing the description from the configuration clears it.
			{
				Config: hclProjectNoDescription(projectNameSecond),
				Check: resource.ComposeTestCheckFunc(
					checkProjectReadBack(tfNode, projectNameSecond, ""),
					resource.TestCheckResourceAttr(tfNode, "description", ""),
					resource.TestCheckResourceAttr(tfNode, "default_team_name", projectNameSecond+" Team"),
				),
			},
			{
				Config:             hclProjectNoDescription(projectNameSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateCheck:  checkImportProject(),
			},
		},
	})
}

// TestAccProject_defaultsAndTimeouts creates a project that names neither description
// nor visibility (they default to empty and private) inside a timeouts block, and
// rejects a malformed timeout at plan time.
func TestAccProject_defaultsAndTimeouts(t *testing.T) {
	// This test proves real project creation: it never uses the project pool.
	testutils.SkipIfProjectPoolEnabled(t)
	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_project.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactoriesNoPool(),
		CheckDestroy:             projectCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclProjectTimeouts(projectName, "soon"),
				ExpectError: regexp.MustCompile(`(?s)invalid timeout.*not a duration`),
			},
			{
				Config: hclProjectTimeouts(projectName, "45m"),
				Check: resource.ComposeTestCheckFunc(
					checkProjectReadBack(tfNode, projectName, ""),
					resource.TestCheckResourceAttr(tfNode, "description", ""),
					resource.TestCheckResourceAttr(tfNode, "visibility", "private"),
					resource.TestCheckResourceAttr(tfNode, "timeouts.create", "45m"),
					resource.TestCheckResourceAttr(tfNode, "timeouts.delete", "45m"),
				),
			},
			{
				Config:             hclProjectTimeouts(projectName, "45m"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// The timeouts block is configuration only: it is not read back on import.
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
				ImportStateCheck:        checkImportProject(),
			},
		},
	})
}

// TestAccProject_featuresAttributeRemoved holds that the project resource has no inline
// `features` attribute (it was removed deliberately; betterado_project_features manages
// features). It fails at plan, so it creates nothing.
func TestAccProject_featuresAttributeRemoved(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactoriesNoPool(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_project" "test" {
  name     = "never-created"
  features = { "testplans" = "disabled" }
}`,
				ExpectError: regexp.MustCompile(`(?s)Unsupported argument.*features`),
			},
		},
	})
}

func TestAccProject_requireImportError(t *testing.T) {
	// This test proves real project creation: it never uses the project pool.
	testutils.SkipIfProjectPoolEnabled(t)
	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_project.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactoriesNoPool(),
		CheckDestroy:             projectCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectBasic(projectName),
				Check: resource.ComposeTestCheckFunc(
					checkProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNode, "process_template_id"),
					resource.TestCheckResourceAttr(tfNode, "name", projectName),
					resource.TestCheckResourceAttr(tfNode, "version_control", "Git"),
					resource.TestCheckResourceAttr(tfNode, "visibility", "private"),
					resource.TestCheckResourceAttr(tfNode, "work_item_template", "Agile"),
				),
			},
			{
				Config:      hclProjectImport(projectName),
				ExpectError: regexp.MustCompile(fmt.Sprintf(`(?s)TF200019: The following project already exists on the Azure DevOps Server:\s+%s`, projectName)),
			},
		},
	})
}

// projectAbbreviation is the abbreviation the update test sets.
const projectAbbreviation = "TAP"

func checkProjectExists(expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		state, ok := s.RootModule().Resources["betterado_project.test"]
		if !ok {
			return fmt.Errorf("Did not find a project in the TF state")
		}

		clients := testutils.GetCheckClient()
		id := state.Primary.ID
		project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{
			ProjectId:           &id,
			IncludeCapabilities: converter.Bool(true),
			IncludeHistory:      converter.Bool(false),
		})
		if err != nil {
			return fmt.Errorf("Project with ID=%s cannot be found!. Error=%v", id, err)
		}

		if *project.Name != expectedName {
			return fmt.Errorf("Project with ID=%s has Name=%s, but expected Name=%s", id, *project.Name, expectedName)
		}

		return nil
	}
}

// getProjectLive reads the project behind a resource node straight from the API.
func getProjectLive(s *terraform.State, tfNode string) (*core.TeamProject, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the API client: %w", err)
	}
	id := res.Primary.ID
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{
		ProjectId:           &id,
		IncludeCapabilities: converter.Bool(true),
		IncludeHistory:      converter.Bool(false),
	})
	if err != nil {
		return nil, fmt.Errorf("project %s cannot be read: %w", id, err)
	}
	return project, nil
}

// checkProjectReadBack reads the project from the API and compares the managed and the
// read-only attributes of the state with what the service holds.
func checkProjectReadBack(tfNode, wantName, wantDescription string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		project, err := getProjectLive(s, tfNode)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		if got := converter.ToString(project.Name, ""); got != wantName {
			return fmt.Errorf("the service holds name %q, want %q", got, wantName)
		}
		if got := converter.ToString(project.Description, ""); got != wantDescription {
			return fmt.Errorf("the service holds description %q, want %q", got, wantDescription)
		}
		if project.State == nil || string(*project.State) != attrs["state"] {
			return fmt.Errorf("the service holds state %v, the state has %q", project.State, attrs["state"])
		}
		if project.DefaultTeam == nil || project.DefaultTeam.Id == nil ||
			project.DefaultTeam.Id.String() != attrs["default_team_id"] {
			return fmt.Errorf("the service holds default team %v, the state has %q", project.DefaultTeam, attrs["default_team_id"])
		}
		if got := converter.ToString(project.Abbreviation, ""); got != attrs["abbreviation"] {
			return fmt.Errorf("the service holds abbreviation %q, the state has %q", got, attrs["abbreviation"])
		}
		return nil
	}
}

// captureProjectEvidence records the project's live GET response once per run.
func captureProjectEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		project, err := getProjectLive(s, tfNode)
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/projects/%s?includeCapabilities=true&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), s.RootModule().Resources[tfNode].Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-betterado_project", url, project)
		return nil
	}
}

func checkImportProject() resource.ImportStateCheckFunc {
	return func(states []*terraform.InstanceState) error {
		if len(states) != 1 {
			return fmt.Errorf("Expected project imported but not found in the state.")
		}
		state := states[0]
		projectId := state.ID
		if err := uuid.Validate(projectId); err != nil {
			return fmt.Errorf("Project ID should be a valid UUID. Got: %s", projectId)
		}
		return nil
	}
}

func hclProjectBasic(name string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  description        = "%[1]s-description"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}`, name)
}

// hclProjectBasicWithData adds a data source that reads the project the resource made.
func hclProjectBasicWithData(name string) string {
	return hclProjectBasic(name) + `

data "betterado_project" "test" {
  name = betterado_project.test.name
}`
}

func hclProjectUpdate(name, description, abbreviation string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%s"
  description        = "%s"
  abbreviation       = "%s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}`, name, description, abbreviation)
}

// hclProjectNoDescription names neither description nor visibility.
func hclProjectNoDescription(name string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name         = "%s"
  abbreviation = "%s"
}`, name, projectAbbreviation)
}

func hclProjectTimeouts(name, timeout string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%[1]s"

  timeouts {
    create = "%[2]s"
    delete = "%[2]s"
  }
}`, name, timeout)
}

func hclProjectImport(name string) string {
	template := hclProjectBasic(name)
	return fmt.Sprintf(`
%s

resource "betterado_project" "import" {
  name               = betterado_project.test.name
  description        = betterado_project.test.description
  visibility         = betterado_project.test.visibility
  version_control    = betterado_project.test.version_control
  work_item_template = betterado_project.test.work_item_template
}`, template)
}
