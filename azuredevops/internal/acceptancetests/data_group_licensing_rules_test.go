//go:build (all || data_group_licensing_rules) && !exclude_data_group_licensing_rules

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGroupLicensingRulesDataSource_lookup looks up two groups in one call: a
// group created by the test, which has no rule, and the first group entitlement of
// the organisation, which has one. The answer lists the rule of the second only.
// It skips when the organisation holds no group entitlement (the test never creates
// one: that would add a licence rule).
func TestAccGroupLicensingRulesDataSource_lookup(t *testing.T) {
	first := licensingAccRequireGroupEntitlement(t)
	groupName := testutils.GenerateResourceName()
	tf := "data.betterado_group_licensing_rules.test"
	config := hclGroupLicensingRulesLookup(groupName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "subject_descriptors.#", "2"),
					resource.TestCheckResourceAttr(tf, "rules.#", "1"),
					resource.TestCheckResourceAttr(tf, "rules.0.subject_descriptor", *first.Group.Descriptor),
					checkGroupLicensingRulesAgainstService(tf, *first.Group.Descriptor),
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

func checkGroupLicensingRulesAgainstService(tf, descriptor string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the Azure DevOps client: %w", err)
		}
		rule, err := clients.LicensingRuleClient.GetGroupLicensingRule(context.Background(), licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: converter.String(descriptor)})
		if err != nil {
			return fmt.Errorf("reading the licensing rule of %s: %w", descriptor, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-group-licensing-rules", licensingAccServiceURL("vssps", "_apis/LicensingRule/GroupLicensingRulesLookup"), rule)
		if rule == nil || rule.LicenseRule == nil || rule.LicenseRule.License == nil {
			return fmt.Errorf("the service holds no licence rule for %s", descriptor)
		}
		got, err := licensingAccStateAttr(s, tf, "rules.0.license")
		if err != nil {
			return err
		}
		if got != *rule.LicenseRule.License {
			return fmt.Errorf("rules.0.license = %q, the service says %q", got, *rule.LicenseRule.License)
		}
		return nil
	}
}

func hclGroupLicensingRulesLookup(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}

data "betterado_group_entitlements" "all" {}

data "betterado_group_licensing_rules" "test" {
  subject_descriptors = [
    betterado_group.test.descriptor,
    data.betterado_group_entitlements.all.entitlements[0].descriptor,
  ]
}
`, groupName)
}
