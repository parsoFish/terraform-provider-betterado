//go:build (all || data_group_licensing_rule) && !exclude_data_group_licensing_rule

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGroupLicensingRuleDataSource_groupWithoutRule reads the rule of a group
// created by the test. It has none: the service answers an empty body, which is a
// result (rule_exists = false), not an error.
func TestAccGroupLicensingRuleDataSource_groupWithoutRule(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tf := "data.betterado_group_licensing_rule.test"
	group := "betterado_group.test"
	config := hclGroupLicensingRuleWithoutRule(groupName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "id", group, "descriptor"),
					resource.TestCheckResourceAttrPair(tf, "subject_descriptor", group, "descriptor"),
					resource.TestCheckResourceAttr(tf, "rule_exists", "false"),
					resource.TestCheckNoResourceAttr(tf, "license"),
					resource.TestCheckNoResourceAttr(tf, "status"),
					resource.TestCheckResourceAttr(tf, "extension_rules.#", "0"),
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

// TestAccGroupLicensingRuleDataSource_existingRule reads the rule of the first
// group entitlement of the organisation, found through the group entitlements data
// source, and compares it with the service. It skips when the organisation holds
// no group entitlement: the test never creates one (that would add a licence rule).
func TestAccGroupLicensingRuleDataSource_existingRule(t *testing.T) {
	first := licensingAccRequireGroupEntitlement(t)
	tf := "data.betterado_group_licensing_rule.test"
	config := hclGroupLicensingRuleFromEntitlements()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", *first.Group.Descriptor),
					resource.TestCheckResourceAttr(tf, "subject_descriptor", *first.Group.Descriptor),
					checkGroupLicensingRuleAgainstService(tf, *first.Group.Descriptor),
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

// TestAccGroupLicensingRuleDataSource_unknownGroup: a descriptor the service does
// not know is an error naming it.
func TestAccGroupLicensingRuleDataSource_unknownGroup(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_group_licensing_rule" "test" {
  subject_descriptor = "vssgp.not-a-real-descriptor"
}`,
				ExpectError: regexp.MustCompile(`Group not found`),
			},
		},
	})
}

func checkGroupLicensingRuleAgainstService(tf, descriptor string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the Azure DevOps client: %w", err)
		}
		rule, err := clients.LicensingRuleClient.GetGroupLicensingRule(context.Background(), licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: converter.String(descriptor)})
		if err != nil {
			return fmt.Errorf("reading the licensing rule of %s: %w", descriptor, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-group-licensing-rule", licensingAccServiceURL("vssps", "_apis/LicensingRule/GroupLicensingRules/"+descriptor), rule)
		if rule == nil || rule.LicenseRule == nil {
			return fmt.Errorf("the service holds no licence rule for %s", descriptor)
		}
		want := map[string]string{"rule_exists": "true"}
		if rule.LicenseRule.License != nil {
			want["license"] = *rule.LicenseRule.License
		}
		if rule.LicenseRule.Status != nil {
			want["status"] = string(*rule.LicenseRule.Status)
		}
		if rule.ExtensionRules != nil {
			want["extension_rules.#"] = fmt.Sprint(len(*rule.ExtensionRules))
		}
		for key, expected := range want {
			got, err := licensingAccStateAttr(s, tf, key)
			if err != nil {
				return err
			}
			if got != expected {
				return fmt.Errorf("%s = %q, the service says %q", key, got, expected)
			}
		}
		return nil
	}
}

func hclGroupLicensingRuleWithoutRule(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}

data "betterado_group_licensing_rule" "test" {
  subject_descriptor = betterado_group.test.descriptor
}
`, groupName)
}

func hclGroupLicensingRuleFromEntitlements() string {
	return `
data "betterado_group_entitlements" "all" {}

data "betterado_group_licensing_rule" "test" {
  subject_descriptor = data.betterado_group_entitlements.all.entitlements[0].descriptor
}
`
}
