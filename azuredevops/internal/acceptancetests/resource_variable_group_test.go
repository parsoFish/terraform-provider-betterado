package acceptancetests

// The tests in this file use the mock clients in mock_client.go to mock out
// the Azure DevOps client operations.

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccVariableGroup_basic verifies that a variable group can be created on the standing
// fixture project (avoids the 1000-project limit), that the server-computed metadata and
// a non-default is_read_only are read back, that the plan is then empty, that an update
// changes is_read_only, and that the group imports.
func TestAccVariableGroup_basic(t *testing.T) {
	vgName := testutils.GenerateResourceName()
	tfVarGroupNode := "betterado_variable_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupBasicFixture(vgName, true),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupExistsMux(vgName, false),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "project_id"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "name", vgName),
					resource.TestCheckResourceAttr(tfVarGroupNode, "description", "test description"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.#", "1"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.0.is_read_only", "true"),
					checkVariableGroupAPIVariableReadOnly(tfVarGroupNode, "key1", true),
					resource.TestCheckResourceAttr(tfVarGroupNode, "type", "Vsts"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "is_shared", "false"),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "modified_by"),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "modified_on"),
					captureVariableGroupEvidence(tfVarGroupNode),
				),
			},
			{
				Config:             hclVariableGroupBasicFixture(vgName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclVariableGroupBasicFixture(vgName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.0.is_read_only", "false"),
					checkVariableGroupAPIVariableReadOnly(tfVarGroupNode, "key1", false),
					resource.TestCheckResourceAttr(tfVarGroupNode, "type", "Vsts"),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "modified_on"),
				),
			},
			{
				ResourceName:            tfVarGroupNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfVarGroupNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"modified_on", "modified_by"},
			},
		},
	})
}

// TestAccVariableGroup_update verifies that a variable group can be updated.
func TestAccVariableGroup_update(t *testing.T) {
	vgName := testutils.GenerateResourceName()
	vgName2 := testutils.GenerateResourceName()
	tfVarGroupNode := "betterado_variable_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupBasicFixture(vgName, false),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupExistsMux(vgName, false),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "project_id"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "name", vgName),
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.#", "1"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfVarGroupNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfVarGroupNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclVariableGroupUpdateFixture(vgName2),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupExistsMux(vgName2, true),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "project_id"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "name", vgName2),
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.#", "3"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "description", "update description"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfVarGroupNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfVarGroupNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"variable"},
			},
			{
				Config: hclVariableGroupBasicFixture(vgName, false),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupExistsMux(vgName, false),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "project_id"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "name", vgName),
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.#", "1"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfVarGroupNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfVarGroupNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccVariableGroup_secretValue verifies that a variable group can store secret values.
func TestAccVariableGroup_secretValue(t *testing.T) {
	vgName := testutils.GenerateResourceName()
	tfVarGroupNode := "betterado_variable_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupSecretValueFixture(vgName),
				Check: resource.ComposeTestCheckFunc(
					checkVariableGroupExistsMux(vgName, true),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "project_id"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "name", vgName),
					resource.TestCheckResourceAttr(tfVarGroupNode, "description", "test description"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.#", "1"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.0.is_secret", "true"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				Config:             hclVariableGroupSecretValueFixture(vgName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfVarGroupNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfVarGroupNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"variable", "modified_on", "modified_by"},
			},
		},
	})
}

func TestAccVariableGroup_keyVault_basic(t *testing.T) {
	if os.Getenv("TEST_SERVICE_PRINCIPAL_ID") == "" || os.Getenv("TEST_SERVICE_PRINCIPAL_KEY") == "" ||
		os.Getenv("TEST_ARM_TENANT_ID") == "" || os.Getenv("TEST_ARM_SUBSCRIPTION_ID") == "" ||
		os.Getenv("TEST_ARM_SUBSCRIPTION_NAME") == "" || os.Getenv("TEST_ARM_KV_NAME") == "" {
		t.Skip("Skip test as `TEST_SERVICE_PRINCIPAL_ID` or `TEST_SERVICE_PRINCIPAL_KEY` or `TEST_ARM_TENANT_ID` or `TEST_ARM_SUBSCRIPTION_ID` or `TEST_ARM_SUBSCRIPTION_NAME` or `TEST_ARM_KV_NAME` is not set")
	}

	vgKeyVault := testutils.GenerateResourceName()
	tfVarGroupNode := "betterado_variable_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupAzureKeyVaultFixture(vgKeyVault),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "project_id"),
					resource.TestCheckResourceAttr(tfVarGroupNode, "name", vgKeyVault),
					checkVariableGroupExistsMux(vgKeyVault, false),
					resource.TestCheckResourceAttr(tfVarGroupNode, "type", "AzureKeyVault"),
					resource.TestCheckResourceAttrSet(tfVarGroupNode, "key_vault.0.last_refreshed_on"),
				),
				ExpectNonEmptyPlan: false,
			},
			{
				Config:             hclVariableGroupAzureKeyVaultFixture(vgKeyVault),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfVarGroupNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfVarGroupNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"key_vault.0.search_depth"},
			},
		},
	})
}

// checkVariableGroupExistsMux verifies a variable group exists.
// Uses GetDirectClient since we're using ProtoV6ProviderFactories (mux).
func checkVariableGroupExistsMux(expectedName string, expectedAllowAccess bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		varGroup, ok := s.RootModule().Resources["betterado_variable_group.test"]
		if !ok {
			return fmt.Errorf("Did not find a variable group in the TF state")
		}

		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("GetDirectClient: %v", err)
		}

		variableGroupID, err := strconv.Atoi(varGroup.Primary.ID)
		if err != nil {
			return err
		}
		projectID := varGroup.Primary.Attributes["project_id"]

		variableGroup, err := clients.TaskAgentClient.GetVariableGroup(
			context.Background(),
			taskagent.GetVariableGroupArgs{
				GroupId: &variableGroupID,
				Project: &projectID,
			},
		)
		if err != nil {
			return err
		}

		if *variableGroup.Name != expectedName {
			return fmt.Errorf("Variable Group has Name=%s, but expected %s", *variableGroup.Name, expectedName)
		}

		// testing Allow access with definition reference AzDo object
		definitionReference, err := clients.BuildClient.GetProjectResources(
			context.Background(),
			build.GetProjectResourcesArgs{
				Project: &projectID,
				Type:    converter.String("variablegroup"),
				Id:      &varGroup.Primary.ID,
			},
		)
		if err != nil {
			return fmt.Errorf("GetProjectResources: %v", err)
		}

		if expectedAllowAccess {
			if len(*definitionReference) == 0 {
				return fmt.Errorf("reference should be not empty for allow access true")
			}
			if len(*definitionReference) > 0 && *(*definitionReference)[0].Authorized != expectedAllowAccess {
				return fmt.Errorf("Variable Group has Allow_access=%t, but expected %t", *(*definitionReference)[0].Authorized, expectedAllowAccess)
			}
		} else if len(*definitionReference) > 0 {
			return fmt.Errorf("Definition reference should be empty for allow access false")
		}
		return nil
	}
}

// checkVariableGroupDestroyedMux is the CheckDestroy hook for variable group tests. It asks
// the service for every variable group in the state and waits (EventuallyGone) until each is
// no longer served: the service keeps returning a deleted group, as 404 or as an empty
// object, for a while after the delete.
func checkVariableGroupDestroyedMux(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("GetDirectClient: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_variable_group" {
			continue
		}
		groupID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("variable group ID %q is not an integer: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			vg, getErr := clients.TaskAgentClient.GetVariableGroup(context.Background(), taskagent.GetVariableGroupArgs{
				GroupId: &groupID,
				Project: &projectID,
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("looking up variable group %d: %v", groupID, getErr)
			}
			if vg == nil || vg.Id == nil {
				return nil
			}
			return fmt.Errorf("variable group %d still exists in project %s", groupID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkVariableGroupAPIVariableReadOnly reads the group straight from the API and checks the
// isReadOnly flag the service holds for one variable.
func checkVariableGroupAPIVariableReadOnly(tfNode, variableName string, expected bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("GetDirectClient: %v", err)
		}
		groupID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		vg, err := clients.TaskAgentClient.GetVariableGroup(context.Background(), taskagent.GetVariableGroupArgs{GroupId: &groupID, Project: &projectID})
		if err != nil {
			return err
		}
		if vg == nil || vg.Variables == nil {
			return fmt.Errorf("variable group %d came back without variables", groupID)
		}
		raw, ok := (*vg.Variables)[variableName].(map[string]interface{})
		if !ok {
			return fmt.Errorf("variable %q is missing from variable group %d", variableName, groupID)
		}
		got, _ := raw["isReadOnly"].(bool)
		if got != expected {
			return fmt.Errorf("variable %q has isReadOnly=%t, expected %t", variableName, got, expected)
		}
		return nil
	}
}

// captureVariableGroupEvidence performs a real live API GET of the created variable group
// and persists the response as forge demo live-evidence (before the resource is destroyed).
// Best-effort: a capture failure never fails the test.
func captureVariableGroupEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		vgIDStr := res.Primary.ID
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
		_ = testutils.CaptureLiveEvidence("acceptance-resource-variable-group", url, vg)
		return nil
	}
}

// ── HCL fixtures using the standing fixture project ───────────────────────────

func hclVariableGroupBasicFixture(variableGroupName string, readOnly bool) string {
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
    name         = "key1"
    value        = "value1"
    is_read_only = %[3]t
  }
}`, variableGroupName, SharedFixtureProjectName, readOnly)
}

func hclVariableGroupUpdateFixture(variableGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "update description"
  allow_access = true
  variable {
    name         = "key1"
    secret_value = "value1"
    is_secret    = true
  }
  variable {
    name  = "key2"
    value = "value2"
  }
  variable {
    name = "key3"
  }
}`, variableGroupName, SharedFixtureProjectName)
}

func hclVariableGroupSecretValueFixture(variableGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "test description"
  allow_access = true
  variable {
    name         = "key1"
    secret_value = "value1"
    is_secret    = true
  }
}`, variableGroupName, SharedFixtureProjectName)
}

func hclVariableGroupAzureKeyVaultFixture(variableGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[8]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id            = data.betterado_project.fixture.id
  service_endpoint_name = "%[1]sAzureRM"
  credentials {
    serviceprincipalid  = "%[2]s"
    serviceprincipalkey = "%[3]s"
  }
  azurerm_spn_tenantid                   = "%[4]s"
  azurerm_subscription_id                = "%[5]s"
  azurerm_subscription_name              = "%[6]s"
  service_endpoint_authentication_scheme = "ServicePrincipal"
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "A sample variable group."
  allow_access = false
  key_vault = [{
    name                = "%[7]s"
    service_endpoint_id = betterado_serviceendpoint_azurerm.test.id
  }]
  variable {
    name = "key1"
  }
}
`, variableGroupName, os.Getenv("TEST_SERVICE_PRINCIPAL_ID"), os.Getenv("TEST_SERVICE_PRINCIPAL_KEY"),
		os.Getenv("TEST_ARM_TENANT_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_NAME"),
		os.Getenv("TEST_ARM_KV_NAME"), SharedFixtureProjectName)
}

// TestAccVariableGroup_validation covers the plan-time validators: nothing is created because
// every step fails before apply.
func TestAccVariableGroup_validation(t *testing.T) {
	const (
		zeroUUID = "00000000-0000-0000-0000-000000000000"
		kvBlock  = `
  key_vault = [{
    name                = "vault"
    service_endpoint_id = "00000000-0000-0000-0000-000000000000"
  }]`
	)
	cfg := func(projectID, name, body string) string {
		return fmt.Sprintf(`
resource "betterado_variable_group" "test" {
  project_id = %q
  name       = %q
%s
}
`, projectID, name, body)
	}

	// variableBlock renders one variable block from "key = value" lines.
	variableBlock := func(lines ...string) string {
		return "\n  variable {\n    " + strings.Join(lines, "\n    ") + "\n  }"
	}
	plainVariable := variableBlock(`name = "a"`)

	cases := []struct {
		name   string
		config string
		expect string
	}{
		{"invalid project_id", cfg("not-a-uuid", "g", plainVariable), `"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
		{"blank name", cfg(zeroUUID, "   ", plainVariable), `must not be empty or blank`},
		{"no variable", cfg(zeroUUID, "g", ``), `must have a configuration value`},
		{"two key_vault blocks", cfg(zeroUUID, "g", plainVariable+`
  key_vault = [
    { name = "v1", service_endpoint_id = "00000000-0000-0000-0000-000000000000" },
    { name = "v2", service_endpoint_id = "00000000-0000-0000-0000-000000000000" },
  ]`), `at most 1`},
		{"blank key_vault name", cfg(zeroUUID, "g", plainVariable+`
  key_vault = [{ name = " ", service_endpoint_id = "00000000-0000-0000-0000-000000000000" }]`), `must not be empty or blank`},
		{"key_vault service_endpoint_id not a UUID", cfg(zeroUUID, "g", plainVariable+`
  key_vault = [{ name = "v", service_endpoint_id = "nope" }]`), `"nope"\s+given\s+for\s+"key_vault\[0\]\.service_endpoint_id"\s+is\s+not\s+a\s+UUID`},
		{"value conflicts with key_vault", cfg(zeroUUID, "g", variableBlock(`name = "a"`, `value = "x"`)+kvBlock), `cannot be set on a variable when key_vault`},
		{"is_secret conflicts with key_vault", cfg(zeroUUID, "g", variableBlock(`name = "a"`, `is_secret = true`, `secret_value = "x"`)+kvBlock), `cannot be set on a variable when key_vault`},
		{"value mixed with is_secret", cfg(zeroUUID, "g", variableBlock(`name = "a"`, `value = "x"`, `is_secret = true`, `secret_value = "y"`)), `can have either only`},
		{"secret_value without is_secret", cfg(zeroUUID, "g", variableBlock(`name = "a"`, `secret_value = "y"`)), `must be set together`},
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
