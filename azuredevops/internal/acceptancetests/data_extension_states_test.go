//go:build (all || data_extension_states) && !exclude_data_extension_states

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtreads"
)

// dataExtensionStatesCheckAgainstAPI asserts the data source lists exactly the
// states the service lists for the same filters, and that the first one
// round-trips its attributes.
func dataExtensionStatesCheckAgainstAPI(dsNode string, args extensionmgmtreads.GetExtensionStatesArgs) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		states, err := clients.ExtensionMgmtReadsClient.GetExtensionStates(context.Background(), args)
		if err != nil {
			return fmt.Errorf("listing extension states: %w", err)
		}
		if states == nil || len(*states) == 0 {
			return fmt.Errorf("the organisation lists no extension states to compare with")
		}
		url := fmt.Sprintf("%s/_apis/extensionmanagement/extensionstates?api-version=7.1-preview.2", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-extension-states", url, states)

		got, err := strconv.Atoi(res.Primary.Attributes["states.#"])
		if err != nil {
			return fmt.Errorf("reading states.#: %w", err)
		}
		if got != len(*states) {
			return fmt.Errorf("states.# = %d, the service lists %d", got, len(*states))
		}
		first := (*states)[0]
		flags := ""
		if first.Flags != nil {
			flags = string(*first.Flags)
		}
		for attribute, want := range map[string]string{
			"states.0.publisher_name": converter.ToString(first.PublisherName, ""),
			"states.0.extension_name": converter.ToString(first.ExtensionName, ""),
			"states.0.version":        converter.ToString(first.Version, ""),
			"states.0.flags":          flags,
		} {
			if res.Primary.Attributes[attribute] != want {
				return fmt.Errorf("%s = %q, the service returns %q", attribute, res.Primary.Attributes[attribute], want)
			}
		}
		return nil
	}
}

func TestAccDataExtensionStates_basic(t *testing.T) {
	ds := "data.betterado_extension_states.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataExtensionStates(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "extension-states"),
					resource.TestCheckResourceAttrSet(ds, "states.0.publisher_name"),
					resource.TestCheckResourceAttrSet(ds, "states.0.extension_name"),
					resource.TestCheckResourceAttrSet(ds, "states.0.flags"),
					resource.TestCheckResourceAttrSet(ds, "states.0.last_version_check"),
					dataExtensionStatesCheckAgainstAPI(ds, extensionmgmtreads.GetExtensionStatesArgs{}),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataExtensionStates(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Filters are sent to the service and the result still matches it.
			{
				Config: hclDataExtensionStates(`
  include_disabled            = false
  include_errors              = true
  include_installation_issues = true
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "include_disabled", "false"),
					resource.TestCheckResourceAttr(ds, "include_errors", "true"),
					resource.TestCheckResourceAttr(ds, "include_installation_issues", "true"),
					dataExtensionStatesCheckAgainstAPI(ds, extensionmgmtreads.GetExtensionStatesArgs{
						IncludeDisabled:           converter.Bool(false),
						IncludeErrors:             converter.Bool(true),
						IncludeInstallationIssues: converter.Bool(true),
					}),
				),
			},
		},
	})
}

func hclDataExtensionStates(filters string) string {
	return fmt.Sprintf(`
data "betterado_extension_states" "test" {
%s
}
`, filters)
}
