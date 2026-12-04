//go:build (all || data_proxies) && !exclude_data_proxies

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclProxiesDataSource(url, friendlyName string) string {
	return fmt.Sprintf(`
resource "betterado_proxy" "listed" {
  url           = %q
  friendly_name = %q
  site          = "NA-WA-RED"
}

data "betterado_proxies" "all" {
  depends_on = [betterado_proxy.listed]
}

data "betterado_proxies" "one" {
  proxy_url  = betterado_proxy.listed.url
  depends_on = [betterado_proxy.listed]
}
`, url, friendlyName)
}

// TestAccProxies_DataSource_basic registers a proxy and lists it, unfiltered and by URL.
func TestAccProxies_DataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	url := proxyTestURL(name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProxyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProxiesDataSource(url, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_proxies.one", "id", url),
					resource.TestCheckResourceAttr("data.betterado_proxies.one", "proxies.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_proxies.one", "proxies.0.url", url),
					resource.TestCheckResourceAttr("data.betterado_proxies.one", "proxies.0.friendly_name", name),
					resource.TestCheckResourceAttr("data.betterado_proxies.one", "proxies.0.site", "NA-WA-RED"),
					func(s *terraform.State) error {
						all := s.RootModule().Resources["data.betterado_proxies.all"]
						if all == nil {
							return fmt.Errorf("unfiltered data source missing from state")
						}
						for key, value := range all.Primary.Attributes {
							if strings.HasPrefix(key, "proxies.") && strings.HasSuffix(key, ".url") && value == url {
								apiURL := fmt.Sprintf("%s/_apis/proxies", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
								_ = testutils.CaptureLiveEvidence("acceptance-data-proxies", apiURL, all.Primary.Attributes)
								return nil
							}
						}
						return fmt.Errorf("the unfiltered listing does not contain %q", url)
					},
				),
			},
		},
	})
}
