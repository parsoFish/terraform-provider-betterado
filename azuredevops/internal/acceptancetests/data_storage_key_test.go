//go:build (all || data_storage_key) && !exclude_data_storage_key

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccStorageKeyDatasource resolves the storage key of a user entitlement.
// It adds a user to the organisation, so it runs only for an operator-supplied
// identity.
func TestAccStorageKeyDatasource(t *testing.T) {
	name := os.Getenv("AZDO_TEST_AAD_USER_EMAIL")
	if name == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL not set: it adds a user entitlement to the organisation")
	}
	tfNode := "data.betterado_storage_key.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		PreventPostDestroyRefresh: true,
		Steps: []resource.TestStep{
			{
				Config: hclStorageKeyDataSource(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "storage_key"),
				),
			},
		},
	})
}

// TestAccStorageKeyDatasource_group resolves the storage key of a group the
// test creates, so it adds no user or licence to the organisation. The key is
// compared with what the API answers for the same descriptor.
func TestAccStorageKeyDatasource_group(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tfNode := "data.betterado_storage_key.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclStorageKeyDataSourceGroup(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "descriptor", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "storage_key"),
					resource.TestCheckResourceAttrPair(tfNode, "id", tfNode, "storage_key"),
					storageKeyCheckIsUUID(tfNode),
					storageKeyCheckMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclStorageKeyDataSourceGroup(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// storageKeyCheckIsUUID asserts the storage_key of tfNode is a well-formed UUID.
func storageKeyCheckIsUUID(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		if _, err := uuid.Parse(rs.Primary.Attributes["storage_key"]); err != nil {
			return fmt.Errorf("storage_key %q is not a UUID: %w", rs.Primary.Attributes["storage_key"], err)
		}
		return nil
	}
}

// storageKeyCheckMatchesAPI asks the API for the storage key of the descriptor
// held in tfNode and compares it with the state.
func storageKeyCheckMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the API client: %w", err)
		}
		descriptor := rs.Primary.Attributes["descriptor"]
		key, err := clients.GraphClient.GetStorageKey(context.Background(), graph.GetStorageKeyArgs{
			SubjectDescriptor: converter.String(descriptor),
		})
		if err != nil {
			return fmt.Errorf("getting the storage key of %q: %w", descriptor, err)
		}
		if key == nil || key.Value == nil {
			return fmt.Errorf("the API returned no storage key for %q", descriptor)
		}
		if got, want := rs.Primary.Attributes["storage_key"], key.Value.String(); got != want {
			return fmt.Errorf("storage_key is %q in state, the API says %q", got, want)
		}
		return nil
	}
}

func hclStorageKeyDataSource(name string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "test" {
  principal_name       = "%s"
  account_license_type = "express"
}

data "betterado_storage_key" "test" {
  descriptor = betterado_user_entitlement.test.descriptor
}`, name)
}

func hclStorageKeyDataSourceGroup(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}

data "betterado_storage_key" "test" {
  descriptor = betterado_group.test.descriptor
}`, groupName)
}
