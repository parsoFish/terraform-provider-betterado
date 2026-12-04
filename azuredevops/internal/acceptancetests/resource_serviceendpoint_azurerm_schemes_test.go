//go:build (all || resource_serviceendpoint_azurerm) && !exclude_resource_serviceendpoint_azurerm

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	azureRMResourceType = "betterado_serviceendpoint_azurerm"
	azureRMTestNode     = azureRMResourceType + ".test"
	// The connection fields are stored unverified, so any well-formed value does; a
	// fresh GUID per test keeps runs apart.
	azureRMFakeCertificate = "-----BEGIN CERTIFICATE-----\nMIIBszCCARwCCQDfake\n-----END CERTIFICATE-----\n-----BEGIN PRIVATE KEY-----\nMIIBVQIBADANfake\n-----END PRIVATE KEY-----"
	azureRMFakePublish     = `<publishData><publishProfile profileName="x - Web Deploy" publishMethod="MSDeploy" publishUrl="x.scm.azurewebsites.net:443" userName="$x" userPWD="fake" /></publishData>`
)

// azureRMLifecycleSteps is the shape every scheme test follows: apply and read back, an
// idempotent re-plan, an update, and an import that must round-trip every attribute but
// the secrets the service never returns.
func azureRMLifecycleSteps(configFirst, configSecond string, checksFirst, checksSecond []resource.TestCheckFunc, importIgnore []string) []resource.TestStep {
	return []resource.TestStep{
		{
			Config: configFirst,
			Check:  resource.ComposeTestCheckFunc(append(checksFirst, captureServiceEndpointAzureRMEvidence(azureRMTestNode))...),
		},
		{
			// idempotency: re-plan must produce no diff
			Config:             configFirst,
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
		{
			Config: configSecond,
			Check:  resource.ComposeTestCheckFunc(checksSecond...),
		},
		{
			Config:             configSecond,
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
		{
			ResourceName:            azureRMTestNode,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateIdFunc:       azureRMImportStateID(azureRMTestNode),
			ImportStateVerifyIgnore: importIgnore,
		},
	}
}

func azureRMScheme(name, scheme string) []resource.TestCheckFunc {
	return []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(azureRMTestNode, "service_endpoint_name", name),
		resource.TestCheckResourceAttr(azureRMTestNode, "service_endpoint_authentication_scheme", scheme),
		resource.TestCheckResourceAttrSet(azureRMTestNode, "project_id"),
		resource.TestCheckResourceAttrSet(azureRMTestNode, "azurerm_spn_tenantid"),
	}
}

func TestAccServiceEndpointAzureRm_ManagedServiceIdentity(t *testing.T) {
	nameFirst, nameSecond := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	tenant := uuid.New().String()
	subscription := uuid.New().String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: azureRMLifecycleSteps(
			hclAzureRMManagedIdentity(nameFirst, tenant, subscription, "first description"),
			hclAzureRMManagedIdentity(nameSecond, tenant, subscription, "second description"),
			append(
				azureRMScheme(nameFirst, "ManagedServiceIdentity"),
				resource.TestCheckResourceAttr(azureRMTestNode, "description", "first description"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_subscription_id", subscription),
				resource.TestCheckResourceAttr(azureRMTestNode, "scope_level", "Subscription"),
			),
			append(
				azureRMScheme(nameSecond, "ManagedServiceIdentity"),
				resource.TestCheckResourceAttr(azureRMTestNode, "description", "second description"),
			),
			nil,
		),
	})
}

func hclAzureRMManagedIdentity(name, tenant, subscription, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                             = data.betterado_project.test.id
  service_endpoint_name                  = %[2]q
  description                            = %[5]q
  service_endpoint_authentication_scheme = "ManagedServiceIdentity"
  azurerm_spn_tenantid                   = %[3]q
  azurerm_subscription_id                = %[4]q
  azurerm_subscription_name              = "Subscription"
}
`, SharedFixtureProjectName, name, tenant, subscription, description)
}

func TestAccServiceEndpointAzureRm_WorkloadIdentityFederationManual(t *testing.T) {
	nameFirst, nameSecond := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	tenant := uuid.New().String()
	subscription := uuid.New().String()
	spnFirst, spnSecond := uuid.New().String(), uuid.New().String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: azureRMLifecycleSteps(
			hclAzureRMWorkloadIdentity(nameFirst, tenant, subscription, spnFirst),
			hclAzureRMWorkloadIdentity(nameSecond, tenant, subscription, spnSecond),
			append(
				azureRMScheme(nameFirst, "WorkloadIdentityFederation"),
				resource.TestCheckResourceAttr(azureRMTestNode, "credentials.0.serviceprincipalid", spnFirst),
				resource.TestCheckResourceAttr(azureRMTestNode, "service_principal_id", spnFirst),
				resource.TestCheckResourceAttr(azureRMTestNode, "creation_mode", "Manual"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "workload_identity_federation_issuer"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "workload_identity_federation_subject"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "workload_identity_federation_issuer_type"),
			),
			append(
				azureRMScheme(nameSecond, "WorkloadIdentityFederation"),
				resource.TestCheckResourceAttr(azureRMTestNode, "credentials.0.serviceprincipalid", spnSecond),
				resource.TestCheckResourceAttr(azureRMTestNode, "service_principal_id", spnSecond),
			),
			nil,
		),
	})
}

func hclAzureRMWorkloadIdentity(name, tenant, subscription, servicePrincipalID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                             = data.betterado_project.test.id
  service_endpoint_name                  = %[2]q
  service_endpoint_authentication_scheme = "WorkloadIdentityFederation"
  azurerm_spn_tenantid                   = %[3]q
  azurerm_subscription_id                = %[4]q
  azurerm_subscription_name              = "Subscription"
  credentials {
    serviceprincipalid = %[5]q
  }
}
`, SharedFixtureProjectName, name, tenant, subscription, servicePrincipalID)
}

func TestAccServiceEndpointAzureRm_ManagementGroup(t *testing.T) {
	nameFirst, nameSecond := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	tenant := uuid.New().String()
	spn, key := uuid.New().String(), uuid.New().String()
	groupID := "mg-" + uuid.New().String()[:8]

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: azureRMLifecycleSteps(
			hclAzureRMManagementGroup(nameFirst, tenant, spn, key, groupID, "Management group one"),
			hclAzureRMManagementGroup(nameSecond, tenant, spn, key, groupID, "Management group two"),
			append(
				azureRMScheme(nameFirst, "ServicePrincipal"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_management_group_id", groupID),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_management_group_name", "Management group one"),
				resource.TestCheckResourceAttr(azureRMTestNode, "scope_level", "ManagementGroup"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_subscription_id", ""),
			),
			append(
				azureRMScheme(nameSecond, "ServicePrincipal"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_management_group_name", "Management group two"),
			),
			[]string{"credentials.0.serviceprincipalkey"},
		),
	})
}

func hclAzureRMManagementGroup(name, tenant, servicePrincipalID, key, groupID, groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                    = data.betterado_project.test.id
  service_endpoint_name         = %[2]q
  azurerm_spn_tenantid          = %[3]q
  azurerm_management_group_id   = %[6]q
  azurerm_management_group_name = %[7]q
  credentials {
    serviceprincipalid  = %[4]q
    serviceprincipalkey = %[5]q
  }
}
`, SharedFixtureProjectName, name, tenant, servicePrincipalID, key, groupID, groupName)
}

func TestAccServiceEndpointAzureRm_ServicePrincipalCertificate(t *testing.T) {
	nameFirst, nameSecond := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	tenant := uuid.New().String()
	subscription := uuid.New().String()
	spn := uuid.New().String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: azureRMLifecycleSteps(
			hclAzureRMCertificate(nameFirst, tenant, subscription, spn),
			hclAzureRMCertificate(nameSecond, tenant, subscription, spn),
			append(
				azureRMScheme(nameFirst, "ServicePrincipal"),
				resource.TestCheckResourceAttr(azureRMTestNode, "credentials.0.serviceprincipalid", spn),
				resource.TestCheckResourceAttr(azureRMTestNode, "creation_mode", "Manual"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "credentials.0.serviceprincipalcertificate"),
			),
			append(
				azureRMScheme(nameSecond, "ServicePrincipal"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "credentials.0.serviceprincipalcertificate"),
			),
			[]string{"credentials.0.serviceprincipalcertificate"},
		),
	})
}

func hclAzureRMCertificate(name, tenant, subscription, servicePrincipalID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                = data.betterado_project.test.id
  service_endpoint_name     = %[2]q
  azurerm_spn_tenantid      = %[3]q
  azurerm_subscription_id   = %[4]q
  azurerm_subscription_name = "Subscription"
  credentials {
    serviceprincipalid          = %[5]q
    serviceprincipalcertificate = %[6]q
  }
}
`, SharedFixtureProjectName, name, tenant, subscription, servicePrincipalID, azureRMFakeCertificate)
}

// azureRMPublishProfileEnv names what the PublishProfile scheme needs from a real Azure
// subscription: the service validates the profile against the web app it belongs to when
// the connection is saved, so the lifecycle test needs a real one. The tenant and the
// subscription name are the variables the Automatic scheme test already uses; the
// subscription id is the one inside the web app's resource id.
var azureRMPublishProfileEnv = []string{
	"AZDO_TEST_AZURERM_TENANT_ID", "AZDO_TEST_AZURERM_SUBSCRIPTION_NAME",
	"AZDO_TEST_AZURERM_PUBLISH_PROFILE", "AZDO_TEST_AZURERM_WEBAPP_RESOURCE_ID",
}

// TestAccServiceEndpointAzureRm_PublishProfile runs the full lifecycle of the PublishProfile
// scheme. The service checks a publish profile against Azure when the connection is saved,
// so it needs a real profile, its tenant and subscription and the web app's resource id;
// without them it skips. The failure path is covered live by
// TestAccServiceEndpointAzureRm_PublishProfile_failedOperationIsAnError.
func TestAccServiceEndpointAzureRm_PublishProfile(t *testing.T) {
	var missing []string
	env := map[string]string{}
	for _, name := range azureRMPublishProfileEnv {
		v := os.Getenv(name)
		if v == "" {
			missing = append(missing, name)
		}
		env[name] = v
	}
	if len(missing) > 0 {
		t.Skipf("a publish profile is validated against a real web app: %v not set", missing)
	}
	nameFirst, nameSecond := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	tenant, subscriptionName := env["AZDO_TEST_AZURERM_TENANT_ID"], env["AZDO_TEST_AZURERM_SUBSCRIPTION_NAME"]
	profile, resourceID := env["AZDO_TEST_AZURERM_PUBLISH_PROFILE"], env["AZDO_TEST_AZURERM_WEBAPP_RESOURCE_ID"]

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: azureRMLifecycleSteps(
			hclAzureRMPublishProfile(nameFirst, tenant, subscriptionName, resourceID, profile),
			hclAzureRMPublishProfile(nameSecond, tenant, subscriptionName, resourceID, profile),
			append(
				azureRMScheme(nameFirst, "PublishProfile"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "publish_profile"),
				resource.TestCheckResourceAttr(azureRMTestNode, "resource_id", resourceID),
			),
			append(
				azureRMScheme(nameSecond, "PublishProfile"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "publish_profile"),
			),
			[]string{"publish_profile"},
		),
	})
}

// TestAccServiceEndpointAzureRm_PublishProfile_failedOperationIsAnError sends a publish
// profile and a tenant the service cannot validate. The service stores the connection and
// then reports a failed operation status; the provider must fail the apply with the
// service's message (the connection is tainted, not orphaned), a second apply must replace
// the tainted connection, and when the test ends nothing may be left in the project.
func TestAccServiceEndpointAzureRm_PublishProfile_failedOperationIsAnError(t *testing.T) {
	name := testutils.GenerateResourceName()
	subscription := uuid.New().String()
	config := hclAzureRMPublishProfile(name, uuid.New().String(), "Subscription",
		"/subscriptions/"+subscription+"/resourceGroups/rg/providers/Microsoft.Web/sites/"+name, azureRMFakePublish)
	failed := svcEpFailedOperationRegexp("HandleMsalServiceExceptionFromRefreshTokenUse: Failed to obtain an access token")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpNamedGoneEventually(name),
		Steps: []resource.TestStep{
			{Config: config, ExpectError: failed},
			{
				PreConfig: requireSvcEpListedAfterFailure(t, name),
				// the first apply stored the connection: it is tainted, so the plan replaces it
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(azureRMTestNode, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				ExpectError: failed,
			},
		},
	})
}

func hclAzureRMPublishProfile(name, tenant, subscriptionName, resourceID, publishProfile string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                             = data.betterado_project.test.id
  service_endpoint_name                  = %[2]q
  service_endpoint_authentication_scheme = "PublishProfile"
  azurerm_spn_tenantid                   = %[3]q
  azurerm_subscription_name              = %[4]q
  resource_id                            = %[5]q
  publish_profile                        = %[6]q
}
`, SharedFixtureProjectName, name, tenant, subscriptionName, resourceID, publishProfile)
}

func TestAccServiceEndpointAzureRm_MLWorkspace(t *testing.T) {
	nameFirst, nameSecond := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	tenant := uuid.New().String()
	subscription := uuid.New().String()
	spn, key := uuid.New().String(), uuid.New().String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: azureRMLifecycleSteps(
			hclAzureRMMLWorkspace(nameFirst, tenant, subscription, spn, key, "ml-workspace-one", "westeurope"),
			hclAzureRMMLWorkspace(nameSecond, tenant, subscription, spn, key, "ml-workspace-two", "northeurope"),
			append(
				azureRMScheme(nameFirst, "ServicePrincipal"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_ml_workspace_name", "ml-workspace-one"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_ml_workspace_location", "westeurope"),
				resource.TestCheckResourceAttr(azureRMTestNode, "resource_group", "rg-ml"),
				resource.TestCheckResourceAttr(azureRMTestNode, "scope_level", "AzureMLWorkspace"),
			),
			append(
				azureRMScheme(nameSecond, "ServicePrincipal"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_ml_workspace_name", "ml-workspace-two"),
				resource.TestCheckResourceAttr(azureRMTestNode, "azurerm_ml_workspace_location", "northeurope"),
			),
			[]string{"credentials.0.serviceprincipalkey"},
		),
	})
}

func hclAzureRMMLWorkspace(name, tenant, subscription, servicePrincipalID, key, workspace, location string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                    = data.betterado_project.test.id
  service_endpoint_name         = %[2]q
  azurerm_spn_tenantid          = %[3]q
  azurerm_subscription_id       = %[4]q
  azurerm_subscription_name     = "Subscription"
  resource_group                = "rg-ml"
  azurerm_ml_workspace_name     = %[7]q
  azurerm_ml_workspace_location = %[8]q
  credentials {
    serviceprincipalid  = %[5]q
    serviceprincipalkey = %[6]q
  }
}
`, SharedFixtureProjectName, name, tenant, subscription, servicePrincipalID, key, workspace, location)
}

// TestAccServiceEndpointAzureRm_FeaturesValidate proves `features { validate }` is honoured:
// with validate = false the connection is not tested; with validate = true it is, and a
// connection the service cannot authenticate fails the apply.
func TestAccServiceEndpointAzureRm_FeaturesValidate(t *testing.T) {
	name := testutils.GenerateResourceName()
	tenant := uuid.New().String()
	subscription := uuid.New().String()
	spn, key := uuid.New().String(), uuid.New().String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclAzureRMValidate(name, tenant, subscription, spn, key, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(azureRMTestNode, "features.0.validate", "false"),
				),
			},
			{
				Config:      hclAzureRMValidate(name, tenant, subscription, spn, key, true),
				ExpectError: regexp.MustCompile(`Service endpoint validation failed`),
			},
		},
	})
}

func hclAzureRMValidate(name, tenant, subscription, servicePrincipalID, key string, validate bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                = data.betterado_project.test.id
  service_endpoint_name     = %[2]q
  azurerm_spn_tenantid      = %[3]q
  azurerm_subscription_id   = %[4]q
  azurerm_subscription_name = "Subscription"
  credentials {
    serviceprincipalid  = %[5]q
    serviceprincipalkey = %[6]q
  }
  features {
    validate = %[7]t
  }
}
`, SharedFixtureProjectName, name, tenant, subscription, servicePrincipalID, key, validate)
}

// TestAccServiceEndpointAzureRm_Automatic creates a connection the service provisions itself
// (a service principal and its role assignment) from an on-behalf-of access token. It needs
// an Entra tenant and a token minted for it, so it runs only when they are supplied:
// AZDO_TEST_AZURERM_TENANT_ID, AZDO_TEST_AZURERM_SUBSCRIPTION_ID, AZDO_TEST_AZURERM_SUBSCRIPTION_NAME
// and AZDO_TEST_AZURERM_ACCESS_TOKEN.
func TestAccServiceEndpointAzureRm_Automatic(t *testing.T) {
	var missing []string
	env := map[string]string{}
	for _, name := range []string{
		"AZDO_TEST_AZURERM_TENANT_ID", "AZDO_TEST_AZURERM_SUBSCRIPTION_ID",
		"AZDO_TEST_AZURERM_SUBSCRIPTION_NAME", "AZDO_TEST_AZURERM_ACCESS_TOKEN",
	} {
		v := os.Getenv(name)
		if v == "" {
			missing = append(missing, name)
		}
		env[name] = v
	}
	if len(missing) > 0 {
		t.Skipf("automatic service principal creation needs an Entra tenant: %v not set", missing)
	}
	nameFirst, nameSecond := testutils.GenerateResourceName(), testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: azureRMLifecycleSteps(
			hclAzureRMAutomatic(nameFirst, env, "Reader"),
			hclAzureRMAutomatic(nameSecond, env, "Contributor"),
			append(
				azureRMScheme(nameFirst, "ServicePrincipal"),
				resource.TestCheckResourceAttr(azureRMTestNode, "creation_mode", "Automatic"),
				resource.TestCheckResourceAttr(azureRMTestNode, "role", "Reader"),
				resource.TestCheckResourceAttr(azureRMTestNode, "obo_authorization", "true"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "app_object_id"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "spn_object_id"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "az_spn_role_assignment_id"),
				resource.TestCheckResourceAttrSet(azureRMTestNode, "az_spn_role_permissions"),
			),
			append(
				azureRMScheme(nameSecond, "ServicePrincipal"),
				resource.TestCheckResourceAttr(azureRMTestNode, "role", "Contributor"),
			),
			[]string{"access_token", "access_token_fetching_method", "role", "obo_authorization"},
		),
	})
}

func hclAzureRMAutomatic(name string, env map[string]string, role string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                   = data.betterado_project.test.id
  service_endpoint_name        = %[2]q
  azurerm_spn_tenantid         = %[3]q
  azurerm_subscription_id      = %[4]q
  azurerm_subscription_name    = %[5]q
  role                         = %[7]q
  access_token                 = %[6]q
  access_token_fetching_method = "OBO"
  obo_authorization            = true
}
`, SharedFixtureProjectName, name, env["AZDO_TEST_AZURERM_TENANT_ID"], env["AZDO_TEST_AZURERM_SUBSCRIPTION_ID"],
		env["AZDO_TEST_AZURERM_SUBSCRIPTION_NAME"], env["AZDO_TEST_AZURERM_ACCESS_TOKEN"], role)
}
