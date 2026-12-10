//go:build (all || data_descriptor) && !exclude_data_descriptor

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const descriptorUserEmailEnv = "AZDO_TEST_AAD_USER_EMAIL"

// TestAccDescriptorDatasource_user needs a real, operator-supplied identity:
// it creates a user entitlement for it, which adds a user to the organisation.
func TestAccDescriptorDatasource_user(t *testing.T) {
	email := os.Getenv(descriptorUserEmailEnv)
	if email == "" {
		t.Skip("Skip test due to " + descriptorUserEmailEnv + " not set")
	}
	tfNode := "data.betterado_descriptor.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{descriptorUserEmailEnv}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDescriptorDataSourceUser(email),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttrPair(tfNode, "id", tfNode, "storage_key"),
				),
			},
			{
				Config:             hclDescriptorDataSourceUser(email),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDescriptorDatasource_project(t *testing.T) {
	tfNode := "data.betterado_descriptor.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDescriptorDataSourceProject(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "storage_key", "data.betterado_project.shared", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "id", tfNode, "storage_key"),
					resource.TestMatchResourceAttr(tfNode, "descriptor", regexp.MustCompile(`^scp\.`)),
					checkDescriptorReadBack(tfNode),
				),
			},
			{
				Config:             hclDescriptorDataSourceProject(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDescriptorDatasource_group(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tfNode := "data.betterado_descriptor.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDescriptorDataSourceGroup(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "storage_key", "betterado_group.test", "group_id"),
					resource.TestCheckResourceAttrPair(tfNode, "descriptor", "betterado_group.test", "descriptor"),
					checkDescriptorReadBack(tfNode),
				),
			},
			{
				Config:             hclDescriptorDataSourceGroup(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDescriptorDatasource_storageKeyMustBeUUID holds graph-047: a storage
// key that is not a UUID fails at plan, before any API call.
func TestAccDescriptorDatasource_storageKeyMustBeUUID(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_descriptor" "test" {
  storage_key = "not-a-uuid"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"storage_key"\s+is\s+not\s+a\s+UUID`),
			},
		},
	})
}

// checkDescriptorReadBack asks the service for the descriptor of the storage key
// and compares it with the data source.
func checkDescriptorReadBack(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		key, err := uuid.Parse(res.Primary.Attributes["storage_key"])
		if err != nil {
			return fmt.Errorf("storage_key of %s: %w", tfNode, err)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		got, err := clients.GraphClient.GetDescriptor(context.Background(), graph.GetDescriptorArgs{StorageKey: &key})
		if err != nil {
			return fmt.Errorf("reading the descriptor of %s: %w", key, err)
		}
		if got == nil || got.Value == nil || *got.Value != res.Primary.Attributes["descriptor"] {
			return fmt.Errorf("descriptor in state %q does not match the service", res.Primary.Attributes["descriptor"])
		}
		url := fmt.Sprintf("%s/_apis/graph/descriptors/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), key)
		_ = testutils.CaptureLiveEvidence("acceptance-data-descriptor", url, got)
		return nil
	}
}

func hclDescriptorDataSourceUser(email string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "test" {
  principal_name       = %q
  account_license_type = "stakeholder"
}

data "betterado_descriptor" "test" {
  storage_key = betterado_user_entitlement.test.id
}
`, email)
}

func hclDescriptorDataSourceProject() string {
	return hclGroupSharedProject() + `
data "betterado_descriptor" "test" {
  storage_key = data.betterado_project.shared.id
}
`
}

func hclDescriptorDataSourceGroup(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}

data "betterado_descriptor" "test" {
  storage_key = betterado_group.test.group_id
}
`, groupName)
}
