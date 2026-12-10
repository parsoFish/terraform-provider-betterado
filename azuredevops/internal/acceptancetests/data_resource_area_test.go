//go:build (all || data_resource_area) && !exclude_data_resource_area

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// dataResourceAreaLookupArea reads the organisation's resource area list at run
// time and returns one area from it, so the test asserts against values the
// service itself reports rather than constants.
func dataResourceAreaLookupArea(t *testing.T) location.ResourceAreaInfo {
	t.Helper()
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		t.Fatalf("creating client: %v", err)
	}
	areas, err := clients.LocationClient.GetResourceAreas(context.Background(), location.GetResourceAreasArgs{})
	if err != nil {
		t.Fatalf("listing resource areas: %v", err)
	}
	if areas == nil || len(*areas) == 0 {
		t.Fatal("the organisation lists no resource areas to look up")
	}
	for _, area := range *areas {
		if area.Id != nil && area.Name != nil && area.LocationUrl != nil {
			return area
		}
	}
	t.Fatal("no listed resource area carries an id, a name and a location url")
	return location.ResourceAreaInfo{}
}

func hclDataResourceAreaLookup(extra string) string {
	return fmt.Sprintf(`
data "betterado_resource_area" "test" {
  %s
}
`, extra)
}

// dataResourceAreaLookupCheck asserts the data source mirrors the service's own
// answer for the area, by a direct GET of the area.
func dataResourceAreaLookupCheck(dsNode string, want location.ResourceAreaInfo) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		got, err := clients.LocationClient.GetResourceArea(context.Background(), location.GetResourceAreaArgs{AreaId: want.Id})
		if err != nil {
			return fmt.Errorf("reading resource area %s: %w", want.Id, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-resource-area", os.Getenv("AZDO_ORG_SERVICE_URL")+"/_apis/resourceAreas/"+want.Id.String()+"?api-version=7.1-preview.1", got)
		if got == nil || got.Id == nil || got.Name == nil || got.LocationUrl == nil {
			return fmt.Errorf("the service returned an incomplete resource area for %s", want.Id)
		}
		for attribute, expected := range map[string]string{
			"id":           got.Id.String(),
			"area_id":      want.Id.String(),
			"name":         *got.Name,
			"location_url": *got.LocationUrl,
		} {
			if res.Primary.Attributes[attribute] != expected {
				return fmt.Errorf("%s = %q, the service returns %q", attribute, res.Primary.Attributes[attribute], expected)
			}
		}
		return nil
	}
}

func TestAccDataResourceAreaLookup_byID(t *testing.T) {
	ds := "data.betterado_resource_area.test"
	area := dataResourceAreaLookupArea(t)
	config := hclDataResourceAreaLookup(fmt.Sprintf("area_id = %q", area.Id.String()))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttrSet(ds, "name"),
					resource.TestCheckResourceAttrSet(ds, "location_url"),
					resource.TestCheckResourceAttr(ds, "name", *area.Name),
					resource.TestCheckResourceAttr(ds, "location_url", *area.LocationUrl),
					dataResourceAreaLookupCheck(ds, area),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataResourceAreaLookup_unknownArea: the service answers a JSON null for
// an id it does not know, which the data source reports as not found.
func TestAccDataResourceAreaLookup_unknownArea(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataResourceAreaLookup(fmt.Sprintf("area_id = %q", uuid.NewString())),
				ExpectError: regexp.MustCompile(`Resource area not found`),
			},
		},
	})
}

// TestAccDataResourceAreaLookup_invalidID: a malformed id is refused at plan time.
func TestAccDataResourceAreaLookup_invalidID(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataResourceAreaLookup(`area_id = "not-a-uuid"`),
				ExpectError: regexp.MustCompile(`not a valid UUID`),
			},
		},
	})
}

// TestAccDataResourceAreaLookup_byHost: the lookup by host id is sent to the
// service, which only answers it for an enterprise-level host and refuses it on
// an organisation; the refusal is surfaced as an error, not swallowed.
func TestAccDataResourceAreaLookup_byHost(t *testing.T) {
	area := dataResourceAreaLookupArea(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataResourceAreaLookup(fmt.Sprintf("area_id = %q\n  host_id = %q", area.Id.String(), uuid.NewString())),
				ExpectError: regexp.MustCompile(`Error reading resource area`),
			},
		},
	})
}
