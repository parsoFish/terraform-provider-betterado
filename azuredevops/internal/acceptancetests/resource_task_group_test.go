//go:build (all || resource_task_group) && !exclude_resource_task_group

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// getDirectClient is defined in direct_client_test.go (no build tag) so it is
// available to all test files in this package, including those without build tags.

func TestAccTaskGroup_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_task_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create + assert read-back
			{
				Config: hclTaskGroupBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "Acceptance test task group"),
					resource.TestCheckResourceAttr(tfNode, "category", "Build"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
					resource.TestCheckResourceAttr(tfNode, "input.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "input.0.name", "myParam"),
					resource.TestCheckResourceAttr(tfNode, "task.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "task.0.display_name", "Echo Step"),
					// Capture a real API GET of the live resource as forge demo
					// evidence (before destroy) — proves the demo shows the actual
					// task group, not a test-name table.
					captureTaskGroupEvidence(tfNode),
					checkTaskGroupReadOnlyAttributes(tfNode),
					checkTaskGroupExtraReadOnlyAttributes(tfNode),
					resource.TestCheckResourceAttr(tfNode, "comment", ""),
					resource.TestCheckResourceAttr(tfNode, "deleted", "false"),
				),
			},
			// Step 2: idempotency — no perpetual diff
			{
				Config:             hclTaskGroupBasic(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: import by <project id>/<task group id>
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       importTaskGroupID(tfNode),
				ImportStateVerifyIgnore: []string{"delete_comment"},
			},
		},
	})
}

func TestAccTaskGroup_validators(t *testing.T) {
	name := testutils.GenerateResourceName()
	blank := regexp.MustCompile(`must\s+not\s+be\s+empty\s+or\s+consist\s+only\s+of\s+whitespace`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclTaskGroupBlank(name, "  ", name, "myParam"),
				PlanOnly:    true,
				ExpectError: blank,
			},
			{
				Config:      hclTaskGroupBlank(name, "Build", "   ", "myParam"),
				PlanOnly:    true,
				ExpectError: blank,
			},
			{
				Config:      hclTaskGroupBlank(name, "Build", name, " "),
				PlanOnly:    true,
				ExpectError: blank,
			},
		},
	})
}

func hclTaskGroupBlank(name, category, friendlyName, inputName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.test.id
  name          = "%[1]s"
  friendly_name = %[3]q
  category      = %[2]q

  input = [{
    name  = %[4]q
    label = "My Parameter"
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, category, friendlyName, inputName, SharedFixtureProjectName)
}

// TestAccTaskGroup_update changes a task group in place: it records a revision
// comment on create and on update, sets an input validation rule, and proves
// that delete_comment alone never writes a new revision.
func TestAccTaskGroup_update(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_task_group.test"
	var revisionBeforeDeleteComment string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create with a revision comment (recorded by a follow-up update).
			{
				Config: hclTaskGroupUpdate(name, "first description", "first revision", "retired in step one"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "first description"),
					resource.TestCheckResourceAttr(tfNode, "comment", "first revision"),
					resource.TestCheckResourceAttr(tfNode, "delete_comment", "retired in step one"),
					resource.TestCheckNoResourceAttr(tfNode, "input.0.validation.expression"),
					checkTaskGroupReadOnlyAttributes(tfNode),
					checkTaskGroupExtraReadOnlyAttributes(tfNode),
					checkTaskGroupAPIComment(tfNode, "first revision"),
				),
			},
			{
				Config:             hclTaskGroupUpdate(name, "first description", "first revision", "retired in step one"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 2: update the group: new description, new comment, an input validation rule.
			{
				Config: hclTaskGroupUpdateWithValidation(name, "second description", "second revision", "retired in step one"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "second description"),
					resource.TestCheckResourceAttr(tfNode, "comment", "second revision"),
					resource.TestCheckResourceAttr(tfNode, "input.0.validation.expression", "isUrl(value)"),
					resource.TestCheckResourceAttr(tfNode, "input.0.validation.message", "must be a URL"),
					checkTaskGroupReadOnlyAttributes(tfNode),
					checkTaskGroupExtraReadOnlyAttributes(tfNode),
					checkTaskGroupAPIComment(tfNode, "second revision"),
					checkTaskGroupAPIValidation(tfNode, "isUrl(value)", "must be a URL"),
					captureTaskGroupEvidence(tfNode),
					resource.TestCheckResourceAttrWith(tfNode, "revision", func(v string) error {
						revisionBeforeDeleteComment = v
						return nil
					}),
				),
			},
			{
				Config:             hclTaskGroupUpdateWithValidation(name, "second description", "second revision", "retired in step one"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: only delete_comment changes: no new revision.
			{
				Config: hclTaskGroupUpdateWithValidation(name, "second description", "second revision", "retired in step three"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "delete_comment", "retired in step three"),
					resource.TestCheckResourceAttrWith(tfNode, "revision", func(v string) error {
						if v != revisionBeforeDeleteComment {
							return fmt.Errorf("revision moved from %s to %s: a delete_comment change must not write the task group", revisionBeforeDeleteComment, v)
						}
						return nil
					}),
				),
			},
			// Step 4: import reads back what the service holds, delete_comment excepted.
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       importTaskGroupID(tfNode),
				ImportStateVerifyIgnore: []string{"delete_comment"},
			},
		},
	})
}

func hclTaskGroupUpdate(name, description, comment, deleteComment string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_task_group" "test" {
  project_id     = data.betterado_project.test.id
  name           = "%[1]s"
  friendly_name  = "%[1]s"
  description    = %[2]q
  category       = "Build"
  comment        = %[3]q
  delete_comment = %[4]q

  input = [{
    name  = "endpoint"
    label = "Endpoint"
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, description, comment, deleteComment, SharedFixtureProjectName)
}

func hclTaskGroupUpdateWithValidation(name, description, comment, deleteComment string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_task_group" "test" {
  project_id     = data.betterado_project.test.id
  name           = "%[1]s"
  friendly_name  = "%[1]s"
  description    = %[2]q
  category       = "Build"
  comment        = %[3]q
  delete_comment = %[4]q

  input = [{
    name  = "endpoint"
    label = "Endpoint"
    validation = {
      expression = "isUrl(value)"
      message    = "must be a URL"
    }
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, description, comment, deleteComment, SharedFixtureProjectName)
}

// importTaskGroupID builds the import ID: <project id>/<task group id>.
func importTaskGroupID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// getTaskGroupFromAPI reads the task group behind a resource address straight from the service.
func getTaskGroupFromAPI(s *terraform.State, tfNode string) (*taskagent.TaskGroup, map[string]string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	tgID, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("task group ID %q cannot be parsed: %v", res.Primary.ID, err)
	}
	projectID := res.Primary.Attributes["project_id"]
	clients, err := getDirectClient()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build ADO client: %v", err)
	}
	groups, err := clients.TaskAgentClient.GetTaskGroups(context.Background(), taskagent.GetTaskGroupsArgs{
		Project:     &projectID,
		TaskGroupId: &tgID,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("error reading task group %s: %v", tgID, err)
	}
	if groups == nil || len(*groups) == 0 {
		return nil, nil, fmt.Errorf("task group %s not found", tgID)
	}
	return &(*groups)[0], res.Primary.Attributes, nil
}

// checkTaskGroupReadOnlyAttributes compares every read-only attribute in state with what
// the service returns for the task group. An attribute the service omits is "" or "false".
func checkTaskGroupReadOnlyAttributes(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tg, attrs, err := getTaskGroupFromAPI(s, tfNode)
		if err != nil {
			return err
		}
		identity := func(id *webapi.IdentityRef) string {
			if id == nil || id.DisplayName == nil {
				return ""
			}
			return *id.DisplayName
		}
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		flag := func(p *bool) string { return strconv.FormatBool(p != nil && *p) }
		doc := func(v interface{}, present bool) (string, error) {
			if !present {
				return "", nil
			}
			b, err := json.Marshal(v)
			return string(b), err
		}

		want := map[string]string{
			"created_by":              identity(tg.CreatedBy),
			"modified_by":             identity(tg.ModifiedBy),
			"comment":                 str(tg.Comment),
			"deleted":                 flag(tg.Deleted),
			"deprecated":              flag(tg.Deprecated),
			"disabled":                flag(tg.Disabled),
			"contents_uploaded":       flag(tg.ContentsUploaded),
			"contribution_identifier": str(tg.ContributionIdentifier),
			"contribution_version":    str(tg.ContributionVersion),
			"help_markdown":           str(tg.HelpMarkDown),
			"help_url":                str(tg.HelpUrl),
			"host_type":               str(tg.HostType),
			"minimum_agent_version":   str(tg.MinimumAgentVersion),
		}
		want["created_on"], want["modified_on"] = "", ""
		if tg.CreatedOn != nil {
			want["created_on"] = tg.CreatedOn.Time.UTC().Format(time.RFC3339)
		}
		if tg.ModifiedOn != nil {
			want["modified_on"] = tg.ModifiedOn.Time.UTC().Format(time.RFC3339)
		}
		for name, v := range map[string]struct {
			value   interface{}
			present bool
		}{
			"agent_execution":      {tg.AgentExecution, tg.AgentExecution != nil},
			"execution":            {tg.Execution, tg.Execution != nil},
			"demands":              {tg.Demands, tg.Demands != nil},
			"groups":               {tg.Groups, tg.Groups != nil},
			"data_source_bindings": {tg.DataSourceBindings, tg.DataSourceBindings != nil},
		} {
			if want[name], err = doc(v.value, v.present); err != nil {
				return fmt.Errorf("encoding %s: %v", name, err)
			}
		}

		for name, expected := range want {
			if got := attrs[name]; got != expected {
				return fmt.Errorf("%s: state has %q, the service returns %q", name, got, expected)
			}
		}
		// The service always reports who created and last modified a group, and when.
		for _, name := range []string{"created_by", "created_on", "modified_by", "modified_on"} {
			if attrs[name] == "" {
				return fmt.Errorf("%s is empty in state", name)
			}
		}
		return nil
	}
}

func checkTaskGroupAPIComment(tfNode, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tg, _, err := getTaskGroupFromAPI(s, tfNode)
		if err != nil {
			return err
		}
		if tg.Comment == nil || *tg.Comment != want {
			return fmt.Errorf("the service holds comment %v, want %q", tg.Comment, want)
		}
		return nil
	}
}

func checkTaskGroupAPIValidation(tfNode, expression, message string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tg, _, err := getTaskGroupFromAPI(s, tfNode)
		if err != nil {
			return err
		}
		if tg.Inputs == nil || len(*tg.Inputs) == 0 {
			return fmt.Errorf("the service holds no inputs")
		}
		v := (*tg.Inputs)[0].Validation
		if v == nil || v.Expression == nil || *v.Expression != expression || v.Message == nil || *v.Message != message {
			return fmt.Errorf("the service holds input validation %+v, want %q / %q", v, expression, message)
		}
		return nil
	}
}

func hclTaskGroupBasic(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.test.id
  name          = "%[1]s"
  friendly_name = "%[1]s"
  description   = "Acceptance test task group"
  category      = "Build"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  input = [{
    name  = "myParam"
    label = "My Parameter"
    type  = "string"
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, SharedFixtureProjectName)
}

func TestAccTaskGroup_withGapFields(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_task_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create with gap fields and assert exact non-default read-back
			{
				Config: hclTaskGroupWithGapFields(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "icon_url", "https://cdn.vsassets.io/v/someicon.png"),
					resource.TestCheckResourceAttr(tfNode, "category", "Deploy"),
					resource.TestCheckResourceAttr(tfNode, "input.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "input.0.visible_rule", "targetType = filePath"),
					resource.TestCheckResourceAttr(tfNode, "input.0.aliases.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "input.0.aliases.0", "targetEnvAlias"),
					resource.TestCheckResourceAttr(tfNode, "input.0.properties.EndpointId", ""),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
					captureTaskGroupEvidence(tfNode),
				),
			},
			// Step 2: idempotency — no perpetual diff
			{
				Config:             hclTaskGroupWithGapFields(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       importTaskGroupID(tfNode),
				ImportStateVerifyIgnore: []string{"delete_comment"},
			},
		},
	})
}

func hclTaskGroupWithGapFields(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.test.id
  name          = "%[1]s"
  friendly_name = "%[1]s"
  description   = "Gap-fields acceptance test"
  category      = "Deploy"
  icon_url      = "https://cdn.vsassets.io/v/someicon.png"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  input = [{
    name         = "targetEnv"
    label        = "Target Environment"
    type         = "string"
    visible_rule = "targetType = filePath"
    properties   = { "EndpointId" = "" }
    aliases      = ["targetEnvAlias"]
  }]

  task = [{
    display_name = "Deploy Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, SharedFixtureProjectName)
}

func checkTaskGroupDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkTaskGroupDestroyed: failed to build ADO client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_task_group" {
			continue
		}

		tgID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("task group ID %q cannot be parsed: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]

		// The service can still return a deleted task group for a few seconds.
		if err := testutils.EventuallyGone(func() error {
			taskGroups, err := clients.TaskAgentClient.GetTaskGroups(context.Background(), taskagent.GetTaskGroupsArgs{
				Project:     &projectID,
				TaskGroupId: &tgID,
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil // resource is gone — expected
				}
				return fmt.Errorf("error reading task group %s after destroy: %v", tgID, err)
			}
			if taskGroups != nil && len(*taskGroups) > 0 {
				return fmt.Errorf("task group %s still exists after destroy", tgID)
			}
			return nil
		}); err != nil {
			return err
		}
	}

	return nil
}

// captureTaskGroupEvidence performs a real live API GET of the created task group
// and persists the response as forge demo live-evidence (before the resource is
// destroyed). Best-effort: a capture failure never fails the test — the read-back
// assertions above are the authoritative live proof; this only feeds the demo.
func captureTaskGroupEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		tgID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort: client build failure does not fail the test
		}
		taskGroups, err := clients.TaskAgentClient.GetTaskGroups(context.Background(), taskagent.GetTaskGroupsArgs{
			Project:     &projectID,
			TaskGroupId: &tgID,
		})
		if err != nil || taskGroups == nil || len(*taskGroups) == 0 {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/taskgroups/%s?api-version=7.1", orgURL, projectID, tgID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-task-group", url, (*taskGroups)[0])
		return nil
	}
}
