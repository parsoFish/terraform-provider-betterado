//go:build (all || data_user) && !exclude_data_user

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccUser_dataSource reads a user the test materialises through an
// entitlement. It adds a real person to the organisation, so it runs only when
// AZDO_TEST_AAD_USER_EMAIL names an operator-supplied identity.
func TestAccUser_dataSource(t *testing.T) {
	userName := os.Getenv("AZDO_TEST_AAD_USER_EMAIL")
	if userName == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL not set")
	}
	tfNode := "data.betterado_user.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_TEST_AAD_USER_EMAIL"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUserBasic(userName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "subject_kind"),
					resource.TestCheckResourceAttrSet(tfNode, "principal_name"),
					resource.TestCheckResourceAttrSet(tfNode, "mail_address"),
					resource.TestCheckResourceAttrSet(tfNode, "origin"),
					resource.TestCheckResourceAttrSet(tfNode, "origin_id"),
					resource.TestCheckResourceAttrSet(tfNode, "display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "domain"),
					resource.TestCheckResourceAttrSet(tfNode, "user_id"),
				),
			},
		},
	})
}

// TestAccUserDataSource_Framework_Self reads an existing Microsoft-account user
// of the organisation, so it needs no Entra tenant and adds nobody. It asserts
// the computed fields against the Graph API by read-back: the service reports
// directory_alias, is_deleted_in_origin, meta_type and legacy_descriptor only
// for some users, so each must be set exactly when the API sent it.
func TestAccUserDataSource_Framework_Self(t *testing.T) {
	tfNode := "data.betterado_user.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclUserDataSourceSelf(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttr(tfNode, "origin", "msa"),
					resource.TestCheckResourceAttrSet(tfNode, "user_id"),
					checkUserDataSourceMatchesAPI(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclUserDataSourceSelf(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkUserDataSourceMatchesAPI compares the data source's computed user
// fields with what the Graph API returns for the same descriptor.
func checkUserDataSourceMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		attrs := rs.Primary.Attributes
		descriptor := attrs["descriptor"]

		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		user, err := clients.GraphClient.GetUser(context.Background(), graph.GetUserArgs{UserDescriptor: converter.String(descriptor)})
		if err != nil {
			return fmt.Errorf("reading user %s: %w", descriptor, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-user", "GET https://vssps.dev.azure.com/{organization}/_apis/graph/users/{userDescriptor}?api-version=7.1-preview.1", user)

		optional := map[string]*string{
			"directory_alias":   user.DirectoryAlias,
			"meta_type":         user.MetaType,
			"legacy_descriptor": user.LegacyDescriptor,
		}
		for name, want := range optional {
			got, set := attrs[name]
			switch {
			case want == nil && set:
				return fmt.Errorf("%s is %q, the API sent none", name, got)
			case want != nil && (!set || got != *want):
				return fmt.Errorf("%s is %q (set=%t), the API sent %q", name, got, set, *want)
			}
		}
		got, set := attrs["is_deleted_in_origin"]
		switch {
		case user.IsDeletedInOrigin == nil && set:
			return fmt.Errorf("is_deleted_in_origin is %q, the API sent none", got)
		case user.IsDeletedInOrigin != nil && got != fmt.Sprint(*user.IsDeletedInOrigin):
			return fmt.Errorf("is_deleted_in_origin is %q, the API sent %t", got, *user.IsDeletedInOrigin)
		}

		key, err := clients.GraphClient.GetStorageKey(context.Background(), graph.GetStorageKeyArgs{SubjectDescriptor: converter.String(descriptor)})
		if err != nil {
			return fmt.Errorf("reading the storage key of %s: %w", descriptor, err)
		}
		if key == nil || key.Value == nil || attrs["user_id"] != key.Value.String() {
			return fmt.Errorf("user_id is %q, the API sent %v", attrs["user_id"], key)
		}
		return nil
	}
}

func hclUserDataSourceSelf() string {
	return `
data "betterado_users" "msa" {
  origin = "msa"
}

data "betterado_user" "test" {
  descriptor = tolist(data.betterado_users.msa.users)[0].descriptor
}
`
}

func hclDataUserBasic(uname string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "test" {
  principal_name       = "%[1]s"
  account_license_type = "basic"
}

data "betterado_user" "test" {
  descriptor = betterado_user_entitlement.test.descriptor
  depends_on = [betterado_user_entitlement.test]
}`, uname)
}
