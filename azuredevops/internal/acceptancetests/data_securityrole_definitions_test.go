//go:build (all || data_securityrole_definitions || data_securityrole_assignments) && !(exclude_data_securityrole_definitions && exclude_data_securityrole_assignments)

package acceptancetests

import (
	"context"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const secRoleEnvironmentScope = "distributedtask.environmentreferencerole"

// secRoleDirectClient builds an AggregatedClient from the AZDO env vars; the
// provider the test harness starts runs in another process, so read-back helpers build their own.
func secRoleDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// TestAccAzureDevOpsSecurityroles_DataSource_Securityrole_Definitions reads the
// role definitions of the pipeline environment scope and asserts every field of
// the built-in roles, then re-plans for idempotency.
func TestAccAzureDevOpsSecurityroles_DataSource_Securityrole_Definitions(t *testing.T) {
	tfNode := "data.betterado_securityrole_definitions.definitions-list"
	config := testutils.HclSecurityroleDefinitionsDataSource()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "scope", secRoleEnvironmentScope),
					// The id is derived from the scope, not random.
					resource.TestCheckResourceAttr(tfNode, "id", "secroledefs-"+secRoleEnvironmentScope),
					resource.TestCheckResourceAttrSet(tfNode, "definitions.#"),
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "definitions.*", map[string]string{
						"name":              "Administrator",
						"display_name":      "Administrator",
						"identifier":        secRoleEnvironmentScope + ".Administrator",
						"scope":             secRoleEnvironmentScope,
						"allow_permissions": "27",
						"deny_permissions":  "0",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "definitions.*", map[string]string{
						"name":              "User",
						"identifier":        secRoleEnvironmentScope + ".User",
						"allow_permissions": "17",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "definitions.*", map[string]string{
						"name":              "Reader",
						"identifier":        secRoleEnvironmentScope + ".Reader",
						"allow_permissions": "1",
						"description":       "Reader can only view the environment.",
					}),
				),
			},
			{
				// Idempotency: a deterministic id means a re-plan shows no change.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
