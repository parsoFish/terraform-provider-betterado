//go:build (all || data_extension_policy) && !exclude_data_extension_policy

package acceptancetests

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

// TestAccExtensionPolicyDataSource_basic reads the extension policy of the
// calling identity and compares it with the API.
func TestAccExtensionPolicyDataSource_basic(t *testing.T) {
	ds := "data.betterado_extension_policy.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_extension_policy" "test" {}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "user_id", "me"),
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttrSet(ds, "display_name"),
					resource.TestCheckResourceAttrSet(ds, "install_permission"),
					resource.TestCheckResourceAttrSet(ds, "request_permission"),
					func(s *terraform.State) error {
						clients, err := extensionMgmtDirectClient()
						if err != nil {
							return err
						}
						me := "me"
						policy, err := clients.ExtensionMgmtDataClient.GetPolicy(context.Background(), &extensionmgmtdata.PolicyArgs{UserID: &me})
						if err != nil {
							return err
						}
						_ = testutils.CaptureLiveEvidence("acceptance-data-extension-policy", extensionMgmtURL("Policies/me"), policy)
						return resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(ds, "id", *policy.UserID),
							resource.TestCheckResourceAttr(ds, "install_permission", *policy.Permissions.Install),
							resource.TestCheckResourceAttr(ds, "request_permission", *policy.Permissions.Request),
						)(s)
					},
				),
			},
		},
	})
}
