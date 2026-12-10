//go:build (all || data_build_source_providers) && !exclude_data_build_source_providers

package acceptancetests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildSourceProvidersDataSource() string {
	return build06AccProjectHCL() + `
data "betterado_build_source_providers" "test" {
  project_id = data.betterado_project.test.id
}
`
}

// checkBuildSourceProvidersLive reads the catalogue from the API and compares it with the data
// source: the same provider names, and for Azure Repos Git the same capabilities and triggers.
func checkBuildSourceProvidersLive(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		list, err := clients.BuildClient.ListSourceProviders(context.Background(), build.ListSourceProvidersArgs{
			Project: converter.String(res.Primary.Attributes["project_id"]),
		})
		if err != nil {
			return fmt.Errorf("listing the source providers: %w", err)
		}
		if list == nil || len(*list) == 0 {
			return fmt.Errorf("the API lists no source provider")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-source-providers",
			fmt.Sprintf("sourceProviders for project %s", res.Primary.Attributes["project_id"]), list)

		if got, want := res.Primary.Attributes["providers.#"], fmt.Sprint(len(*list)); got != want {
			return fmt.Errorf("providers.# = %s, the API lists %s", got, want)
		}
		for i, p := range *list {
			if p.Name == nil {
				continue
			}
			prefix := fmt.Sprintf("providers.%d.", i)
			if got := res.Primary.Attributes[prefix+"name"]; got != *p.Name {
				return fmt.Errorf("%sname = %q, the API lists %q", prefix, got, *p.Name)
			}
			if p.SupportedCapabilities != nil {
				for capability, want := range *p.SupportedCapabilities {
					if got := res.Primary.Attributes[prefix+"supported_capabilities."+capability]; got != fmt.Sprint(want) {
						return fmt.Errorf("%ssupported_capabilities.%s = %q, the API says %v", prefix, capability, got, want)
					}
				}
			}
			if p.SupportedTriggers != nil {
				if got, want := res.Primary.Attributes[prefix+"supported_triggers.#"], fmt.Sprint(len(*p.SupportedTriggers)); got != want {
					return fmt.Errorf("%ssupported_triggers.# = %s, the API lists %s", prefix, got, want)
				}
			}
		}
		return nil
	}
}

// TestAccBuildSourceProvidersDataSource_basic reads the catalogue of the shared project, asserts
// it against the API, and that a second plan is empty.
func TestAccBuildSourceProvidersDataSource_basic(t *testing.T) {
	node := "data.betterado_build_source_providers.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildSourceProvidersDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "providers.#"),
					checkBuildSourceProvidersHasGit(node),
					checkBuildSourceProvidersLive(node),
				),
			},
			{
				Config:             hclBuildSourceProvidersDataSource(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkBuildSourceProvidersHasGit asserts Azure Repos Git is among the providers and is described.
func checkBuildSourceProvidersHasGit(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		for key, value := range res.Primary.Attributes {
			if strings.HasSuffix(key, ".name") && strings.HasPrefix(key, "providers.") && value == "TfsGit" {
				prefix := strings.TrimSuffix(key, "name")
				if res.Primary.Attributes[prefix+"supported_capabilities.queryPullRequest"] != "true" {
					return fmt.Errorf("TfsGit does not report queryPullRequest")
				}
				if res.Primary.Attributes[prefix+"supported_triggers.#"] == "0" {
					return fmt.Errorf("TfsGit reports no supported trigger")
				}
				return nil
			}
		}
		return fmt.Errorf("the source providers do not include TfsGit")
	}
}
