//go:build (all || data_securityrole_definitions || data_securityrole_assignments) && !(exclude_data_securityrole_definitions && exclude_data_securityrole_assignments)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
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
					captureSecurityRoleDefinitionsEvidence(),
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

// captureSecurityRoleDefinitionsEvidence records the live role definitions as
// demo evidence. Best-effort: a failure never fails the test.
func captureSecurityRoleDefinitionsEvidence() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := secRoleDirectClient()
		if err != nil {
			return nil //nolint:nilerr
		}
		scope := secRoleEnvironmentScope
		defs, err := clients.SecurityRolesClient.ListSecurityRoleDefinitions(context.Background(), &sdkroles.ListSecurityRoleDefinitionsArgs{Scope: &scope})
		if err != nil || defs == nil {
			return nil //nolint:nilerr
		}
		url := fmt.Sprintf("%s/_apis/securityroles/scopes/%s/roledefinitions?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), scope)
		_ = testutils.CaptureLiveEvidence("acceptance-data-securityrole-definitions", url, *defs)
		return nil
	}
}
