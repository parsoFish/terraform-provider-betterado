//go:build (all || resource_serviceendpoint_envelope) && !exclude_resource_serviceendpoint_envelope

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The envelope values below cannot be exercised with the personal access token
// and the organisation the shared acceptance run uses. Each test skips cleanly
// until the operator supplies what it needs:
//
//   - delete_service_principal: an Azure subscription the organisation can
//     create a service principal in (automatic creation mode), named by the
//     TEST_ARM_* variables the other Azure endpoint tests use.
//   - owner = "agentcloud": the service refuses it for a personal access token
//     ("Only service principal identity is allowed to perform this operation"),
//     so the run must authenticate as a service principal with agent-cloud
//     rights; AZDO_TEST_ENVELOPE_AGENTCLOUD_OWNER=1 says it does.
//   - service_management_reference: an organisation that persists Service Tree
//     IDs, with two IDs to switch between
//     (AZDO_TEST_SERVICE_MANAGEMENT_REFERENCE and
//     AZDO_TEST_SERVICE_MANAGEMENT_REFERENCE_UPDATE).

const (
	envelopeOptInAgentCloudVar        = "AZDO_TEST_ENVELOPE_AGENTCLOUD_OWNER"
	envelopeOptInServiceMgmtVar       = "AZDO_TEST_SERVICE_MANAGEMENT_REFERENCE"
	envelopeOptInServiceMgmtUpdateVar = "AZDO_TEST_SERVICE_MANAGEMENT_REFERENCE_UPDATE"
)

// envelopeOptInRequireEnv skips the test unless every variable is set.
func envelopeOptInRequireEnv(t *testing.T, vars ...string) {
	t.Helper()
	for _, v := range vars {
		if os.Getenv(v) == "" {
			t.Skipf("Skip test as `%s` is not set", v)
		}
	}
}

// envelopeOptInCheckAPI reads the endpoint behind a node from the API.
func envelopeOptInCheckAPI(node string, check func(ep *serviceendpoint.ServiceEndpoint) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ep, err := envelopeEndpoint(s, node)
		if err != nil {
			return err
		}
		return check(ep)
	}
}

// envelopeOptInProjectHCL is the shared fixture project every opt-in config reads.
func envelopeOptInProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// envelopeOptInDeleteSPSteps are the steps of a delete_service_principal test:
// set to true and read back, idempotency, an in-place update that keeps it, and
// an import, which cannot know the value and gives false.
func envelopeOptInDeleteSPSteps(node string, hcl func(extra string) string) []resource.TestStep {
	const withDeepDelete = "  delete_service_principal = true\n"
	return []resource.TestStep{
		{
			Config: hcl(withDeepDelete),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(node, "delete_service_principal", "true"),
				resource.TestCheckResourceAttr(node, "is_ready", "true"),
				resource.TestCheckResourceAttr(node, "is_disabled", "false"),
				envelopeCheckAgainstAPI(node, false),
			),
		},
		{Config: hcl(withDeepDelete), PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			Config: hcl(withDeepDelete + "  is_disabled = true\n"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
			},
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(node, "delete_service_principal", "true"),
				resource.TestCheckResourceAttr(node, "is_disabled", "true"),
				envelopeCheckAgainstAPI(node, true),
			),
		},
		{Config: hcl(withDeepDelete + "  is_disabled = true\n"), PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			ResourceName:      node,
			ImportState:       true,
			ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
			ImportStateVerify: true,
			// the flag is not stored by the service: the verify skips it and the check pins what import gives
			ImportStateVerifyIgnore: []string{"delete_service_principal"},
			ImportStateCheck: func(states []*terraform.InstanceState) error {
				if len(states) != 1 {
					return fmt.Errorf("import returned %d instances, want 1", len(states))
				}
				if got := states[0].Attributes["delete_service_principal"]; got != "false" {
					return fmt.Errorf("an imported endpoint has delete_service_principal=%q, want false", got)
				}
				return nil
			},
		},
	}
}

func envelopeOptInRequireAzureSubscription(t *testing.T) {
	t.Helper()
	envelopeOptInRequireEnv(t, "TEST_ARM_SUBSCRIPTION_ID", "TEST_ARM_SUBSCRIPTION_NAME", "TEST_ARM_TENANT_ID")
}

// envelopeOptInRequireAzureCR also needs the registry the azurecr endpoint points at.
func envelopeOptInRequireAzureCR(t *testing.T) {
	t.Helper()
	envelopeOptInRequireAzureSubscription(t)
	envelopeOptInRequireEnv(t, "TEST_ARM_RESOURCE_GROUP", "TEST_ARM_ACR_NAME")
}

// delete_service_principal on an azurerm endpoint created in automatic mode.
func TestAccServiceEndpointEnvelope_deleteServicePrincipalAzureRM(t *testing.T) {
	envelopeOptInRequireAzureSubscription(t)
	name := testutils.GenerateResourceName()
	hcl := func(extra string) string {
		return envelopeOptInProjectHCL() + fmt.Sprintf(`
resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                             = data.betterado_project.test.id
  service_endpoint_name                  = %q
  service_endpoint_authentication_scheme = "ServicePrincipal"
  azurerm_spn_tenantid                   = %q
  azurerm_subscription_id                = %q
  azurerm_subscription_name              = %q
%s
}`, name, os.Getenv("TEST_ARM_TENANT_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_NAME"), extra)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             envelopeCheckDestroy("betterado_serviceendpoint_azurerm"),
		Steps:                    envelopeOptInDeleteSPSteps("betterado_serviceendpoint_azurerm.test", hcl),
	})
}

// delete_service_principal on an azurecr endpoint.
func TestAccServiceEndpointEnvelope_deleteServicePrincipalAzureCR(t *testing.T) {
	envelopeOptInRequireAzureCR(t)
	name := testutils.GenerateResourceName()
	hcl := func(extra string) string {
		return envelopeOptInProjectHCL() + fmt.Sprintf(`
resource "betterado_serviceendpoint_azurecr" "test" {
  project_id                             = data.betterado_project.test.id
  service_endpoint_name                  = %q
  service_endpoint_authentication_scheme = "ServicePrincipal"
  azurecr_spn_tenantid                   = %q
  azurecr_subscription_id                = %q
  azurecr_subscription_name              = %q
  resource_group                         = %q
  azurecr_name                           = %q
%s
}`, name, os.Getenv("TEST_ARM_TENANT_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_NAME"),
			os.Getenv("TEST_ARM_RESOURCE_GROUP"), os.Getenv("TEST_ARM_ACR_NAME"), extra)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             envelopeCheckDestroy("betterado_serviceendpoint_azurecr"),
		Steps:                    envelopeOptInDeleteSPSteps("betterado_serviceendpoint_azurecr.test", hcl),
	})
}

// envelopeOptInGenericHCL is a generic endpoint in the shared fixture project with the given extra lines.
func envelopeOptInGenericHCL(name, extra string) string {
	return envelopeOptInProjectHCL() + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  server_url            = "https://some-server.example.com"
%s
}`, name, extra)
}

// owner = "agentcloud", the non-default value: created, updated in place on
// another attribute, imported, then switched back to library, which replaces it.
func TestAccServiceEndpointEnvelope_ownerAgentCloud(t *testing.T) {
	envelopeOptInRequireEnv(t, envelopeOptInAgentCloudVar)
	const node = "betterado_serviceendpoint_generic.test"
	name := testutils.GenerateResourceName()
	agentCloud := `  owner = "agentcloud"`
	checkOwner := func(want string) resource.TestCheckFunc {
		return envelopeOptInCheckAPI(node, func(ep *serviceendpoint.ServiceEndpoint) error {
			if ep.Owner == nil || !strings.EqualFold(*ep.Owner, want) {
				return fmt.Errorf("the API reports owner=%v, want %q", ep.Owner, want)
			}
			return nil
		})
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             envelopeCheckDestroy("betterado_serviceendpoint_generic"),
		Steps: []resource.TestStep{
			{
				Config: envelopeOptInGenericHCL(name, agentCloud),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "owner", "agentcloud"),
					resource.TestCheckResourceAttr(node, "is_ready", "true"),
					checkOwner("agentcloud"),
				),
			},
			{Config: envelopeOptInGenericHCL(name, agentCloud), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: envelopeOptInGenericHCL(name, agentCloud+"\n  is_disabled = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "owner", "agentcloud"),
					resource.TestCheckResourceAttr(node, "is_disabled", "true"),
					checkOwner("agentcloud"),
				),
			},
			{Config: envelopeOptInGenericHCL(name, agentCloud+"\n  is_disabled = true"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				// owner cannot change in place: switching it back is a replacement
				Config: envelopeOptInGenericHCL(name, `  owner = "library"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "owner", "library"),
					checkOwner("library"),
				),
			},
			{Config: envelopeOptInGenericHCL(name, `  owner = "library"`), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// service_management_reference: set to a Service Tree ID, read back from the
// service, changed in place, and imported.
func TestAccServiceEndpointEnvelope_serviceManagementReference(t *testing.T) {
	envelopeOptInRequireEnv(t, envelopeOptInServiceMgmtVar, envelopeOptInServiceMgmtUpdateVar)
	const node = "betterado_serviceendpoint_generic.test"
	name := testutils.GenerateResourceName()
	first := os.Getenv(envelopeOptInServiceMgmtVar)
	second := os.Getenv(envelopeOptInServiceMgmtUpdateVar)
	hclWith := func(ref string) string {
		return envelopeOptInGenericHCL(name, fmt.Sprintf("  service_management_reference = %q", ref))
	}
	checkAPIRef := func(want string) resource.TestCheckFunc {
		return envelopeOptInCheckAPI(node, func(ep *serviceendpoint.ServiceEndpoint) error {
			if ep.ServiceManagementReference == nil || *ep.ServiceManagementReference != want {
				return fmt.Errorf("the API reports serviceManagementReference=%v, want %q", ep.ServiceManagementReference, want)
			}
			return nil
		})
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             envelopeCheckDestroy("betterado_serviceendpoint_generic"),
		Steps: []resource.TestStep{
			{
				Config: hclWith(first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_management_reference", first),
					checkAPIRef(first),
				),
			},
			{Config: hclWith(first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclWith(second),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_management_reference", second),
					checkAPIRef(second),
				),
			},
			{Config: hclWith(second), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	})
}
