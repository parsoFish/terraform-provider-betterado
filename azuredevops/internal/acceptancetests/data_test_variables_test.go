//go:build (all || data_test_variables) && !exclude_data_test_variables

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestVariables_basic creates a test variable with a description and values,
// reads the project's variables through the data source, finds the new variable in the list
// with its values, changes the variable and sees the change in the list.
func TestAccDataTestVariables_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "data.betterado_test_variables.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testVariablesAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestVariablesData(name, `["value-a", "value-b"]`, "first description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "variables.#"),
					testVariablesAccCheckListed(node, name, "first description", []string{"value-a", "value-b"}),
					testVariablesAccCheckLive(node, name),
				),
			},
			{
				Config:             hclTestVariablesData(name, `["value-a", "value-b"]`, "first description"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTestVariablesData(name, `["value-c"]`, "second description"),
				Check: resource.ComposeTestCheckFunc(
					testVariablesAccCheckListed(node, name, "second description", []string{"value-c"}),
				),
			},
			{
				Config:             hclTestVariablesData(name, `["value-c"]`, "second description"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclTestVariablesData(name, values, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_test_variable" "test" {
  project_id     = data.betterado_project.project.id
  name           = %[2]q
  description    = %[4]q
  allowed_values = %[3]s
}

data "betterado_test_variables" "test" {
  project_id = data.betterado_project.project.id
  depends_on = [betterado_test_variable.test]
}
`, SharedFixtureProjectName, name, values, description)
}

// testVariablesAccFind returns the index of the variable called name in the data source
// attributes, or -1.
func testVariablesAccFind(attrs map[string]string, name string) int {
	count, err := strconv.Atoi(attrs["variables.#"])
	if err != nil {
		return -1
	}
	for i := 0; i < count; i++ {
		if attrs[fmt.Sprintf("variables.%d.name", i)] == name {
			return i
		}
	}
	return -1
}

func testVariablesAccCheckListed(node, name, description string, values []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := rs.Primary.Attributes
		i := testVariablesAccFind(attrs, name)
		if i < 0 {
			return fmt.Errorf("variable %q is not in the list (variables.#=%s)", name, attrs["variables.#"])
		}
		prefix := fmt.Sprintf("variables.%d.", i)
		if attrs[prefix+"description"] != description {
			return fmt.Errorf("description = %q, want %q", attrs[prefix+"description"], description)
		}
		if got := attrs[prefix+"allowed_values.#"]; got != strconv.Itoa(len(values)) {
			return fmt.Errorf("allowed_values.# = %s, want %d", got, len(values))
		}
		for j, v := range values {
			if got := attrs[fmt.Sprintf("%sallowed_values.%d", prefix, j)]; got != v {
				return fmt.Errorf("allowed_values.%d = %q, want %q", j, got, v)
			}
		}
		if attrs[prefix+"id"] == "" {
			return fmt.Errorf("variable %q has no id", name)
		}
		return nil
	}
}

// testVariablesAccCheckLive compares the list with the API's own list.
func testVariablesAccCheckLive(node, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		projectID := rs.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		res, err := clients.TestPlanClient.GetTestVariables(context.Background(), testplan.GetTestVariablesArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("GetTestVariables: %w", err)
		}
		var found bool
		for _, v := range res.Value {
			if v.Name != nil && *v.Name == name {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("the API does not list variable %q", name)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/testplan/Variables?api-version=7.1-preview.1", orgURL, projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-variables", url, res)
		return nil
	}
}

func testVariablesAccCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_test_variable" {
			continue
		}
		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("test variable id %q: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			v, err := clients.TestPlanClient.GetTestVariableById(context.Background(), testplan.GetTestVariableByIdArgs{Project: &projectID, TestVariableId: &id})
			if err != nil {
				if strings.Contains(err.Error(), "404") || strings.Contains(strings.ToLower(err.Error()), "not found") {
					return nil
				}
				return fmt.Errorf("reading test variable %d after destroy: %w", id, err)
			}
			if v != nil {
				return fmt.Errorf("test variable %d still exists after destroy", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
