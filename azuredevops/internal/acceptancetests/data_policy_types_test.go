//go:build (all || data_policy_types) && !exclude_data_policy_types

package acceptancetests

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
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// The built-in "Minimum number of reviewers" and "File size restriction"
// policy types: their IDs are fixed across organisations.
const (
	policyTypeAccMinReviewersID   = "fa4e907d-c16b-4a4c-9dfa-4906e5d171dd"
	policyTypeAccMinReviewersName = "Minimum number of reviewers"
	policyTypeAccFileSizeName     = "File size restriction"
)

const policyTypeAccProject = `
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}
`

func policyTypeAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// policyTypeAccListEntry returns the index of the list element of a data
// source whose <listAttr>.<n>.<keyAttr> equals value, or -1.
func policyTypeAccListEntry(s *terraform.State, node, listAttr, keyAttr, value string) (int, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return -1, fmt.Errorf("%s not found in state", node)
	}
	count, err := strconv.Atoi(res.Primary.Attributes[listAttr+".#"])
	if err != nil {
		return -1, fmt.Errorf("%s.%s.# is not a number: %w", node, listAttr, err)
	}
	for i := 0; i < count; i++ {
		if res.Primary.Attributes[fmt.Sprintf("%s.%d.%s", listAttr, i, keyAttr)] == value {
			return i, nil
		}
	}
	return -1, nil
}

func policyTypeAccCheckEntry(node, listAttr, keyAttr, value string, attrs map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		i, err := policyTypeAccListEntry(s, node, listAttr, keyAttr, value)
		if err != nil {
			return err
		}
		if i < 0 {
			return fmt.Errorf("%s.%s has no element with %s = %q", node, listAttr, keyAttr, value)
		}
		got := s.RootModule().Resources[node].Primary.Attributes
		for k, want := range attrs {
			if v := got[fmt.Sprintf("%s.%d.%s", listAttr, i, k)]; v != want {
				return fmt.Errorf("%s.%s.%d.%s = %q, want %q", node, listAttr, i, k, v, want)
			}
		}
		return nil
	}
}

func policyTypeAccCheckNoEntry(node, listAttr, keyAttr, value string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		i, err := policyTypeAccListEntry(s, node, listAttr, keyAttr, value)
		if err != nil {
			return err
		}
		if i >= 0 {
			return fmt.Errorf("%s.%s unexpectedly has an element with %s = %q", node, listAttr, keyAttr, value)
		}
		return nil
	}
}

func policyTypeAccCaptureTypes(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := policyTypeAccClient()
		if err != nil {
			return nil // evidence is best-effort
		}
		got, err := clients.PolicyClient.GetPolicyTypes(context.Background(), policy.GetPolicyTypesArgs{Project: &projectID})
		if err != nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/policy/types?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-policy_types", url, got)
		return nil
	}
}

func policyTypeAccCaptureConfigurations(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := policyTypeAccClient()
		if err != nil {
			return nil // evidence is best-effort
		}
		got, err := clients.PolicyClient.GetPolicyConfigurations(context.Background(), policy.GetPolicyConfigurationsArgs{Project: &projectID})
		if err != nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/policy/configurations?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-policy_configurations", url, got)
		return nil
	}
}

func TestAccPolicyTypesDataSource_basic(t *testing.T) {
	const tfNode = "data.betterado_policy_types.test"
	config := policyTypeAccProject + `
data "betterado_policy_types" "test" {
  project_id = data.betterado_project.project.id
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.project", "id"),
					resource.TestMatchResourceAttr(tfNode, "policy_types.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					policyTypeAccCheckEntry(tfNode, "policy_types", "id", policyTypeAccMinReviewersID, map[string]string{
						"display_name": policyTypeAccMinReviewersName,
					}),
					policyTypeAccCaptureTypes(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccPolicyTypeDataSource_basic(t *testing.T) {
	const tfNode = "data.betterado_policy_type.test"
	config := policyTypeAccProject + fmt.Sprintf(`
data "betterado_policy_type" "test" {
  project_id = data.betterado_project.project.id
  id         = %q
}
`, policyTypeAccMinReviewersID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", policyTypeAccMinReviewersID),
					resource.TestCheckResourceAttr(tfNode, "display_name", policyTypeAccMinReviewersName),
					resource.TestCheckResourceAttrSet(tfNode, "description"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: policyTypeAccProject + `
data "betterado_policy_type" "test" {
  project_id = data.betterado_project.project.id
  id         = "00000000-0000-0000-0000-000000000000"
}
`,
				ExpectError: regexp.MustCompile(`(?i)policy type`),
			},
		},
	})
}

// TestAccPolicyTypeDataSource_byNameFromTheList resolves a type by display name
// from betterado_policy_types and feeds its ID to betterado_policy_type.
func TestAccPolicyTypeDataSource_byNameFromTheList(t *testing.T) {
	const tfNode = "data.betterado_policy_type.test"
	config := policyTypeAccProject + fmt.Sprintf(`
data "betterado_policy_types" "all" {
  project_id = data.betterado_project.project.id
}

data "betterado_policy_type" "test" {
  project_id = data.betterado_project.project.id
  id         = one([for t in data.betterado_policy_types.all.policy_types : t.id if t.display_name == %q])
}
`, policyTypeAccMinReviewersName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", policyTypeAccMinReviewersID),
					resource.TestCheckResourceAttr(tfNode, "display_name", policyTypeAccMinReviewersName),
				),
			},
		},
	})
}

func policyTypeAccConfigurationsHCL(repoName, filterTypeName string) string {
	return policyTypeAccProject + fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_repository_policy_max_file_size" "test" {
  project_id     = data.betterado_project.project.id
  enabled        = true
  blocking       = false
  max_file_size  = 1
  repository_ids = [betterado_git_repository.test.id]
}

data "betterado_policy_types" "all" {
  project_id = data.betterado_project.project.id
}

data "betterado_policy_configurations" "test" {
  project_id     = data.betterado_project.project.id
  policy_type_id = one([for t in data.betterado_policy_types.all.policy_types : t.id if t.display_name == %[2]q])
  depends_on     = [betterado_repository_policy_max_file_size.test]
}
`, repoName, filterTypeName)
}

// TestAccPolicyConfigurationsDataSource_basic lists the configurations of one
// type, which holds a configuration this test created.
func TestAccPolicyConfigurationsDataSource_basic(t *testing.T) {
	const tfNode = "data.betterado_policy_configurations.test"
	const policyNode = "betterado_repository_policy_max_file_size.test"
	repoName := testutils.GenerateResourceName()
	config := policyTypeAccConfigurationsHCL(repoName, policyTypeAccFileSizeName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             policyTypeAccCheckConfigurationsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					func(s *terraform.State) error {
						id := s.RootModule().Resources[policyNode].Primary.ID
						return policyTypeAccCheckEntry(tfNode, "configurations", "id", id, map[string]string{
							"policy_type_name":      policyTypeAccFileSizeName,
							"enabled":               "true",
							"blocking":              "false",
							"is_enterprise_managed": "false",
						})(s)
					},
					func(s *terraform.State) error {
						id := s.RootModule().Resources[policyNode].Primary.ID
						i, err := policyTypeAccListEntry(s, tfNode, "configurations", "id", id)
						if err != nil || i < 0 {
							return fmt.Errorf("the created configuration %s is not listed (%v)", id, err)
						}
						attrs := s.RootModule().Resources[tfNode].Primary.Attributes
						settings := attrs[fmt.Sprintf("configurations.%d.settings_json", i)]
						if !strings.Contains(settings, `"maximumGitBlobSizeInBytes":1048576`) {
							return fmt.Errorf("settings_json = %s, want maximumGitBlobSizeInBytes 1048576", settings)
						}
						for _, k := range []string{"policy_type_id", "revision", "created_by", "created_date"} {
							if attrs[fmt.Sprintf("configurations.%d.%s", i, k)] == "" {
								return fmt.Errorf("configurations.%d.%s is empty", i, k)
							}
						}
						return nil
					},
					policyTypeAccCaptureConfigurations(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// The type filter: another type does not list the configuration.
			{
				Config: policyTypeAccConfigurationsHCL(repoName, policyTypeAccMinReviewersName),
				Check: func(s *terraform.State) error {
					id := s.RootModule().Resources[policyNode].Primary.ID
					return policyTypeAccCheckNoEntry(tfNode, "configurations", "id", id)(s)
				},
			},
		},
	})
}

func policyTypeAccCheckConfigurationsDestroyed(s *terraform.State) error {
	clients, err := policyTypeAccClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_repository_policy_max_file_size" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("policy configuration id %q is not a number: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
				Project: &projectID, ConfigurationId: &id,
			})
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if cfg != nil && cfg.IsDeleted != nil && *cfg.IsDeleted {
				return nil
			}
			return fmt.Errorf("policy configuration %d still exists", id)
		}); err != nil {
			return err
		}
	}
	return nil
}
