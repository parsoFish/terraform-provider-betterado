//go:build (all || resource_test_extension_field) && !exclude_resource_test_extension_field

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestExtensionField_basic creates a custom test field definition in the shared fixture
// project, asserts it by read-back from the test results service, replaces it with a different
// definition (the service has no update route), imports it and checks the destroy.
func TestAccTestExtensionField_basic(t *testing.T) {
	name := testExtensionFieldName()
	renamed := testExtensionFieldName()
	node := "betterado_test_extension_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testExtensionFieldCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestExtensionField(name, "int", "testRun"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", name),
					resource.TestCheckResourceAttr(node, "type", "int"),
					resource.TestCheckResourceAttr(node, "scope", "testRun"),
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					testExtensionFieldCheckListed(node, name, test.CustomTestFieldTypeValues.Int, test.CustomTestFieldScopeValues.TestRun),
				),
			},
			{Config: hclTestExtensionField(name, "int", "testRun"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclTestExtensionField(renamed, "string", "testResult"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", renamed),
					resource.TestCheckResourceAttr(node, "type", "string"),
					resource.TestCheckResourceAttr(node, "scope", "testResult"),
					testExtensionFieldCheckListed(node, renamed, test.CustomTestFieldTypeValues.String, test.CustomTestFieldScopeValues.TestResult),
				),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
			},
		},
	})
}

// testExtensionFieldName turns a generated fixture name into a letters-only field name, which
// is all the service accepts: digits become the letters a-j and hyphens are dropped, so the
// name still carries the run's tag (p256 -> pcfg).
func testExtensionFieldName() string {
	var b strings.Builder
	for _, r := range testutils.GenerateResourceName() {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune('a' + (r - '0'))
		case r == '-':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hclTestExtensionField(name, fieldType, scope string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[4]q
}

resource "betterado_test_extension_field" "test" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
  type       = %[2]q
  scope      = %[3]q
}
`, name, fieldType, scope, SharedFixtureProjectName)
}

// testExtensionFieldCheckListed asserts, straight from the service, that the project lists the
// definition of the resource with the wanted name, type and scope, and captures the GET as evidence.
func testExtensionFieldCheckListed(node, wantName string, wantType test.CustomTestFieldType, wantScope test.CustomTestFieldScope) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("field id %q is not a number: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the direct client: %w", err)
		}
		list, err := clients.TestExtensionFieldsClient.List(context.Background(), projectID, test.CustomTestFieldScopeValues.All)
		if err != nil {
			return fmt.Errorf("listing test extension fields: %w", err)
		}
		for _, def := range list {
			if def.FieldId == nil || *def.FieldId != id {
				continue
			}
			if def.FieldName == nil || *def.FieldName != wantName {
				return fmt.Errorf("field %d is named %v, want %q", id, def.FieldName, wantName)
			}
			if def.FieldType == nil || *def.FieldType != wantType {
				return fmt.Errorf("field %d has type %v, want %q", id, def.FieldType, wantType)
			}
			if def.Scope == nil || *def.Scope != wantScope {
				return fmt.Errorf("field %d has scope %v, want %q", id, def.Scope, wantScope)
			}
			org := dataTest08OrgURL()
			org = org[strings.LastIndex(org, "/")+1:]
			url := fmt.Sprintf("https://vstmr.dev.azure.com/%s/%s/_apis/testresults/extensionfields?scopeFilter=all&api-version=7.1-preview.1", org, projectID)
			_ = testutils.CaptureLiveEvidence("acceptance-resource-test-extension-field", url, list)
			return nil
		}
		return fmt.Errorf("test extension field %d is not listed for project %s", id, projectID)
	}
}

func testExtensionFieldCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the direct client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_test_extension_field" {
			continue
		}
		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("field id %q is not a number: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			list, err := clients.TestExtensionFieldsClient.List(context.Background(), projectID, test.CustomTestFieldScopeValues.All)
			if err != nil {
				return fmt.Errorf("listing test extension fields after destroy: %w", err)
			}
			for _, def := range list {
				if def.FieldId != nil && *def.FieldId == id {
					return fmt.Errorf("test extension field %d still exists after destroy", id)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
