//go:build (all || resource_extension) && !exclude_resource_extension

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccExtension_movedFromExtensionInstall installs the extension with betterado_extension_install
// of the released provider 2.0.2, then moves it to betterado_extension with a `moved` block under the
// built provider: the plan is a move with no replacement and no change, and the next plan is empty.
// It uses the extension, and has the skip conditions, of the other TestAccExtension tests.
func TestAccExtension_movedFromExtensionInstall(t *testing.T) {
	testutils.LockSharedObjects(t)
	statemoveUseRegistryAddress(t)
	old := hclExtensionInstallRelease202(extensionTestPublisher, extensionTestName)
	moved := hclExtensionBasic(extensionTestPublisher, extensionTestName) + statemoveBlock("betterado_extension_install", "betterado_extension", "test")

	resource.Test(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_8_0)},
		PreCheck:               extensionPreCheck(t),
		CheckDestroy:           checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				ExternalProviders: statemoveReleasedProvider(),
				Config:            old,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("betterado_extension_install.test", "id", extensionTestPublisher+"/"+extensionTestName),
					resource.TestCheckResourceAttr("betterado_extension_install.test", "disabled", "false"),
					resource.TestCheckResourceAttrSet("betterado_extension_install.test", "version"),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				ConfigPlanChecks:         statemoveMovedPlanChecks("betterado_extension_install", "betterado_extension", "test"),
				Check: resource.ComposeTestCheckFunc(
					statemoveHasNoResourceOfType("betterado_extension_install"),
					resource.TestCheckResourceAttr(extensionTestNode, "id", extensionTestPublisher+"/"+extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "publisher_id", extensionTestPublisher),
					resource.TestCheckResourceAttr(extensionTestNode, "extension_id", extensionTestName),
					resource.TestCheckResourceAttr(extensionTestNode, "disabled", "false"),
					checkExtensionExist(extensionTestName),
					checkExtensionAttributesSet(extensionTestNode),
					checkExtensionMatchesService(extensionTestNode),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				PlanOnly:                 true,
				ExpectNonEmptyPlan:       false,
			},
		},
	})
}

// hclExtensionInstallRelease202 is the configuration of the removed betterado_extension_install,
// as 2.0.2 accepts it.
func hclExtensionInstallRelease202(publisherID, extensionID string) string {
	return fmt.Sprintf(`
resource "betterado_extension_install" "test" {
  publisher_id = %q
  extension_id = %q
}`, publisherID, extensionID)
}
