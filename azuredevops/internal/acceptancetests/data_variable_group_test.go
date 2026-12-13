package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccVariableGroupDataSource_Basic(t *testing.T) {
	variableGroupName := testutils.GenerateResourceName()

	tfNode := "data.betterado_variable_group.vg"
	resNode := "betterado_variable_group.vg"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupDataSourceFixture(variableGroupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", variableGroupName),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "variable.#"),
					resource.TestCheckResourceAttr(tfNode, "variable.#", "3"),
					// the group is authorised for all pipelines; the data source used to report false
					resource.TestCheckResourceAttr(tfNode, "allow_access", "true"),
					resource.TestCheckResourceAttr(tfNode, "type", "Vsts"),
					resource.TestCheckResourceAttr(tfNode, "is_shared", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfNode, "modified_by"),
					resource.TestCheckResourceAttrSet(tfNode, "modified_on"),
					resource.TestCheckResourceAttrPair(tfNode, "variable_group_id", resNode, "id"),
				),
			},
			{
				Config:             hclVariableGroupDataSourceFixture(variableGroupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccVariableGroupDataSource_byID looks a group up by its numeric id, and checks that
// allow_access follows the authorisation (false here) and that is_read_only is read back.
func TestAccVariableGroupDataSource_byID(t *testing.T) {
	variableGroupName := testutils.GenerateResourceName()

	tfNode := "data.betterado_variable_group.vg"
	resNode := "betterado_variable_group.vg"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupDataSourceByIDFixture(variableGroupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", variableGroupName),
					resource.TestCheckResourceAttrPair(tfNode, "id", resNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "variable_group_id", resNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "description", "looked up by id"),
					resource.TestCheckResourceAttr(tfNode, "allow_access", "false"),
					resource.TestCheckResourceAttr(tfNode, "variable.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "variable.0.name", "key1"),
					resource.TestCheckResourceAttr(tfNode, "variable.0.value", "value1"),
					resource.TestCheckResourceAttr(tfNode, "variable.0.is_read_only", "true"),
				),
			},
		},
	})
}

// TestAccVariableGroupDataSource_validation covers the plan-time checks; nothing is read
// because every step fails before the data source is read.
func TestAccVariableGroupDataSource_validation(t *testing.T) {
	const zeroUUID = "00000000-0000-0000-0000-000000000000"
	cfg := func(projectID, body string) string {
		return fmt.Sprintf(`
data "betterado_variable_group" "vg" {
  project_id = %q
%s
}
`, projectID, body)
	}

	cases := []struct {
		name   string
		config string
		expect string
	}{
		{"invalid project_id", cfg("not-a-uuid", `name = "g"`), `"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
		{"blank name", cfg(zeroUUID, `name = "  "`), `must not be empty or blank`},
		{"no lookup key", cfg(zeroUUID, ``), `(?is)(exactly one of|one \(and only one\))`},
		{"both lookup keys", cfg(zeroUUID, "name = \"g\"\n  variable_group_id = 1"), `(?is)(exactly one of|one \(and only one\))`},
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

// TestAccVariableGroupDataSource_KeyVault reads a Key Vault backed group through the data
// source. It needs an Azure subscription, a Key Vault and a service principal, so it runs
// only when the same TEST_* variables as the resource's Key Vault test are set.
func TestAccVariableGroupDataSource_KeyVault(t *testing.T) {
	if os.Getenv("TEST_SERVICE_PRINCIPAL_ID") == "" || os.Getenv("TEST_SERVICE_PRINCIPAL_KEY") == "" ||
		os.Getenv("TEST_ARM_TENANT_ID") == "" || os.Getenv("TEST_ARM_SUBSCRIPTION_ID") == "" ||
		os.Getenv("TEST_ARM_SUBSCRIPTION_NAME") == "" || os.Getenv("TEST_ARM_KV_NAME") == "" {
		t.Skip("Skip test as `TEST_SERVICE_PRINCIPAL_ID` or `TEST_SERVICE_PRINCIPAL_KEY` or `TEST_ARM_TENANT_ID` or `TEST_ARM_SUBSCRIPTION_ID` or `TEST_ARM_SUBSCRIPTION_NAME` or `TEST_ARM_KV_NAME` is not set")
	}

	variableGroupName := testutils.GenerateResourceName()
	tfNode := "data.betterado_variable_group.kv"
	resNode := "betterado_variable_group.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupAzureKeyVaultFixture(variableGroupName) + `
data "betterado_variable_group" "kv" {
  project_id = betterado_variable_group.test.project_id
  name       = betterado_variable_group.test.name
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", variableGroupName),
					resource.TestCheckResourceAttr(tfNode, "type", "AzureKeyVault"),
					resource.TestCheckResourceAttr(tfNode, "variable.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "key_vault.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "key_vault.0.name", os.Getenv("TEST_ARM_KV_NAME")),
					resource.TestCheckResourceAttrPair(tfNode, "key_vault.0.service_endpoint_id", "betterado_serviceendpoint_azurerm.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "key_vault.0.last_refreshed_on"),
					resource.TestCheckResourceAttrPair(tfNode, "id", resNode, "id"),
				),
			},
		},
	})
}

// hclVariableGroupDataSourceFixture creates a VG on the standing fixture project and reads it back via data source.
func hclVariableGroupDataSourceFixture(variableGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_variable_group" "vg" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "A sample variable group."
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
}

data "betterado_variable_group" "vg" {
  project_id = data.betterado_project.fixture.id
  name       = betterado_variable_group.vg.name
}
`, variableGroupName, SharedFixtureProjectName)
}

// hclVariableGroupDataSourceByIDFixture creates a VG (not authorised for all pipelines, one
// read-only variable) and reads it back through the data source by numeric id.
func hclVariableGroupDataSourceByIDFixture(variableGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_variable_group" "vg" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "looked up by id"
  allow_access = false
  variable {
    name         = "key1"
    value        = "value1"
    is_read_only = true
  }
}

data "betterado_variable_group" "vg" {
  project_id        = data.betterado_project.fixture.id
  variable_group_id = tonumber(betterado_variable_group.vg.id)
}
`, variableGroupName, SharedFixtureProjectName)
}
