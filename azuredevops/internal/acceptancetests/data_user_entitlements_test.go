//go:build (all || data_user_entitlements) && !exclude_data_user_entitlements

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// dataUserEntitlementsAllPages reads every page of the user search the way the
// data source does, to compare with.
func dataUserEntitlementsAllPages(args entitlementreads.SearchEntitlementsArgs) ([]entitlementreads.Entitlement, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("creating client: %w", err)
	}
	var rows []entitlementreads.Entitlement
	for {
		page, err := clients.EntitlementReadsClient.SearchUserEntitlements(context.Background(), args)
		if err != nil {
			return nil, fmt.Errorf("searching the user entitlements: %w", err)
		}
		rows = append(rows, page.Rows()...)
		if page.ContinuationToken == nil || *page.ContinuationToken == "" {
			return rows, nil
		}
		args.ContinuationToken = page.ContinuationToken
	}
}

// dataUserEntitlementsCheckAgainstAPI asserts the data source lists exactly the
// entitlements the service lists for the same query, and that the first one
// round-trips its attributes.
func dataUserEntitlementsCheckAgainstAPI(dsNode string, args entitlementreads.SearchEntitlementsArgs) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		rows, err := dataUserEntitlementsAllPages(args)
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/userentitlements", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-user-entitlements", url, rows)
		if len(rows) == 0 {
			return fmt.Errorf("the organisation lists no user entitlements to compare with")
		}

		got, err := strconv.Atoi(res.Primary.Attributes["entitlements.#"])
		if err != nil {
			return fmt.Errorf("reading entitlements.#: %w", err)
		}
		if got != len(rows) {
			return fmt.Errorf("entitlements.# = %d, the service lists %d", got, len(rows))
		}
		first := rows[0]
		want := map[string]string{
			"entitlements.0.id":                 converter.ToString(first.Id, ""),
			"entitlements.0.date_created":       converter.ToString(first.DateCreated, ""),
		}
		if first.AccessLevel != nil {
			want["entitlements.0.access_level.license_display_name"] = converter.ToString(first.AccessLevel.LicenseDisplayName, "")
			want["entitlements.0.access_level.account_license_type"] = converter.ToString(first.AccessLevel.AccountLicenseType, "")
		}
		if subject := first.Subject(); subject != nil {
			want["entitlements.0.member.principal_name"] = converter.ToString(subject.PrincipalName, "")
			want["entitlements.0.member.origin"] = converter.ToString(subject.Origin, "")
		}
		if first.ProjectEntitlements != nil {
			want["entitlements.0.project_entitlements.#"] = strconv.Itoa(len(*first.ProjectEntitlements))
		}
		// last_accessed_date moves with every request the calling identity makes, so a second read
		// differs from the one the data source made: assert it is present, not equal.
		if first.LastAccessedDate != nil && res.Primary.Attributes["entitlements.0.last_accessed_date"] == "" {
			return fmt.Errorf("entitlements.0.last_accessed_date is empty, the service reports one")
		}
		for attribute, value := range want {
			if res.Primary.Attributes[attribute] != value {
				return fmt.Errorf("%s = %q, the service returns %q", attribute, res.Primary.Attributes[attribute], value)
			}
		}
		return nil
	}
}

func TestAccDataUserEntitlements_basic(t *testing.T) {
	ds := "data.betterado_user_entitlements.test"
	filtered := `
  filter   = "licenseId eq 'Account-Express'"
  order_by = "name desc"
  select   = "projects"
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUserEntitlements(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "user-entitlements"),
					resource.TestCheckResourceAttrSet(ds, "total_count"),
					resource.TestCheckResourceAttrSet(ds, "entitlements.0.id"),
					resource.TestCheckResourceAttrSet(ds, "entitlements.0.access_level.license_display_name"),
					resource.TestCheckResourceAttrSet(ds, "entitlements.0.member.principal_name"),
					dataUserEntitlementsCheckAgainstAPI(ds, entitlementreads.SearchEntitlementsArgs{}),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataUserEntitlements(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Filter, order and select are sent to the service and the result still matches it.
			{
				Config: hclDataUserEntitlements(filtered),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "filter", "licenseId eq 'Account-Express'"),
					resource.TestCheckResourceAttr(ds, "order_by", "name desc"),
					resource.TestCheckResourceAttr(ds, "select", "projects"),
					resource.TestCheckResourceAttrSet(ds, "entitlements.0.project_entitlements.0.project_name"),
					dataUserEntitlementsCheckAgainstAPI(ds, entitlementreads.SearchEntitlementsArgs{
						Filter:  converter.String("licenseId eq 'Account-Express'"),
						OrderBy: converter.String("name desc"),
						Select:  converter.String("projects"),
					}),
				),
			},
		},
	})
}

func hclDataUserEntitlements(extra string) string {
	return fmt.Sprintf(`
data "betterado_user_entitlements" "test" {
%s
}
`, extra)
}
