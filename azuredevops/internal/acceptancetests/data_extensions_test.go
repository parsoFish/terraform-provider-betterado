//go:build (all || data_extensions) && !exclude_data_extensions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// dataExtensionsCheckAgainstAPI asserts the data source lists exactly the
// extensions the service lists for the same filters, and that the first one
// round-trips its identity attributes.
func dataExtensionsCheckAgainstAPI(dsNode string, args extensionmanagement.GetInstalledExtensionsArgs) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		installed, err := clients.ExtensionManagementClient.GetInstalledExtensions(context.Background(), args)
		if err != nil {
			return fmt.Errorf("listing installed extensions: %w", err)
		}
		if installed == nil || len(*installed) == 0 {
			return fmt.Errorf("the organisation lists no installed extensions to compare with")
		}
		url := fmt.Sprintf("%s/_apis/extensionmanagement/installedextensions?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-extensions", url, installed)

		got, err := strconv.Atoi(res.Primary.Attributes["extensions.#"])
		if err != nil {
			return fmt.Errorf("reading extensions.#: %w", err)
		}
		if got != len(*installed) {
			return fmt.Errorf("extensions.# = %d, the service lists %d", got, len(*installed))
		}
		first := (*installed)[0]
		for attribute, want := range map[string]string{
			"extensions.0.extension_id":   converter.ToString(first.ExtensionId, ""),
			"extensions.0.publisher_id":   converter.ToString(first.PublisherId, ""),
			"extensions.0.version":        converter.ToString(first.Version, ""),
			"extensions.0.extension_name": converter.ToString(first.ExtensionName, ""),
		} {
			if res.Primary.Attributes[attribute] != want {
				return fmt.Errorf("%s = %q, the service returns %q", attribute, res.Primary.Attributes[attribute], want)
			}
		}
		return nil
	}
}

func TestAccDataExtensions_basic(t *testing.T) {
	ds := "data.betterado_extensions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataExtensions(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "extensions"),
					resource.TestCheckResourceAttrSet(ds, "extensions.0.extension_id"),
					resource.TestCheckResourceAttrSet(ds, "extensions.0.publisher_id"),
					resource.TestCheckResourceAttrSet(ds, "extensions.0.version"),
					resource.TestCheckResourceAttrSet(ds, "extensions.0.install_state.flags"),
					dataExtensionsCheckAgainstAPI(ds, extensionmanagement.GetInstalledExtensionsArgs{}),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataExtensions(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Filters are sent to the service and the result still matches it.
			{
				Config: hclDataExtensions(`
  include_disabled_extensions = false
  include_errors              = true
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "include_disabled_extensions", "false"),
					resource.TestCheckResourceAttr(ds, "include_errors", "true"),
					dataExtensionsCheckAgainstAPI(ds, extensionmanagement.GetInstalledExtensionsArgs{
						IncludeDisabledExtensions: converter.Bool(false),
						IncludeErrors:             converter.Bool(true),
					}),
				),
			},
		},
	})
}

func hclDataExtensions(filters string) string {
	return fmt.Sprintf(`
data "betterado_extensions" "test" {
%s
}
`, filters)
}
