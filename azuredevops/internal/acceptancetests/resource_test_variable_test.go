//go:build (all || resource_test_variable) && !exclude_resource_test_variable

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestVariable_complete creates a variable with its values in an order the
// service does not keep (it stores them as a set and returns them sorted), checks
// the read-back, updates name, description and values, and imports it.
func TestAccTestVariable_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := name + "-renamed"
	tfNode := "betterado_test_variable.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testVariableAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestVariableComplete(name, "first description", `["zeta", "alpha", "Mid"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "first description"),
					resource.TestCheckResourceAttr(tfNode, "allowed_values.#", "3"),
					// The configured order is kept in state even though the service sorts.
					resource.TestCheckResourceAttr(tfNode, "allowed_values.0", "zeta"),
					resource.TestCheckResourceAttr(tfNode, "allowed_values.1", "alpha"),
					resource.TestCheckResourceAttr(tfNode, "allowed_values.2", "Mid"),
					testVariableAccCheckAPI(tfNode, name, "first description", []string{"zeta", "alpha", "Mid"}),
					captureTestVariableEvidence(tfNode),
				),
			},
			{
				Config:             hclTestVariableComplete(name, "first description", `["zeta", "alpha", "Mid"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTestVariableComplete(renamed, "second description", `["alpha", "beta", "Charlie", "delta"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "description", "second description"),
					resource.TestCheckResourceAttr(tfNode, "allowed_values.#", "4"),
					resource.TestCheckResourceAttr(tfNode, "allowed_values.2", "Charlie"),
					testVariableAccCheckAPI(tfNode, renamed, "second description", []string{"alpha", "beta", "Charlie", "delta"}),
				),
			},
			{
				Config:             hclTestVariableComplete(renamed, "second description", `["alpha", "beta", "Charlie", "delta"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tfNode)
					}
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
				},
			},
		},
	})
}

// TestAccTestVariable_validation checks, at plan time, what the service refuses.
func TestAccTestVariable_validation(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclTestVariableComplete("   ", "", `["a"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be empty or blank`),
			},
			{
				Config:      hclTestVariableComplete(name+strings.Repeat("n", 260), "", `["a"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be longer than 256 characters`),
			},
			{
				Config:      hclTestVariableComplete(name, "", `["a", "A"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Duplicate allowed value`),
			},
			{
				Config:      hclTestVariableComplete(name, "", `["`+strings.Repeat("v", 257)+`"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be longer than 256 characters`),
			},
		},
	})
}

func hclTestVariableComplete(name, description, values string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_test_variable" "test" {
  project_id     = data.betterado_project.test.id
  name           = %[2]q
  description    = %[3]q
  allowed_values = %[4]s
}
`, SharedFixtureProjectName, name, description, values)
}

// testVariableAccCheckAPI reads the variable from the service and compares name,
// description and the set of values (the service returns them sorted).
func testVariableAccCheckAPI(tfNode, wantName, wantDescription string, wantValues []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		varID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("test variable ID %q cannot be parsed: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("get direct client: %w", err)
		}
		v, err := clients.TestPlanClient.GetTestVariableById(context.Background(), testplan.GetTestVariableByIdArgs{
			Project:        &projectID,
			TestVariableId: &varID,
		})
		if err != nil {
			return fmt.Errorf("GetTestVariableById(%d): %w", varID, err)
		}
		if v == nil || v.Name == nil {
			return fmt.Errorf("GetTestVariableById(%d) returned no variable", varID)
		}
		if *v.Name != wantName {
			return fmt.Errorf("service has name %q, want %q", *v.Name, wantName)
		}
		gotDescription := ""
		if v.Description != nil {
			gotDescription = *v.Description
		}
		if gotDescription != wantDescription {
			return fmt.Errorf("service has description %q, want %q", gotDescription, wantDescription)
		}
		var got []string
		if v.Values != nil {
			got = append(got, *v.Values...)
		}
		want := append([]string(nil), wantValues...)
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			return fmt.Errorf("service has values %q, want %q", got, want)
		}
		return nil
	}
}

// testVariableAccCheckDestroyed passes once every test variable of the state is
// gone from the service; a deleted variable can still be served for a few seconds.
func testVariableAccCheckDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}
		for key, res := range s.RootModule().Resources {
			// The data source of the same name is in the state too, and is not ours to delete.
			if res.Type != "betterado_test_variable" || strings.HasPrefix(key, "data.") {
				continue
			}
			varID, err := strconv.Atoi(res.Primary.ID)
			if err != nil {
				return fmt.Errorf("test variable ID %q cannot be parsed: %v", res.Primary.ID, err)
			}
			projectID := res.Primary.Attributes["project_id"]
			v, err := clients.TestPlanClient.GetTestVariableById(context.Background(), testplan.GetTestVariableByIdArgs{
				Project:        &projectID,
				TestVariableId: &varID,
			})
			if err != nil {
				if strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "not found") {
					continue
				}
				return fmt.Errorf("error reading test variable %d after destroy: %v", varID, err)
			}
			if v != nil {
				return fmt.Errorf("test variable %d still exists after destroy", varID)
			}
		}
		return nil
	})
}
