//go:build (all || resource_test_settings) && !exclude_resource_test_settings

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

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// testSettingsAccContent is the content of a .testsettings file for a local test run.
func testSettingsAccContent(name, description string) string {
	return fmt.Sprintf(`<TestSettings xmlns="http://microsoft.com/schemas/VisualStudio/TeamTest/2010" name=%q id="0c8dfb62-36ce-4137-b91a-4355cc65d353">`+
		`<Description>%s</Description><Execution><TestTypeSpecific /><AgentRule name="Local"><SelectionCriteria>`+
		`<AgentProperty name="__Test Environment" value="__Placeholder_TestEnvironmentName" />`+
		`<AgentProperty name="__Machine Role" value="Local" /></SelectionCriteria></AgentRule></Execution></TestSettings>`, name, description)
}

// TestAccTestSettings_basic creates test settings in the shared fixture project with
// non-default values, checks them against the API, imports them, replaces them by
// changing the description (the service cannot update test settings) and checks that
// destroying removes them. The settings are public: the service refuses to delete a
// private one ("cannot be deleted because it is in use"), and a test must destroy what
// it creates.
func TestAccTestSettings_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_test_settings.test"
	dsNode := "data.betterado_test_settings.test"
	var firstID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testSettingsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSettings(name, "first description", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "first description"),
					resource.TestCheckResourceAttr(tfNode, "is_public", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrPair(dsNode, "id", tfNode, "id"),
					resource.TestCheckResourceAttrPair(dsNode, "name", tfNode, "name"),
					resource.TestCheckResourceAttrPair(dsNode, "test_settings_content", tfNode, "test_settings_content"),
					resource.TestCheckResourceAttrPair(dsNode, "is_public", tfNode, "is_public"),
					testSettingsAccCheckLive(tfNode, name, "first description", true),
					func(s *terraform.State) error {
						firstID = s.RootModule().Resources[tfNode].Primary.ID
						return nil
					},
				),
			},
			{Config: hclTestSettings(name, "first description", true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"area_path"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res := s.RootModule().Resources[tfNode]
					if res == nil {
						return "", fmt.Errorf("resource %s not found in state", tfNode)
					}
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
				},
			},
			{
				Config: hclTestSettings(name, "second description", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "second description"),
					resource.TestCheckResourceAttr(tfNode, "is_public", "true"),
					testSettingsAccCheckLive(tfNode, name, "second description", true),
					func(s *terraform.State) error {
						if id := s.RootModule().Resources[tfNode].Primary.ID; id == firstID {
							return fmt.Errorf("changing the description kept test settings %s: the service cannot update them, so the resource must be replaced", id)
						}
						return nil
					},
				),
			},
			{Config: hclTestSettings(name, "second description", true), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccDataTestSettings_default reads the default "Local Test Run" test settings
// every project holds.
func TestAccDataTestSettings_default(t *testing.T) {
	dsNode := "data.betterado_test_settings.default"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestSettingsDefault(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsNode, "id", "213"),
					resource.TestCheckResourceAttr(dsNode, "name", "Local Test Run"),
					resource.TestCheckResourceAttrSet(dsNode, "test_settings_content"),
					resource.TestCheckResourceAttrSet(dsNode, "machine_roles"),
					resource.TestCheckResourceAttrSet(dsNode, "is_public"),
					resource.TestCheckResourceAttrSet(dsNode, "description"),
				),
			},
			{Config: hclDataTestSettingsDefault(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// testSettingsAccCheckLive reads the test settings straight from the API.
func testSettingsAccCheckLive(tfNode, name, description string, isPublic bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("test settings id %q: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		got, err := clients.TestSettingsClient.GetTestSettingsByID(context.Background(), projectID, id)
		if err != nil {
			return fmt.Errorf("reading test settings %d: %w", id, err)
		}
		if got.TestSettingsName == nil || *got.TestSettingsName != name {
			return fmt.Errorf("the service holds name %v, want %s", got.TestSettingsName, name)
		}
		if got.Description == nil || *got.Description != description {
			return fmt.Errorf("the service holds description %v, want %s", got.Description, description)
		}
		if (got.IsPublic != nil && *got.IsPublic) != isPublic {
			return fmt.Errorf("the service holds is_public %v, want %v", got.IsPublic, isPublic)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/TestSettings/%d?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-test-settings", url, got)
		return nil
	}
}

func testSettingsAccCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("testSettingsAccCheckDestroyed: building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_test_settings" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("test settings id %q: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			got, err := clients.TestSettingsClient.GetTestSettingsByID(context.Background(), projectID, id)
			if err != nil {
				if strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "not found") {
					return nil
				}
				return fmt.Errorf("reading test settings %d after destroy: %w", id, err)
			}
			if got != nil {
				return fmt.Errorf("test settings %d still exist after destroy", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func hclTestSettings(name, description string, isPublic bool) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[5]q
}

resource "betterado_test_settings" "test" {
  project_id            = data.betterado_project.project.id
  name                  = %[1]q
  description           = %[2]q
  is_public             = %[3]t
  test_settings_content = %[4]q
}

data "betterado_test_settings" "test" {
  project_id       = data.betterado_project.project.id
  test_settings_id = betterado_test_settings.test.id
}
`, name, description, isPublic, testSettingsAccContent(name, description), SharedFixtureProjectName)
}

func hclDataTestSettingsDefault() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_settings" "default" {
  project_id       = data.betterado_project.project.id
  test_settings_id = "213"
}
`, SharedFixtureProjectName)
}
