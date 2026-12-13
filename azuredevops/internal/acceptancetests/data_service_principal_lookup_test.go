//go:build (all || data_service_principal) && !exclude_data_service_principal

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// servicePrincipalDataSourceAttributes is every attribute the data source
// computes; a lookup by descriptor must report the same values as one by name.
var servicePrincipalDataSourceAttributes = []string{
	"id", "descriptor", "display_name", "origin", "origin_id", "service_principal_id", "application_id",
	"subject_kind", "domain", "principal_name", "mail_address", "directory_alias", "is_deleted_in_origin",
	"meta_type", "legacy_descriptor",
}

// TestAccServicePrincipalDataSource_ReadErrorCarriesCause asserts that when the
// service refuses the lookup of a service principal, the diagnostic names the
// descriptor and carries the service's own reason (on an organization that is
// not backed by Microsoft Entra ID: "only supported for Microsoft Entra backed
// organizations"; on one that is: that no such subject exists), instead of the
// descriptor alone.
func TestAccServicePrincipalDataSource_ReadErrorCarriesCause(t *testing.T) {
	descriptor := "aadsp." + testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_service_principal" "test" {
  descriptor = %q
}
`, descriptor),
				ExpectError: regexp.MustCompile(`(?is)Finding\s+service\s+principal\s+with\s+descriptor.*(Entra|not\s+found|does\s+not\s+exist|VS\d+|TF\d+)`),
			},
		},
	})
}

// TestAccServicePrincipalDataSource_ConfigRequiresOneLookupKey asserts that the
// data source rejects a configuration with both lookup keys at plan time.
func TestAccServicePrincipalDataSource_ConfigRequiresOneLookupKey(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_service_principal" "test" {
  display_name = "x"
  descriptor   = "aadsp.x"
}
`,
				ExpectError: regexp.MustCompile(`(?is)exactly\s+one\s+of\s+these\s+attributes\s+must\s+be\s+configured`),
			},
			{
				Config: `
data "betterado_service_principal" "test" {
}
`,
				ExpectError: regexp.MustCompile(`(?is)exactly\s+one\s+of\s+these\s+attributes\s+must\s+be\s+configured`),
			},
		},
	})
}

// TestAccServicePrincipalDataSource_ByDescriptor adds a service principal with
// the resource, then looks it up by display name and by descriptor and asserts
// both return the same service principal.
//
// Requires AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID (a Microsoft Entra backed
// organization and an Entra service principal).
func TestAccServicePrincipalDataSource_ByDescriptor(t *testing.T) {
	testutils.LockSharedObjects(t)
	objectID := servicePrincipalObjectID(t)
	byName := "data.betterado_service_principal.by_name"
	byDescriptor := "data.betterado_service_principal.by_descriptor"

	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(byName, "origin_id", objectID),
		resource.TestCheckResourceAttrSet(byName, "service_principal_id"),
		resource.TestCheckResourceAttrSet(byName, "subject_kind"),
		resource.TestCheckResourceAttrSet(byName, "domain"),
		resource.TestCheckResourceAttrSet(byName, "principal_name"),
		resource.TestCheckResourceAttrSet(byName, "application_id"),
		resource.TestCheckResourceAttrPair(byName, "descriptor", "betterado_service_principal.test", "descriptor"),
	}
	for _, attr := range servicePrincipalDataSourceAttributes {
		checks = append(checks, resource.TestCheckResourceAttrPair(byDescriptor, attr, byName, attr))
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{servicePrincipalObjectIDEnv}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicePrincipalDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicePrincipalDataByDescriptor(objectID),
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
			{
				Config:             hclServicePrincipalDataByDescriptor(objectID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclServicePrincipalDataByDescriptor(objectID string) string {
	return fmt.Sprintf(`
resource "betterado_service_principal" "test" {
  origin_id = %q
}

data "betterado_service_principal" "by_name" {
  display_name = betterado_service_principal.test.display_name
}

data "betterado_service_principal" "by_descriptor" {
  descriptor = betterado_service_principal.test.descriptor
}
`, objectID)
}
