//go:build (all || data_entra_app_info) && !exclude_data_entra_app_info

package acceptancetests

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
)

// TestAccDataEntraAppInfo_read reads the Entra app info of the organisation and
// compares it with what the API returns. The route is served only by an
// organisation connected to a Microsoft Entra tenant at API version 7.2; on any
// other organisation it answers 404 and the test skips. The captured answer is
// not written to the evidence folder: it may name a tenant.
func TestAccDataEntraAppInfo_read(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_entra_app_info")
	node := "data.betterado_entra_app_info.info"
	config := `data "betterado_entra_app_info" "info" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			clients, err := getDirectClient()
			if err != nil {
				t.Fatalf("build client: %v", err)
			}
			if _, err := clients.OrgSettingsReadsClient.GetEntraAppInfo(clients.Ctx); err != nil {
				if orgsettingsreads.HasStatus(err, http.StatusNotFound) {
					t.Skipf("the organization does not serve DelegatedAuth/EntraAppInfo (it needs an Entra-connected organization and API 7.2): %v", err)
				}
				t.Fatalf("reading the Entra app info: %v", err)
			}
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "info_json"),
					resource.TestCheckResourceAttrSet(node, "properties.%"),
					checkEntraAppInfoMatchesTheAPI(node),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkEntraAppInfoMatchesTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		got, err := clients.OrgSettingsReadsClient.GetEntraAppInfo(clients.Ctx)
		if err != nil {
			return fmt.Errorf("reading the Entra app info: %w", err)
		}
		if got == nil {
			return fmt.Errorf("the API returns no Entra app info but %s was read", node)
		}
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		for name, value := range got.Properties {
			if attrs["properties."+name] != value {
				return fmt.Errorf("%s property %q differs from what the API returns", node, name)
			}
		}
		return nil
	}
}
