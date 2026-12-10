//go:build (all || data_extension_requests) && !exclude_data_extension_requests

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

// TestAccExtensionRequestsDataSource_basic lists the extension requests of the
// organisation, and those of one installed extension, and compares both with
// the API. An organisation without requests yields empty lists; populating one
// needs a second user to raise a request, which the tests never do.
func TestAccExtensionRequestsDataSource_basic(t *testing.T) {
	host := extensionMgmtFindHost(t, false)
	all := "data.betterado_extension_requests.all"
	one := "data.betterado_extension_requests.one"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_extension_requests" "all" {}

data "betterado_extension_requests" "one" {
  publisher_name = %[1]q
  extension_name = %[2]q
}
`, host.Publisher, host.Extension),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(all, "id", "all"),
					resource.TestCheckResourceAttr(one, "id", host.Publisher+"/"+host.Extension),
					func(s *terraform.State) error {
						clients, err := extensionMgmtDirectClient()
						if err != nil {
							return err
						}
						api := clients.ExtensionMgmtDataClient
						every, err := api.GetRequestedExtensions(context.Background(), &extensionmgmtdata.RequestedExtensionsArgs{})
						if err != nil {
							return err
						}
						_ = testutils.CaptureLiveEvidence("acceptance-data-extension-requests", extensionMgmtURL("RequestedExtensions"), every)
						narrowed, err := api.GetRequestedExtensions(context.Background(), &extensionmgmtdata.RequestedExtensionsArgs{PublisherName: &host.Publisher, ExtensionName: &host.Extension})
						if err != nil {
							return err
						}
						return resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(all, "requested_extensions.#", strconv.Itoa(len(every))),
							resource.TestCheckResourceAttr(one, "requested_extensions.#", strconv.Itoa(len(narrowed))),
						)(s)
					},
				),
			},
		},
	})
}
