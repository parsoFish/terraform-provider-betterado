//go:build (all || resource_proxy) && !exclude_resource_proxy

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func proxyDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// proxyTestURL derives a unique, never-resolved proxy URL from a generated fixture name.
func proxyTestURL(name string) string {
	return "https://" + name + ".proxy.invalid/"
}

func hclProxy(url, friendlyName, description, site string) string {
	return fmt.Sprintf(`
resource "betterado_proxy" "test" {
  url           = %q
  friendly_name = %q
  description   = %q
  site          = %q
}
`, url, friendlyName, description, site)
}

// checkProxyLive reads the registration straight from the service and compares the writable fields.
func checkProxyLive(tfNode, friendlyName, description, site string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		c, err := proxyDirectClient()
		if err != nil {
			return err
		}
		url := rs.Primary.ID
		proxies, err := c.CoreClient.GetProxies(context.Background(), adocore.GetProxiesArgs{ProxyUrl: &url})
		if err != nil {
			return err
		}
		if proxies == nil || len(*proxies) == 0 {
			return fmt.Errorf("proxy %q is not registered", url)
		}
		got := (*proxies)[0]
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		if str(got.FriendlyName) != friendlyName || str(got.Description) != description || str(got.Site) != site {
			return fmt.Errorf("live proxy = (%q, %q, %q), want (%q, %q, %q)",
				str(got.FriendlyName), str(got.Description), str(got.Site), friendlyName, description, site)
		}
		apiURL := fmt.Sprintf("%s/_apis/proxies?proxyUrl=%s", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), url)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-proxy", apiURL, got)
		return nil
	}
}

func checkProxyDestroyed(s *terraform.State) error {
	c, err := proxyDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_proxy" {
			continue
		}
		url := rs.Primary.ID
		if err := testutils.EventuallyGone(func() error {
			proxies, getErr := c.CoreClient.GetProxies(context.Background(), adocore.GetProxiesArgs{ProxyUrl: &url})
			if getErr != nil {
				return getErr
			}
			if proxies != nil && len(*proxies) > 0 {
				return fmt.Errorf("proxy %q still registered", url)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// TestAccProxy_basic registers a proxy, updates its descriptive fields and imports it.
func TestAccProxy_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	url := proxyTestURL(name)
	tfNode := "betterado_proxy.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProxyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProxy(url, name, "first description", "NA-WA-RED"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", url),
					resource.TestCheckResourceAttr(tfNode, "url", url),
					resource.TestCheckResourceAttr(tfNode, "friendly_name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "first description"),
					resource.TestCheckResourceAttr(tfNode, "site", "NA-WA-RED"),
					resource.TestCheckResourceAttrSet(tfNode, "site_default"),
					resource.TestCheckResourceAttrSet(tfNode, "global_default"),
					checkProxyLive(tfNode, name, "first description", "NA-WA-RED"),
				),
			},
			{
				Config: hclProxy(url, name, "first description", "NA-WA-RED"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: hclProxy(url, name+"-renamed", "second description", "EU-WEST"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "friendly_name", name+"-renamed"),
					resource.TestCheckResourceAttr(tfNode, "description", "second description"),
					resource.TestCheckResourceAttr(tfNode, "site", "EU-WEST"),
					checkProxyLive(tfNode, name+"-renamed", "second description", "EU-WEST"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     url,
			},
		},
	})
}
