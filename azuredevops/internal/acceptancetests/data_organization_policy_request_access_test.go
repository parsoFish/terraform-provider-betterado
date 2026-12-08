//go:build (all || data_organization_policy) && !exclude_data_organization_policy

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataOrganizationPolicy_requestAccessReadable reads, and only reads, the
// one policy the resource's acceptance test writes: it must be listed on the
// organisation settings page and the service must describe it as the
// request-access setting. It logs the value and the description so the person
// who runs the write test can see what the service says before anything is written.
func TestAccDataOrganizationPolicy_requestAccessReadable(t *testing.T) {
	node := "data.betterado_organization_policy.request_access"
	config := fmt.Sprintf(`data "betterado_organization_policy" "request_access" {
  policy_name = %q
}
`, organizationPolicyAcceptanceName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "policy_name", organizationPolicyAcceptanceName),
					resource.TestCheckResourceAttrSet(node, "value"),
					resource.TestCheckResourceAttrSet(node, "description"),
					func(s *terraform.State) error {
						attrs := s.RootModule().Resources[node].Primary.Attributes
						t.Logf("policy %s: value=%s effective_value=%s is_value_undefined=%s description=%q",
							organizationPolicyAcceptanceName, attrs["value"], attrs["effective_value"], attrs["is_value_undefined"], attrs["description"])
						if reason := organizationPolicyAcceptanceDescriptionGuard(attrs["description"]); reason != "" {
							return fmt.Errorf("%s", reason)
						}
						return nil
					},
				),
			},
		},
	})
}
