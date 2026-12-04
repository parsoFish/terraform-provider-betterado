package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// svcEpRunPipelineExtensionEnv names the variable an operator sets when the
// marketplace extension that contributes the Run Pipeline endpoint type
// (azdoapi) is installed in the organisation under test.
const svcEpRunPipelineExtensionEnv = "AZDO_TEST_RUNPIPELINE_EXTENSION"

func TestAccServiceEndpointRunPipeline_Defaults(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpRunPipelineExtensionEnv, "azdoapi")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_runpipeline"
	tfSvcEpNode := resourceType + ".serviceendpoint"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_PERSONAL_ACCESS_TOKEN"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceEndpointRunPipeline(serviceEndpointName, "test_token_simple", "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointRunPipeline_PersonalTokenBasic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpRunPipelineExtensionEnv, "azdoapi")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_runpipeline"
	tfSvcEpNode := resourceType + ".serviceendpoint"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_PERSONAL_ACCESS_TOKEN"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceEndpointRunPipeline(serviceEndpointName, "test_token_basic", "Managed by Terraform", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
		},
	})
}

// validates that an apply followed by another apply (i.e., resource update) will be reflected in AzDO and the
// underlying terraform state.
func TestAccServiceEndpointRunPipeline_PersonalTokenUpdate(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpRunPipelineExtensionEnv, "azdoapi")
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := "Manage by Terraform Update"
	organization := "example"

	resourceType := "betterado_serviceendpoint_runpipeline"
	tfSvcEpNode := resourceType + ".serviceendpoint"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_PERSONAL_ACCESS_TOKEN"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceEndpointRunPipeline(serviceEndpointNameFirst, "test_token_basic", "Managed by Terraform", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "organization_name", organization),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
				),
			}, {
				Config: hclServiceEndpointRunPipeline(serviceEndpointNameSecond, "test_token_update", description, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "organization_name", organization),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
				),
			},
		},
	})
}

// TestAccServiceEndpointRunPipeline_importAndDataSource covers import and the
// betterado_serviceendpoint_runpipeline data source in the shared fixture
// project: apply, idempotency, update, the data source by ID and by name, then
// import by project ID and by project name (the token is write-only).
func TestAccServiceEndpointRunPipeline_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpRunPipelineExtensionEnv, "azdoapi")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_runpipeline"
	node := resourceType + ".serviceendpoint"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclServiceEndpointRunPipeline(name, "first_token", "first description", "")
	updated := hclServiceEndpointRunPipeline(updatedName, "second_token", "second description", hclServiceEndpointRunPipelineDataSources())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_PERSONAL_ACCESS_TOKEN"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "organization_name", "example"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-runpipeline", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "organization_name", "example"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "organization_name", "example"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"auth_personal.#", "auth_personal.0.%", "auth_personal.0.personal_access_token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"auth_personal.#", "auth_personal.0.%", "auth_personal.0.personal_access_token"},
			},
		},
	})
}

// hclServiceEndpointRunPipeline returns HCL for a Run Pipeline endpoint in the
// shared fixture project; extra is appended as given. An empty description
// leaves the attribute to its default.
func hclServiceEndpointRunPipeline(serviceEndpointName, accessToken, description, extra string) string {
	descriptionLine := ""
	if description != "" {
		descriptionLine = fmt.Sprintf("description           = %q", description)
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[4]q
}

resource "betterado_serviceendpoint_runpipeline" "serviceendpoint" {
  project_id            = data.betterado_project.test.id
  organization_name     = "example"
  service_endpoint_name = %[1]q
  %[3]s
  auth_personal {
    personal_access_token = %[2]q
  }
}
%[5]s`, serviceEndpointName, accessToken, descriptionLine, SharedFixtureProjectName, extra)
}

func hclServiceEndpointRunPipelineDataSources() string {
	return `
data "betterado_serviceendpoint_runpipeline" "by_id" {
  project_id          = betterado_serviceendpoint_runpipeline.serviceendpoint.project_id
  service_endpoint_id = betterado_serviceendpoint_runpipeline.serviceendpoint.id
}

data "betterado_serviceendpoint_runpipeline" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_runpipeline.serviceendpoint.service_endpoint_name
}
`
}
