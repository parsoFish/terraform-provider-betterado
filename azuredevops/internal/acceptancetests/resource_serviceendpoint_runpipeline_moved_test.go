package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointRunPipeline_movedFromAzureDevOps creates a service connection with
// betterado_serviceendpoint_azuredevops of the released provider 2.0.2, then moves it to
// betterado_serviceendpoint_runpipeline with a `moved` block under the built provider: the plan is a
// move with no replacement and no change (organization_name is derived from org_url and the token moves
// into auth_personal), and the next plan is empty. It skips as the other run pipeline tests do, when
// the extension that contributes the azdoapi endpoint type is not declared installed.
func TestAccServiceEndpointRunPipeline_movedFromAzureDevOps(t *testing.T) {
	testutils.LockSharedObjects(t)
	requireSvcEpExtensionEnv(t, svcEpRunPipelineExtensionEnv, "azdoapi")
	statemoveUseRegistryAddress(t)
	name := testutils.GenerateResourceName()
	const (
		oldType = "betterado_serviceendpoint_azuredevops"
		newType = "betterado_serviceendpoint_runpipeline"
	)
	newNode := newType + ".serviceendpoint"
	moved := hclServiceEndpointRunPipeline(name, "test_token_moved", "", "") + statemoveBlock(oldType, newType, "serviceendpoint")

	resource.Test(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_8_0)},
		PreCheck:               func() { testutils.PreCheck(t, &[]string{"AZDO_PERSONAL_ACCESS_TOKEN"}) },
		CheckDestroy:           checkSvcEpGoneEventually(newType),
		Steps: []resource.TestStep{
			{
				ExternalProviders: statemoveReleasedProvider(),
				Config:            hclServiceEndpointAzureDevOpsRelease202(name, "test_token_moved"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(oldType+".serviceendpoint", "service_endpoint_name", name),
					testutils.CheckServiceEndpointExistsWithName(oldType+".serviceendpoint", name),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				ConfigPlanChecks:         statemoveMovedPlanChecks(oldType, newType, "serviceendpoint"),
				Check: resource.ComposeTestCheckFunc(
					statemoveHasNoResourceOfType(oldType),
					resource.TestCheckResourceAttr(newNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(newNode, "organization_name", "example"),
					resource.TestCheckResourceAttr(newNode, "auth_personal.#", "1"),
					testutils.CheckServiceEndpointExistsWithName(newNode, name),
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

// hclServiceEndpointAzureDevOpsRelease202 is the configuration of the removed
// betterado_serviceendpoint_azuredevops, as 2.0.2 accepts it, in the shared fixture project.
func hclServiceEndpointAzureDevOpsRelease202(name, accessToken string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_azuredevops" "serviceendpoint" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  org_url               = "https://dev.azure.com/example"
  release_api_url       = "https://vsrm.dev.azure.com/example"
  personal_access_token = %[2]q
}
`, name, accessToken, SharedFixtureProjectName)
}
