package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	taskagentsvc "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func TestAccVariableGroupVariable_basic(t *testing.T) {
	vgName := testutils.GenerateResourceName()
	node := "betterado_variable_group_variable.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupVariableDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupVariableBasic(vgName, "foo"),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupVariableExists(node),
					resource.TestCheckResourceAttr(node, "name", "test-key"),
					resource.TestCheckResourceAttr(node, "value", "foo"),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttrSet(node, "variable_group_id"),
					resource.TestCheckResourceAttr(node, "is_read_only", "false"),
					checkVariableGroupVariableReadOnlyInAPI(node, false),
					captureVariableGroupVariableEvidence(node),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				Config:             hclVariableGroupVariableBasic(vgName, "foo"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclVariableGroupVariableBasic(vgName, "bar"),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupVariableExists(node),
					resource.TestCheckResourceAttr(node, "name", "test-key"),
					resource.TestCheckResourceAttr(node, "value", "bar"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccVariableGroupVariable_secret(t *testing.T) {
	vgName := testutils.GenerateResourceName()
	node := "betterado_variable_group_variable.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupVariableDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupVariableSecret(vgName, "foo"),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupVariableExists(node),
					resource.TestCheckResourceAttr(node, "name", "test-key"),
					resource.TestCheckResourceAttr(node, "secret_value", "foo"),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttrSet(node, "variable_group_id"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				Config:             hclVariableGroupVariableSecret(vgName, "foo"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret_value"},
			},
			{
				Config: hclVariableGroupVariableSecret(vgName, "bar"),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupVariableExists(node),
					resource.TestCheckResourceAttr(node, "name", "test-key"),
					resource.TestCheckResourceAttr(node, "secret_value", "bar"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret_value"},
			},
		},
	})
}

func checkVariableGroupVariableDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_variable_group_variable" {
			continue
		}

		err := testutils.EventuallyGone(func() error {
			ok, err := checkVariableGroupVariableFromState(res)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil // the group went with it
				}
				return err
			}
			if ok {
				return fmt.Errorf("variable %s still exists", res.Primary.ID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func checkVariableGroupVariableExists(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		state, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("Did not find a variable group in the TF state")
		}

		ok, err := checkVariableGroupVariableFromState(state)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%q doesn't exist", node)
		}
		return nil
	}
}

func checkVariableGroupVariableFromState(res *terraform.ResourceState) (bool, error) {
	projectId, groupId, name, err := taskagentsvc.ResourceVariableGroupVariableParseId(res.Primary.ID)
	if err != nil {
		return false, err
	}

	clients, err := testutils.GetDirectClient()
	if err != nil {
		return false, fmt.Errorf("GetDirectClient: %v", err)
	}

	resp, err := clients.TaskAgentClient.GetVariableGroup(
		context.Background(),
		taskagent.GetVariableGroupArgs{
			GroupId: &groupId,
			Project: &projectId,
		},
	)
	if err != nil {
		return false, err
	}

	if resp == nil || resp.Variables == nil {
		// The service answers a deleted group with no variables rather than a 404.
		return false, nil
	}

	vars := *resp.Variables
	_, ok := vars[name]
	return ok, nil
}

// checkVariableGroupVariableReadOnlyInAPI asserts, from the service itself, whether the
// variable is stored as read only.
func checkVariableGroupVariableReadOnlyInAPI(node string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("did not find %s in the TF state", node)
		}
		projectID, groupID, name, err := taskagentsvc.ResourceVariableGroupVariableParseId(res.Primary.ID)
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("GetDirectClient: %v", err)
		}
		vg, err := clients.TaskAgentClient.GetVariableGroup(context.Background(), taskagent.GetVariableGroupArgs{
			GroupId: &groupID,
			Project: &projectID,
		})
		if err != nil {
			return err
		}
		if vg.Variables == nil {
			return fmt.Errorf("unexpected null variables in group response")
		}
		entry, ok := (*vg.Variables)[name].(map[string]interface{})
		if !ok {
			return fmt.Errorf("variable %q not found in the group", name)
		}
		got, _ := entry["isReadOnly"].(bool)
		if got != want {
			return fmt.Errorf("variable %q: isReadOnly = %v in the service, want %v", name, got, want)
		}
		return nil
	}
}

func TestAccVariableGroupVariable_isReadOnly(t *testing.T) {
	vgName := testutils.GenerateResourceName()
	node := "betterado_variable_group_variable.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupVariableDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupVariableReadOnly(vgName, "locked", "true"),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupVariableExists(node),
					resource.TestCheckResourceAttr(node, "value", "locked"),
					resource.TestCheckResourceAttr(node, "is_read_only", "true"),
					checkVariableGroupVariableReadOnlyInAPI(node, true),
				),
			},
			{
				Config:             hclVariableGroupVariableReadOnly(vgName, "locked", "true"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// An update of the value alone must not drop the read-only flag.
				Config: hclVariableGroupVariableReadOnly(vgName, "still-locked", "true"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "value", "still-locked"),
					resource.TestCheckResourceAttr(node, "is_read_only", "true"),
					checkVariableGroupVariableReadOnlyInAPI(node, true),
				),
			},
			{
				Config: hclVariableGroupVariableReadOnly(vgName, "still-locked", "false"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_read_only", "false"),
					checkVariableGroupVariableReadOnlyInAPI(node, false),
				),
			},
			{
				Config:             hclVariableGroupVariableReadOnly(vgName, "still-locked", "false"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccVariableGroupVariable_validation covers the plan-time validators: nothing is
// created because every step fails before apply.
func TestAccVariableGroupVariable_validation(t *testing.T) {
	const zeroUUID = "00000000-0000-0000-0000-000000000000"
	cfg := func(projectID, groupID, name, body string) string {
		return fmt.Sprintf(`
resource "betterado_variable_group_variable" "test" {
  project_id        = %q
  variable_group_id = %q
  name              = %q
  %s
}
`, projectID, groupID, name, body)
	}

	cases := []struct {
		name   string
		config string
		expect string
	}{
		{"invalid project_id", cfg("not-a-uuid", "1", "v", `value = "x"`), `"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
		{"empty variable_group_id", cfg(zeroUUID, "", "v", `value = "x"`), `numeric id of a variable group`},
		{"non numeric variable_group_id", cfg(zeroUUID, "abc", "v", `value = "x"`), `numeric id of a variable group`},
		{"empty name", cfg(zeroUUID, "1", "", `value = "x"`), `string length must be at least 1`},
		{"neither value nor secret_value", cfg(zeroUUID, "1", "v", ``), `one \(and only one\) of`},
		{"both value and secret_value", cfg(zeroUUID, "1", "v", `value = "x"
  secret_value = "y"`), `one \(and only one\) of`},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      c.config,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(c.expect),
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

// captureVariableGroupVariableEvidence fetches the variable group via the ADO REST API
// and persists the response as forge demo live-evidence (before the resource is destroyed).
// Best-effort: a capture failure never fails the test.
func captureVariableGroupVariableEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		vgIDStr := res.Primary.Attributes["variable_group_id"]
		vgID, parseErr := strconv.Atoi(vgIDStr)
		if parseErr != nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, clientErr := testutils.GetDirectClient()
		if clientErr != nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		vg, getErr := clients.TaskAgentClient.GetVariableGroup(context.Background(), taskagent.GetVariableGroupArgs{
			GroupId: &vgID,
			Project: &projectID,
		})
		if getErr != nil || vg == nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		if len(orgURL) > 0 && orgURL[len(orgURL)-1] == '/' {
			orgURL = orgURL[:len(orgURL)-1]
		}
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/variablegroups/%s?api-version=7.1", orgURL, projectID, vgIDStr)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-variable-group-variable", url, vg)
		return nil
	}
}

func TestAccVariableGroupVariable_ForEach_ConcurrentCreate(t *testing.T) {
	vgName := testutils.GenerateResourceName()

	var nodes []string

	for i := 0; i < 20; i++ {
		nodes = append(nodes, fmt.Sprintf(`betterado_variable_group_variable.test.%d`, i))
	}

	var checks []resource.TestCheckFunc
	for _, n := range nodes {
		checks = append(checks, checkVariableGroupVariableExists(n))
	}

	steps := []resource.TestStep{
		{
			Config:             hclVariableGroupVariableForEach(vgName),
			Check:              resource.ComposeTestCheckFunc(checks...),
			ExpectNonEmptyPlan: false,
		},
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

// ── HCL fixtures using the standing fixture project ───────────────────────────

func hclVariableGroupVariableBasic(variableGroupName, val string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "test description"
  allow_access = false
  variable {
    name  = "key1"
    value = "value1"
  }
  variable {
    name         = "skey1"
    secret_value = "svalue1"
    is_secret    = true
  }
  lifecycle {
    ignore_changes = [variable]
  }
}
resource "betterado_variable_group_variable" "test" {
  project_id        = data.betterado_project.fixture.id
  variable_group_id = betterado_variable_group.test.id
  name              = "test-key"
  value             = %[2]q
}
`, variableGroupName, val, SharedFixtureProjectName)
}

func hclVariableGroupVariableReadOnly(variableGroupName, val, readOnly string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[4]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "test description"
  allow_access = false
  variable {
    name  = "key1"
    value = "value1"
  }
  lifecycle {
    ignore_changes = [variable]
  }
}
resource "betterado_variable_group_variable" "test" {
  project_id        = data.betterado_project.fixture.id
  variable_group_id = betterado_variable_group.test.id
  name              = "test-key"
  value             = %[2]q
  is_read_only      = %[3]s
}
`, variableGroupName, val, readOnly, SharedFixtureProjectName)
}

func hclVariableGroupVariableSecret(variableGroupName, val string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "test description"
  allow_access = false
  variable {
    name  = "key1"
    value = "value1"
  }
  variable {
    name         = "skey1"
    secret_value = "svalue1"
    is_secret    = true
  }
  lifecycle {
    ignore_changes = [variable]
  }
}
resource "betterado_variable_group_variable" "test" {
  project_id        = data.betterado_project.fixture.id
  variable_group_id = betterado_variable_group.test.id
  name              = "test-key"
  secret_value      = %[2]q
}
`, variableGroupName, val, SharedFixtureProjectName)
}

func hclVariableGroupVariableForEach(variableGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "test description"
  allow_access = false

  variable {
    name  = "seed"
    value = "seed"
  }
  lifecycle {
    ignore_changes = [variable]
  }
}

resource "betterado_variable_group_variable" "test" {
  count             = 20
  project_id        = data.betterado_project.fixture.id
  variable_group_id = betterado_variable_group.test.id
  name              = "key${count.index}"
  value             = "val${count.index}"
}
`, variableGroupName, SharedFixtureProjectName)
}
