//go:build (all || resource_test_configuration) && !exclude_resource_test_configuration

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const testConfigurationAccTfNode = "betterado_test_configuration.test"

var testConfigurationBlankNameError = regexp.MustCompile(`must not be empty or blank`)

// testConfigurationLive is the part of a configuration the tests assert on.
type testConfigurationLive struct {
	name, description, state string
	isDefault                bool
	values                   map[string]string
}

func (c testConfigurationLive) String() string {
	return fmt.Sprintf("name=%q description=%q state=%q is_default=%v values=%v", c.name, c.description, c.state, c.isDefault, c.values)
}

// testConfigurationFetch reads the configuration behind a resource node straight from the API.
func testConfigurationFetch(s *terraform.State, tfNode string) (*testplan.TestConfiguration, string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	id, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return nil, "", fmt.Errorf("test configuration ID %q cannot be parsed: %w", res.Primary.ID, err)
	}
	projectID := res.Primary.Attributes["project_id"]
	clients, err := getDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("build ADO client: %w", err)
	}
	cfg, err := clients.TestPlanClient.GetTestConfigurationById(context.Background(), testplan.GetTestConfigurationByIdArgs{
		Project:             &projectID,
		TestConfigurationId: &id,
	})
	if err != nil {
		return nil, "", fmt.Errorf("GetTestConfigurationById(%d): %w", id, err)
	}
	if cfg == nil {
		return nil, "", fmt.Errorf("GetTestConfigurationById(%d) returned nil", id)
	}
	return cfg, projectID, nil
}

func testConfigurationLiveFrom(cfg *testplan.TestConfiguration) testConfigurationLive {
	live := testConfigurationLive{values: map[string]string{}}
	if cfg.Name != nil {
		live.name = *cfg.Name
	}
	if cfg.Description != nil {
		live.description = *cfg.Description
	}
	if cfg.State != nil {
		live.state = string(*cfg.State)
	}
	live.isDefault = cfg.IsDefault != nil && *cfg.IsDefault
	if cfg.Values != nil {
		for _, p := range *cfg.Values {
			if p.Name != nil && p.Value != nil {
				live.values[*p.Name] = *p.Value
			}
		}
	}
	return live
}

// testConfigurationCheckLive polls the API (the service is eventually consistent
// after a write) until the configuration equals want, and captures evidence once.
func testConfigurationCheckLive(tfNode string, want testConfigurationLive) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var last string
		deadline := time.Now().Add(45 * time.Second)
		for {
			cfg, projectID, err := testConfigurationFetch(s, tfNode)
			if err != nil {
				return err
			}
			got := testConfigurationLiveFrom(cfg)
			if got.String() == want.String() {
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				url := fmt.Sprintf("%s/%s/_apis/testplan/configurations/%d?api-version=7.1", orgURL, projectID, *cfg.Id)
				_ = testutils.CaptureLiveEvidence("acceptance-resource-test-configuration", url, cfg)
				return nil
			}
			last = got.String()
			if !time.Now().Before(deadline) {
				return fmt.Errorf("test configuration never reached %s; last read %s", want, last)
			}
			time.Sleep(3 * time.Second)
		}
	}
}

func testConfigurationCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("testConfigurationCheckDestroyed: failed to build ADO client: %w", err)
	}
	for addr, res := range s.RootModule().Resources {
		// Data sources of the same type are in state too, but own nothing to destroy.
		if res.Type != "betterado_test_configuration" || strings.HasPrefix(addr, "data.") {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("test configuration ID %q cannot be parsed: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			cfg, err := clients.TestPlanClient.GetTestConfigurationById(context.Background(), testplan.GetTestConfigurationByIdArgs{
				Project:             &projectID,
				TestConfigurationId: &id,
			})
			if err != nil {
				if strings.Contains(err.Error(), "404") || strings.Contains(strings.ToLower(err.Error()), "not found") {
					return nil
				}
				return fmt.Errorf("error reading test configuration %d after destroy: %w", id, err)
			}
			if cfg != nil {
				return fmt.Errorf("test configuration %d still exists after destroy", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func testConfigurationImportID(s *terraform.State) (string, error) {
	res, ok := s.RootModule().Resources[testConfigurationAccTfNode]
	if !ok {
		return "", fmt.Errorf("resource %s not found in state", testConfigurationAccTfNode)
	}
	return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
}

// TestAccTestConfiguration_complete exercises every writable attribute with a
// non-default value, an in-place update of all of them, and import.
func TestAccTestConfiguration_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := name + "-renamed"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testConfigurationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestConfigurationComplete(name, "first description", "inactive", `{ "Browser" = "Safari" }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "name", name),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "description", "first description"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "state", "inactive"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "is_default", "false"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "values.%", "1"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "values.Browser", "Safari"),
					testConfigurationCheckLive(testConfigurationAccTfNode, testConfigurationLive{
						name: name, description: "first description", state: "inactive",
						values: map[string]string{"Browser": "Safari"},
					}),
				),
			},
			{
				Config:             hclTestConfigurationComplete(name, "first description", "inactive", `{ "Browser" = "Safari" }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTestConfigurationComplete(renamed, "second description", "active", `{ "Browser" = "Chrome", "Operating System" = "Windows 8" }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "name", renamed),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "description", "second description"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "state", "active"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "values.%", "2"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "values.Browser", "Chrome"),
					resource.TestCheckResourceAttr(testConfigurationAccTfNode, "values.Operating System", "Windows 8"),
					testConfigurationCheckLive(testConfigurationAccTfNode, testConfigurationLive{
						name: renamed, description: "second description", state: "active",
						values: map[string]string{"Browser": "Chrome", "Operating System": "Windows 8"},
					}),
				),
			},
			{
				Config:             hclTestConfigurationComplete(renamed, "second description", "active", `{ "Browser" = "Chrome", "Operating System" = "Windows 8" }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      testConfigurationAccTfNode,
				ImportState:       true,
				ImportStateIdFunc: testConfigurationImportID,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccTestConfiguration_rejectsBlankName pins the plan-time name validator.
func TestAccTestConfiguration_rejectsBlankName(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclTestConfigurationComplete("   ", "d", "active", `{}`),
				PlanOnly:    true,
				ExpectError: testConfigurationBlankNameError,
			},
		},
	})
}

func hclTestConfigurationComplete(name, description, state, values string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_test_configuration" "test" {
  project_id  = data.betterado_project.test.id
  name        = %[2]q
  description = %[3]q
  state       = %[4]q
  values      = %[5]s
}
`, SharedFixtureProjectName, name, description, state, values)
}
