//go:build (all || data_extension_scopes) && !exclude_data_extension_scopes

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The extension scopes routes answer a PAT with 401 (route served, authentication
// differs: they need an extension app token), so these tests run only when the
// operator names an extension and supplies credentials that may read it.
const (
	dataExtensionScopesIDEnv   = "AZDO_TEST_EXTENSION_SCOPES_ID"
	dataExtensionScopesNameEnv = "AZDO_TEST_EXTENSION_SCOPES_NAME"
)

func TestAccDataExtensionScopes_byID(t *testing.T) {
	extensionID := os.Getenv(dataExtensionScopesIDEnv)
	if extensionID == "" {
		t.Skip("Skip test: " + dataExtensionScopesIDEnv + " not set (the ExtensionScopes route needs an extension app token, a PAT answers 401)")
	}
	ds := "data.betterado_extension_scopes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataExtensionScopesByID(extensionID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", extensionID),
					resource.TestCheckResourceAttr(ds, "extension_id", extensionID),
					resource.TestCheckResourceAttrSet(ds, "scopes.#"),
					resource.TestCheckResourceAttrSet(ds, "scopes.0.value"),
					resource.TestCheckResourceAttrSet(ds, "scopes.0.title"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataExtensionScopesByID(extensionID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDataExtensionScopes_byName(t *testing.T) {
	name := os.Getenv(dataExtensionScopesNameEnv)
	if name == "" {
		t.Skip("Skip test: " + dataExtensionScopesNameEnv + " not set (publisher/extension/version; the ExtensionScopesByName route needs an extension app token, a PAT answers 401)")
	}
	parts := strings.Split(name, "/")
	if len(parts) != 3 {
		t.Fatalf("%s must be publisher/extension/version, got %q", dataExtensionScopesNameEnv, name)
	}
	ds := "data.betterado_extension_scopes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataExtensionScopesByName(parts[0], parts[1], parts[2]),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", name),
					resource.TestCheckResourceAttr(ds, "publisher_name", parts[0]),
					resource.TestCheckResourceAttr(ds, "extension_name", parts[1]),
					resource.TestCheckResourceAttr(ds, "version", parts[2]),
					resource.TestCheckResourceAttrSet(ds, "scopes.#"),
					resource.TestCheckResourceAttrSet(ds, "scopes.0.value"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataExtensionScopesByName(parts[0], parts[1], parts[2]),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataExtensionScopesByID(extensionID string) string {
	return fmt.Sprintf(`
data "betterado_extension_scopes" "test" {
  extension_id = %q
}
`, extensionID)
}

func hclDataExtensionScopesByName(publisher, extension, version string) string {
	return fmt.Sprintf(`
data "betterado_extension_scopes" "test" {
  publisher_name = %q
  extension_name = %q
  version        = %q
}
`, publisher, extension, version)
}
