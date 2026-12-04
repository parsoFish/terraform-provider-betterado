//go:build (all || resource_task_definition) && !exclude_resource_task_definition

package acceptancetests

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
)

// taskDefinitionAccPackage writes a task package (a zip with task.json at its
// root) for the task and version, and returns its path.
func taskDefinitionAccPackage(t *testing.T, taskID uuid.UUID, name, version, description string) string {
	t.Helper()
	var major, minor, patch int
	if _, err := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatalf("version %q is not major.minor.patch: %v", version, err)
	}
	manifest := fmt.Sprintf(`{
  "id": %q,
  "name": %q,
  "friendlyName": %q,
  "description": %q,
  "helpMarkDown": "Acceptance test task",
  "category": "Utility",
  "author": "betterado acceptance test",
  "visibility": ["Build"],
  "runsOn": ["Agent"],
  "version": {"Major": %d, "Minor": %d, "Patch": %d},
  "minimumAgentVersion": "2.144.0",
  "instanceNameFormat": "Run %s",
  "inputs": [{"name": "message", "type": "string", "label": "Message", "defaultValue": "hello", "required": false}],
  "execution": {"Node16": {"target": "index.js"}}
}`, taskID.String(), name, name, description, major, minor, patch, name)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for file, body := range map[string]string{
		"task.json": manifest,
		"index.js":  "console.log('hello');\n",
	} {
		w, err := zw.Create(file)
		if err != nil {
			t.Fatalf("creating %s in the task package: %v", file, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("writing %s in the task package: %v", file, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("closing the task package: %v", err)
	}
	p := filepath.Join(t.TempDir(), name+"-"+version+".zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("writing the task package: %v", err)
	}
	return p
}

func hclTaskDefinitionResource(packagePath string) string {
	return fmt.Sprintf(`
resource "betterado_task_definition" "test" {
  package_path = %q
}
`, packagePath)
}

// TestAccTaskDefinitionResource_upload uploads a custom task, changes the
// package so that another version replaces it, and imports it.
func TestAccTaskDefinitionResource_upload(t *testing.T) {
	taskID := uuid.New()
	name := "testacc" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	v1 := taskDefinitionAccPackage(t, taskID, name, "1.0.0", "first version")
	v2 := taskDefinitionAccPackage(t, taskID, name, "1.0.1", "second version")
	tfNode := "betterado_task_definition.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskDefinitionDestroyed(taskID),
		Steps: []resource.TestStep{
			{
				Config: hclTaskDefinitionResource(v1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "task_id", taskID.String()),
					resource.TestCheckResourceAttr(tfNode, "version", "1.0.0"),
					resource.TestCheckResourceAttr(tfNode, "id", taskID.String()+"/1.0.0"),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "friendly_name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "first version"),
					resource.TestCheckResourceAttr(tfNode, "category", "Utility"),
					resource.TestCheckResourceAttr(tfNode, "author", "betterado acceptance test"),
					resource.TestCheckResourceAttr(tfNode, "server_owned", "false"),
					resource.TestCheckResourceAttr(tfNode, "package_path", v1),
					resource.TestCheckResourceAttrSet(tfNode, "package_sha256"),
					checkTaskDefinitionResourceMatchesTheService(tfNode),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclTaskDefinitionResource(v1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// A different package: version 1.0.1 replaces version 1.0.0.
			{
				Config: hclTaskDefinitionResource(v2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "version", "1.0.1"),
					resource.TestCheckResourceAttr(tfNode, "id", taskID.String()+"/1.0.1"),
					resource.TestCheckResourceAttr(tfNode, "description", "second version"),
					resource.TestCheckResourceAttr(tfNode, "package_path", v2),
					checkTaskDefinitionResourceMatchesTheService(tfNode),
				),
			},
			{
				Config:             hclTaskDefinitionResource(v2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"package_path", "package_sha256"},
			},
		},
	})
}

// checkTaskDefinitionResourceMatchesTheService reads the task definition the state names
// from the service and compares the attributes the resource reads back.
func checkTaskDefinitionResourceMatchesTheService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", tfNode)
		}
		taskID, err := uuid.Parse(res.Primary.Attributes["task_id"])
		if err != nil {
			return fmt.Errorf("task_id is not a UUID: %w", err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		version := res.Primary.Attributes["version"]
		def, err := clients.TaskAgentOrgExtrasClient.GetTaskDefinition(clients.Ctx, taskID, version)
		if err != nil {
			return fmt.Errorf("reading version %s of task %s: %w", version, taskID, err)
		}
		if def.Name == nil || *def.Name != res.Primary.Attributes["name"] {
			return fmt.Errorf("the service reports another name than the state")
		}
		if def.Description == nil || *def.Description != res.Primary.Attributes["description"] {
			return fmt.Errorf("the service reports another description than the state")
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-task-definition",
			fmt.Sprintf("%s/_apis/distributedtask/tasks/%s/%s?api-version=7.1-preview.1", orgURL, taskID, version), def)
		return nil
	}
}

// checkTaskDefinitionDestroyed fails while any version of the task is still
// served. The service can serve a deleted task for a few seconds.
func checkTaskDefinitionDestroyed(taskID uuid.UUID) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			defs, err := clients.TaskAgentOrgExtrasClient.ListTaskDefinitions(clients.Ctx, taskID)
			if err != nil {
				if taskagentorgextras.IsNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading task %s after destroy: %w", taskID, err)
			}
			if len(defs) > 0 {
				return fmt.Errorf("task %s still has %d version(s) after destroy", taskID, len(defs))
			}
			return nil
		})
	}
}
