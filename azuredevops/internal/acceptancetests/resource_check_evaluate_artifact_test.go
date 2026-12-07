//go:build (all || resource_check_evaluate_artifact || data_check_evaluate_artifact) && !exclude_resource_check_evaluate_artifact

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const checkEvaluateArtifactDefinitionID = "1b4fdd02-b979-480d-9a7e-0b7af7fe471f"

const checkEvaluateArtifactPolicyOne = `allowlist = {
  "registry.contoso.example"
}

checkregistries[errors] {
  resourceUri := values[index].image.resourceUri
  registry := fetchRegistry(resourceUri)
  not allowlist[registry]
  errors := sprintf("%s: source registry not permitted", [resourceUri])
}

fetchRegistry(uri) = reg {
  out := regex.find_n("//.*/", uri, 1)
  reg = trim(out[0], "/")
}
`

const checkEvaluateArtifactPolicyTwo = `forbiddenPorts = {
  "22"
}

checkExposedPorts[errors] {
  layerInfos := values[index].image.image.layerInfo
  layerInfos[x].directive == "EXPOSE"
  ports := layerInfos[x].arguments
  forbiddenPorts[ports]
  errors := sprintf("image exposes forbidden port %s", [ports])
}
`

func TestAccCheckEvaluateArtifact_lifecycle(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	registryName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	node := "betterado_check_evaluate_artifact.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_evaluate_artifact"),
		Steps: []resource.TestStep{
			{
				Config: hclCheckEvaluateArtifact(projectID, registryName, displayName, checkEvaluateArtifactPolicyOne, 1440),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "display_name", displayName),
					resource.TestCheckResourceAttr(node, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttr(node, "policy_content", checkEvaluateArtifactPolicyOne),
					resource.TestCheckResourceAttr(node, "timeout", "1440"),
					checkTaskLiveInputs(node, checkEvaluateArtifactDefinitionID,
						map[string]string{"PolicyContent": checkEvaluateArtifactPolicyOne},
						map[string]interface{}{"displayName": displayName}),
					checkTaskLiveEvidence("acceptance-resource-check-evaluate-artifact", node),
				),
			},
			{
				Config:             hclCheckEvaluateArtifact(projectID, registryName, displayName, checkEvaluateArtifactPolicyOne, 1440),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclCheckEvaluateArtifact(projectID, registryName, renamed, checkEvaluateArtifactPolicyTwo, 300),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "display_name", renamed),
					resource.TestCheckResourceAttr(node, "policy_content", checkEvaluateArtifactPolicyTwo),
					resource.TestCheckResourceAttr(node, "timeout", "300"),
					checkTaskLiveInputs(node, checkEvaluateArtifactDefinitionID,
						map[string]string{"PolicyContent": checkEvaluateArtifactPolicyTwo},
						map[string]interface{}{"displayName": renamed}),
					checkTaskLiveTimeout(node, 300),
				),
			},
			{
				Config:             hclCheckEvaluateArtifact(projectID, registryName, renamed, checkEvaluateArtifactPolicyTwo, 300),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: checkTaskImportID(node),
			},
		},
	})
}

func hclCheckEvaluateArtifact(projectID, registryName, displayName, policy string, timeout int) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_dockerregistry" "test" {
  project_id            = %[1]q
  service_endpoint_name = %[2]q
  docker_username       = "testuser"
  docker_email          = "test@contoso.example"
  docker_password       = "testpassword"
  registry_type         = "DockerHub"
}

resource "betterado_check_evaluate_artifact" "test" {
  project_id           = %[1]q
  target_resource_id   = betterado_serviceendpoint_dockerregistry.test.id
  target_resource_type = "endpoint"
  display_name         = %[3]q
  policy_content       = %[4]q
  timeout              = %[5]d
}
`, projectID, registryName, displayName, policy, timeout)
}
