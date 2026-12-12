//go:build (all || data_extension_states) && !exclude_data_extension_states

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtreads"
)

// extensionStatesChurned names the extensions other acceptance tests install and
// remove while this one runs. The organisation's list changes under them between
// two reads, so they are left out of the comparison.
var extensionStatesChurned = map[string]bool{
	extensionTestPublisher + "." + extensionTestName: true,
	"ms-devlabs.vsts-extensions-multivalue-control":  true,
}

type extensionStateView struct{ version, flags string }

// dataExtensionStatesCheckAgainstAPI asserts the data source lists the states the
// service lists for the same filters: every extension other than the churned ones is on
// both sides, with the same version and flags. The two reads are taken at different
// moments, so the totals are not compared.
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

		want := map[string]extensionStateView{}
		for _, st := range *states {
			key := converter.ToString(st.PublisherName, "") + "." + converter.ToString(st.ExtensionName, "")
			flags := ""
			if st.Flags != nil {
				flags = string(*st.Flags)
			}
			want[key] = extensionStateView{version: converter.ToString(st.Version, ""), flags: flags}
		}

		count, err := strconv.Atoi(res.Primary.Attributes["states.#"])
		if err != nil {
			return fmt.Errorf("reading states.#: %w", err)
		}
		got := map[string]extensionStateView{}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("states.%d.", i)
			key := res.Primary.Attributes[prefix+"publisher_name"] + "." + res.Primary.Attributes[prefix+"extension_name"]
			got[key] = extensionStateView{version: res.Primary.Attributes[prefix+"version"], flags: res.Primary.Attributes[prefix+"flags"]}
		}
		if len(got) != count {
			return fmt.Errorf("states lists %d entries for %d distinct extensions", count, len(got))
		}

		for key, w := range want {
			if extensionStatesChurned[key] {
				continue
			}
			g, ok := got[key]
			if !ok {
				return fmt.Errorf("the service lists %s, the data source does not", key)
			}
			if g != w {
				return fmt.Errorf("%s: data source has %+v, the service returns %+v", key, g, w)
			}
		}
		for key := range got {
			if _, ok := want[key]; !ok && !extensionStatesChurned[key] {
				return fmt.Errorf("the data source lists %s, the service does not", key)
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
