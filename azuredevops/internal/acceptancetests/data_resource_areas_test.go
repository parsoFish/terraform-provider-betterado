//go:build (all || data_resource_areas) && !exclude_data_resource_areas

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// dataResourceAreasCheckAgainstHost asserts the data source lists exactly the
// resource areas the named service host lists, sorted by name, with every
// attribute of the first and the last area round-tripped.
func dataResourceAreasCheckAgainstHost(dsNode, host string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		hostClient, err := clients.LocationHostClient(context.Background(), host)
		if err != nil {
			return fmt.Errorf("binding the %s host: %w", host, err)
		}
		areas, err := hostClient.GetResourceAreas(context.Background(), location.GetResourceAreasArgs{})
		if err != nil {
			return fmt.Errorf("listing the resource areas of the %s host: %w", host, err)
		}
		if areas == nil || len(*areas) == 0 {
			return fmt.Errorf("the %s host lists no resource areas to compare with", host)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-resource-areas", os.Getenv("AZDO_ORG_SERVICE_URL")+"/_apis/resourceAreas?api-version=7.1-preview.1", areas)

		want := append([]location.ResourceAreaInfo(nil), (*areas)...)
		sort.SliceStable(want, func(i, j int) bool {
			if *want[i].Name != *want[j].Name {
				return *want[i].Name < *want[j].Name
			}
			return want[i].Id.String() < want[j].Id.String()
		})

		got, err := strconv.Atoi(res.Primary.Attributes["areas.#"])
		if err != nil {
			return fmt.Errorf("reading areas.#: %w", err)
		}
		if got != len(want) {
			return fmt.Errorf("areas.# = %d, the %s host lists %d", got, host, len(want))
		}
		for _, idx := range []int{0, len(want) - 1} {
			for attribute, expected := range map[string]string{
				fmt.Sprintf("areas.%d.id", idx):           want[idx].Id.String(),
				fmt.Sprintf("areas.%d.name", idx):         *want[idx].Name,
				fmt.Sprintf("areas.%d.location_url", idx): *want[idx].LocationUrl,
			} {
				if res.Primary.Attributes[attribute] != expected {
					return fmt.Errorf("%s = %q, the service returns %q", attribute, res.Primary.Attributes[attribute], expected)
				}
			}
		}
		return nil
	}
}

func TestAccDataResourceAreas_basic(t *testing.T) {
	ds := "data.betterado_resource_areas.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataResourceAreas(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "resource-areas/dev"),
					resource.TestCheckResourceAttrSet(ds, "areas.0.id"),
					resource.TestCheckResourceAttrSet(ds, "areas.0.name"),
					resource.TestCheckResourceAttrSet(ds, "areas.0.location_url"),
					testutils.TestCheckAttrGreaterThan(ds, "areas.#", 1),
					dataResourceAreasCheckAgainstHost(ds, client.LocationOrgHost),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataResourceAreas(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataResourceAreas_host reads the lists of two other service hosts; the
// lists differ from the organisation host's, so the host attribute is what picks them.
func TestAccDataResourceAreas_host(t *testing.T) {
	ds := "data.betterado_resource_areas.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataResourceAreas(`host = "vssps"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "host", "vssps"),
					resource.TestCheckResourceAttr(ds, "id", "resource-areas/vssps"),
					dataResourceAreasCheckAgainstHost(ds, "vssps"),
				),
			},
			{
				Config:             hclDataResourceAreas(`host = "vssps"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// An update step: another host.
			{
				Config: hclDataResourceAreas(`host = "extmgmt"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "host", "extmgmt"),
					resource.TestCheckResourceAttr(ds, "id", "resource-areas/extmgmt"),
					dataResourceAreasCheckAgainstHost(ds, "extmgmt"),
				),
			},
		},
	})
}

// TestAccDataResourceAreas_filters sends each filter to the service. An
// organisation host refuses all of them with a host type mismatch (they select
// among organisations of an enterprise host), so the refusal proves the filter
// reached the service; the unfiltered list is read in the last step.
func TestAccDataResourceAreas_filters(t *testing.T) {
	ds := "data.betterado_resource_areas.test"
	mismatch := regexp.MustCompile(`(?s)host\s+type\s+mismatch`)
	hostID := "33333333-3333-3333-3333-333333333333"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataResourceAreas(`organization_name = "contoso"`),
				ExpectError: mismatch,
			},
			{
				Config:      hclDataResourceAreas(`enterprise_name = "fabrikam"`),
				ExpectError: mismatch,
			},
			{
				Config:      hclDataResourceAreas(fmt.Sprintf(`host_id = %q`, hostID)),
				ExpectError: mismatch,
			},
			{
				Config:      hclDataResourceAreas(fmt.Sprintf("host_id = %q\norganization_name = \"contoso\"", hostID)),
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config: hclDataResourceAreas(""),
				Check:  resource.TestCheckResourceAttrSet(ds, "areas.0.name"),
			},
		},
	})
}

func hclDataResourceAreas(arguments string) string {
	return fmt.Sprintf(`
data "betterado_resource_areas" "test" {
  %s
}
`, arguments)
}
