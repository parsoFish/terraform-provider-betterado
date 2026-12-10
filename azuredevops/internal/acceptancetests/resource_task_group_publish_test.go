//go:build (all || resource_task_group) && !exclude_resource_task_group

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

var regexpTaskGroupPreviewOn = regexp.MustCompile(`cannot\s+be\s+set\s+to\s+preview`)

// taskGroupPublishTaskGroupLocation is the route of the task group collection; its PUT publishes a draft.
const taskGroupPublishTaskGroupLocation = "6c08ffbf-dbf1-4f9a-94e5-a1cbd47005e7"

func hclTaskGroupPublishParent(resName, name string) string {
	return fmt.Sprintf(`
resource "betterado_task_group" %[1]q {
  project_id    = data.betterado_project.test.id
  name          = %[2]q
  friendly_name = %[2]q
  category      = "Build"

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, resName, name)
}

func hclTaskGroupPublishProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

func hclTaskGroupDraft(name, description, parentNode string) string {
	return hclTaskGroupPublishProject() +
		hclTaskGroupPublishParent("first", name+"-a") +
		hclTaskGroupPublishParent("second", name+"-b") + fmt.Sprintf(`
resource "betterado_task_group" "draft" {
  project_id           = data.betterado_project.test.id
  name                 = "%[1]s-draft"
  friendly_name        = "%[1]s-draft"
  description          = %[2]q
  category             = "Build"
  parent_definition_id = %[3]s.id

  version = [{
    major   = 1
    minor   = 1
    patch   = 0
    is_test = true
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, description, parentNode)
}

func TestAccTaskGroup_draft(t *testing.T) {
	name := testutils.GenerateResourceName()
	draft := "betterado_task_group.draft"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTaskGroupDraft(name, "a draft", "betterado_task_group.first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(draft, "parent_definition_id", "betterado_task_group.first", "id"),
					resource.TestCheckResourceAttr("betterado_task_group.first", "parent_definition_id", ""),
					resource.TestCheckResourceAttr(draft, "description", "a draft"),
					checkTaskGroupExtraReadOnlyAttributes(draft),
					checkTaskGroupExtraReadOnlyAttributes("betterado_task_group.first"),
					captureTaskGroupEvidence(draft),
				),
			},
			{
				Config:             hclTaskGroupDraft(name, "a draft", "betterado_task_group.first"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// an in-place update keeps the draft attached to its parent
			{
				Config: hclTaskGroupDraft(name, "a changed draft", "betterado_task_group.first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(draft, "parent_definition_id", "betterado_task_group.first", "id"),
					resource.TestCheckResourceAttr(draft, "description", "a changed draft"),
					checkTaskGroupExtraReadOnlyAttributes(draft),
				),
			},
			// another parent replaces the draft
			{
				Config: hclTaskGroupDraft(name, "a changed draft", "betterado_task_group.second"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(draft, "parent_definition_id", "betterado_task_group.second", "id"),
					checkTaskGroupExtraReadOnlyAttributes(draft),
				),
			},
			{
				ResourceName:            draft,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       importTaskGroupID(draft),
				ImportStateVerifyIgnore: []string{"delete_comment"},
			},
		},
	})
}

func hclTaskGroupPreview(name, previewLines string) string {
	return hclTaskGroupPublishProject() + fmt.Sprintf(`
resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.test.id
  name          = %[1]q
  friendly_name = %[1]q
  category      = "Build"
%[2]s
  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, previewLines)
}

// taskGroupPublishAsPreview makes the task group hold a preview version the only way the service has: a draft of
// it is published as a preview. The test does it with the service's own calls because the provider does not
// publish drafts: it creates the draft, then publishes it into the task group. It runs through live.sh.
func taskGroupPublishAsPreview(t *testing.T, ids *taskGroupPublishIDs) func() {
	return func() {
		t.Helper()
		clients, err := getDirectClient()
		if err != nil {
			t.Fatalf("building the client: %v", err)
		}
		parent, err := uuid.Parse(ids.id)
		if err != nil {
			t.Fatalf("the task group id %q: %v", ids.id, err)
		}
		major, minor, patch, isTest := 1, 1, 0, true
		name, category := ids.name+"-draft", "Build"
		taskID := uuid.MustParse("d9bafed4-0b18-4f58-968d-86655b4d2ce9")
		versionSpec, definitionType, enabled, condition := "2.*", "task", true, "succeeded()"
		draft, err := clients.TaskAgentClient.AddTaskGroup(context.Background(), taskagent.AddTaskGroupArgs{
			Project: &ids.project,
			TaskGroup: &taskagent.TaskGroupCreateParameter{
				Name: &name, FriendlyName: &name, Category: &category, ParentDefinitionId: &parent,
				Version: &taskagent.TaskVersion{Major: &major, Minor: &minor, Patch: &patch, IsTest: &isTest},
				Tasks: &[]taskagent.TaskGroupStep{{
					DisplayName: &name, Enabled: &enabled, Condition: &condition,
					Task: &taskagent.TaskDefinitionReference{Id: &taskID, VersionSpec: &versionSpec, DefinitionType: &definitionType},
				}},
			},
		})
		if err != nil || draft == nil || draft.Id == nil {
			t.Fatalf("creating the draft: %v", err)
		}

		preview, parentRevision := true, ids.revision
		body, err := json.Marshal(taskagent.PublishTaskGroupMetadata{
			TaskGroupId: draft.Id, TaskGroupRevision: draft.Revision, ParentDefinitionRevision: &parentRevision, Preview: &preview,
		})
		if err != nil {
			t.Fatal(err)
		}
		impl, ok := clients.TaskAgentClient.(*taskagent.ClientImpl)
		if !ok {
			t.Fatalf("the task agent client is a %T", clients.TaskAgentClient)
		}
		location := uuid.MustParse(taskGroupPublishTaskGroupLocation)
		resp, err := impl.Client.Send(context.Background(), http.MethodPut, location, "7.1-preview.1",
			map[string]string{"project": ids.project}, url.Values{"parentTaskGroupId": {ids.id}},
			bytes.NewReader(body), "application/json", "application/json", nil)
		if err != nil {
			t.Fatalf("publishing the draft as a preview: %v", err)
		}
		defer resp.Body.Close()
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			t.Fatalf("reading the answer to the publish: %v", err)
		}
	}
}

// taskGroupPublishIDs carries what the preview test needs from the first step into its later steps.
type taskGroupPublishIDs struct {
	project  string
	id       string
	name     string
	revision int
}

func captureTaskGroupPublishIDs(tfNode string, ids *taskGroupPublishIDs) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tg, attrs, err := getTaskGroupFromAPI(s, tfNode)
		if err != nil {
			return err
		}
		if tg.Revision == nil {
			return fmt.Errorf("the service returned no revision")
		}
		ids.project, ids.id, ids.name, ids.revision = attrs["project_id"], attrs["id"], attrs["name"], *tg.Revision
		return nil
	}
}

func checkTaskGroupAPIPreview(tfNode string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tg, _, err := getTaskGroupFromAPI(s, tfNode)
		if err != nil {
			return err
		}
		if got := tg.Preview != nil && *tg.Preview; got != want {
			return fmt.Errorf("the service reports preview %t, want %t", got, want)
		}
		return nil
	}
}

func TestAccTaskGroup_publishPreview(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "betterado_task_group.test"
	ids := &taskGroupPublishIDs{}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTaskGroupPreview(name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "preview", "false"),
					checkTaskGroupAPIPreview(node, false),
					captureTaskGroupPublishIDs(node, ids),
				),
			},
			// The service now holds a preview version of the group: unset preview reports it, and plans no change.
			{
				PreConfig: taskGroupPublishAsPreview(t, ids),
				Config:    hclTaskGroupPreview(name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "preview", "true"),
					checkTaskGroupAPIPreview(node, true),
					checkTaskGroupExtraReadOnlyAttributes(node),
					captureTaskGroupEvidence(node),
				),
			},
			{
				Config:             hclTaskGroupPreview(name, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// preview = false publishes it
			{
				Config: hclTaskGroupPreview(name, "  preview                = false\n  disable_prior_versions = true\n"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "preview", "false"),
					resource.TestCheckResourceAttr(node, "disable_prior_versions", "true"),
					checkTaskGroupAPIPreview(node, false),
					checkTaskGroupExtraReadOnlyAttributes(node),
				),
			},
			{
				Config:             hclTaskGroupPreview(name, "  preview                = false\n  disable_prior_versions = true\n"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       importTaskGroupID(node),
				ImportStateVerifyIgnore: []string{"delete_comment", "disable_prior_versions"},
			},
		},
	})
}

func TestAccTaskGroup_previewCannotBeSetOn(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclTaskGroupPreview(name, "  preview = true\n"),
				PlanOnly:    true,
				ExpectError: regexpTaskGroupPreviewOn,
			},
		},
	})
}
