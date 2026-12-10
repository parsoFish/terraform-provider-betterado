//go:build (all || data_extension_authorization) && !exclude_data_extension_authorization

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

// TestAccExtensionAuthorizationDataSource_basic reads the authorization of an
// installed extension that carries a registration id and compares the scopes
// with the API.
func TestAccExtensionAuthorizationDataSource_basic(t *testing.T) {
	host := extensionMgmtFindHost(t, true)
	ds := "data.betterado_extension_authorization.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_extension_authorization" "test" {
  publisher_name  = %[1]q
  extension_name  = %[2]q
  registration_id = %[3]q
}
`, host.Publisher, host.Extension, host.RegistrationID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", host.RegistrationID),
					func(s *terraform.State) error {
						clients, err := extensionMgmtDirectClient()
						if err != nil {
							return err
						}
						auth, err := clients.ExtensionMgmtDataClient.GetAuthorization(context.Background(), &extensionmgmtdata.AuthorizationArgs{
							ExtensionArgs:  extensionmgmtdata.ExtensionArgs{PublisherName: &host.Publisher, ExtensionName: &host.Extension},
							RegistrationID: &host.RegistrationID,
						})
						if err != nil {
							return err
						}
						_ = testutils.CaptureLiveEvidence("acceptance-data-extension-authorization",
							extensionMgmtURL("InstalledExtensions/"+host.Publisher+"/"+host.Extension+"/Authorizations/"+host.RegistrationID), auth)
						want := 0
						if auth.Scopes != nil {
							want = len(*auth.Scopes)
						}
						return resource.TestCheckResourceAttr(ds, "scopes.#", strconv.Itoa(want))(s)
					},
				),
			},
		},
	})
}
