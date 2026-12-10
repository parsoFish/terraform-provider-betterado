//go:build (all || resource_project_properties) && !exclude_resource_project_properties

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	projectPropertiesNode = "betterado_project_properties.test"
	// projectPropertiesSeedName is a property the project holds before the
	// resource adopts it; destroy must put its value back.
	projectPropertiesSeedName  = "betterado.seed"
	projectPropertiesSeedValue = "original"
)

// projectPropertiesSeed gives the project a property the test's resource will
// manage, and removes it when the test ends.
func projectPropertiesSeed(t *testing.T, projectID string) {
	t.Helper()
	id, err := uuid.Parse(projectID)
	if err != nil {
		t.Fatalf("parsing the project id: %v", err)
	}
	clients, err := buildTestClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	patch := func(op webapi.Operation, value interface{}) error {
		ops := []webapi.JsonPatchOperation{{Op: &op, Path: converter.String("/" + projectPropertiesSeedName), Value: value}}
		return clients.CoreClient.SetProjectProperties(context.Background(), core.SetProjectPropertiesArgs{ProjectId: &id, PatchDocument: &ops})
	}
	if err := patch(webapi.OperationValues.Add, projectPropertiesSeedValue); err != nil {
		t.Fatalf("seeding the property: %v", err)
	}
	t.Cleanup(func() {
		if err := patch(webapi.OperationValues.Remove, nil); err != nil && !utils.ResponseWasNotFound(err) {
			t.Errorf("removing the seeded property: %v", err)
		}
	})
}

// TestAccProjectProperties_basic sets, changes, adds and removes custom
// properties of the fixture project (a project of its own would count against
// the organisation's project cap). Only this test writes custom properties
// there, and it removes them again on destroy.
func TestAccProjectProperties_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	projectPropertiesSeed(t, projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectPropertiesGone,
		Steps: []resource.TestStep{
			{
				Config: hclProjectProperties(projectID, map[string]string{"betterado.owner": "team-a", "betterado.cost-center": "cc-42", projectPropertiesSeedName: "managed"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(projectPropertiesNode, "id", projectID),
					resource.TestCheckResourceAttr(projectPropertiesNode, "properties.%", "3"),
					resource.TestCheckResourceAttr(projectPropertiesNode, "properties.betterado.owner", "team-a"),
					resource.TestCheckResourceAttr(projectPropertiesNode, "properties.betterado.cost-center", "cc-42"),
					checkProjectPropertiesLive(map[string]string{"betterado.owner": "team-a", "betterado.cost-center": "cc-42", projectPropertiesSeedName: "managed"}, nil),
					captureProjectPropertiesEvidence(projectPropertiesNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclProjectProperties(projectID, map[string]string{"betterado.owner": "team-a", "betterado.cost-center": "cc-42", projectPropertiesSeedName: "managed"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: change one value, drop one, add one.
			{
				Config: hclProjectProperties(projectID, map[string]string{"betterado.owner": "team-b", "betterado.tier": "gold", projectPropertiesSeedName: "managed-again"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(projectPropertiesNode, "properties.%", "3"),
					resource.TestCheckResourceAttr(projectPropertiesNode, "properties.betterado.owner", "team-b"),
					resource.TestCheckResourceAttr(projectPropertiesNode, "properties.betterado.tier", "gold"),
					checkProjectPropertiesLive(
						map[string]string{"betterado.owner": "team-b", "betterado.tier": "gold", projectPropertiesSeedName: "managed-again"},
						[]string{"betterado.cost-center"},
					),
				),
			},
			{
				Config:             hclProjectProperties(projectID, map[string]string{"betterado.owner": "team-b", "betterado.tier": "gold", projectPropertiesSeedName: "managed-again"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by project id adopts every manageable property.
			{
				ResourceName:      projectPropertiesNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// checkProjectPropertiesLive reads the properties of the test project from the
// API and asserts the wanted ones are set and the absent ones are not.
func checkProjectPropertiesLive(want map[string]string, absent []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[projectPropertiesNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", projectPropertiesNode)
		}
		props, err := readProjectPropertiesLive(rs.Primary.ID)
		if err != nil {
			return err
		}
		for name, value := range want {
			got, found := props[name]
			if !found || got != value {
				return fmt.Errorf("live property %q = %q (present: %t), want %q", name, got, found, value)
			}
		}
		for _, name := range absent {
			if _, found := props[name]; found {
				return fmt.Errorf("live property %q should have been removed", name)
			}
		}
		return nil
	}
}

func readProjectPropertiesLive(projectID string) (map[string]string, error) {
	id, err := uuid.Parse(projectID)
	if err != nil {
		return nil, err
	}
	clients, err := buildTestClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	props, err := clients.CoreClient.GetProjectProperties(context.Background(), core.GetProjectPropertiesArgs{ProjectId: &id})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if props != nil {
		for _, p := range *props {
			if p.Name == nil {
				continue
			}
			if value, ok := p.Value.(string); ok {
				out[*p.Name] = value
			}
		}
	}
	return out, nil
}

// checkProjectPropertiesGone asserts through the API that the custom properties
// of every betterado_project_properties are gone (or their project is).
func checkProjectPropertiesGone(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_project_properties" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			props, err := readProjectPropertiesLive(rs.Primary.ID)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if got := props[projectPropertiesSeedName]; got != projectPropertiesSeedValue {
				return fmt.Errorf("project %s property %q is %q after destroy, want the recorded %q", rs.Primary.ID, projectPropertiesSeedName, got, projectPropertiesSeedValue)
			}
			for name := range props {
				if strings.HasPrefix(name, "betterado.") && name != projectPropertiesSeedName {
					return fmt.Errorf("project %s still has the property %q", rs.Primary.ID, name)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// captureProjectPropertiesEvidence captures the live properties of the project.
// Best-effort: never fails the test check.
func captureProjectPropertiesEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		if orgURL == "" {
			return nil
		}
		props, err := readProjectPropertiesLive(rs.Primary.ID)
		if err != nil {
			return nil
		}
		apiURL := fmt.Sprintf("%s/_apis/projects/%s/properties?api-version=7.1-preview.1", orgURL, rs.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-betterado_project_properties", apiURL, props)
		return nil
	}
}

func hclProjectProperties(projectID string, props map[string]string) string {
	var b strings.Builder
	b.WriteString("{\n")
	for _, k := range sortedPropertyNames(props) {
		fmt.Fprintf(&b, "    %q = %q\n", k, props[k])
	}
	b.WriteString("  }")
	return fmt.Sprintf(`
resource "betterado_project_properties" "test" {
  project_id = %q
  properties = %s
}
`, projectID, b.String())
}

func sortedPropertyNames(m map[string]string) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
