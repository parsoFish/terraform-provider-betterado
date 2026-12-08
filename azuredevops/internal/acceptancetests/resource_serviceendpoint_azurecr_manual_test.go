//go:build (all || resource_serviceendpoint_azurecr) && !exclude_resource_serviceendpoint_azurecr

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpAzureCREvidenceLabel = "acceptance-resource-serviceendpoint-azurecr"

// azureCRFixture holds the throwaway Azure identifiers of one test. The
// connections are created manually, so the service stores them without calling
// Azure: nothing here has to exist.
type azureCRFixture struct {
	tenantID       string
	subscriptionID string
	principalID    string
	registryName   string
}

func newAzureCRFixture() azureCRFixture {
	return azureCRFixture{
		tenantID:       uuid.NewString(),
		subscriptionID: uuid.NewString(),
		principalID:    uuid.NewString(),
		registryName:   "acr" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12],
	}
}

// azureCRManualConfig describes one manual connection in the shared fixture project.
type azureCRManualConfig struct {
	name             string
	description      string
	resourceGroup    string // empty: the attribute is omitted
	subscriptionName string
	scheme           string // empty: the attribute is omitted (default ServicePrincipal)
	credentials      string // the body of the credentials block; empty: no block
	extra            string // data sources or other HCL appended
}

func (f azureCRFixture) hcl(c azureCRManualConfig) string {
	var b strings.Builder
	fmt.Fprintf(&b, "data %q %q {\n  name = %q\n}\n\n", "betterado_project", "test", SharedFixtureProjectName)
	fmt.Fprintf(&b, "resource %q %q {\n", "betterado_serviceendpoint_azurecr", "test")
	attributes := [][2]string{
		{"project_id", "data.betterado_project.test.id"},
		{"service_endpoint_name", fmt.Sprintf("%q", c.name)},
		{"azurecr_spn_tenantid", fmt.Sprintf("%q", f.tenantID)},
		{"azurecr_subscription_id", fmt.Sprintf("%q", f.subscriptionID)},
		{"azurecr_subscription_name", fmt.Sprintf("%q", c.subscriptionName)},
		{"azurecr_name", fmt.Sprintf("%q", f.registryName)},
	}
	if c.description != "" {
		attributes = append(attributes, [2]string{"description", fmt.Sprintf("%q", c.description)})
	}
	if c.resourceGroup != "" {
		attributes = append(attributes, [2]string{"resource_group", fmt.Sprintf("%q", c.resourceGroup)})
	}
	if c.scheme != "" {
		attributes = append(attributes, [2]string{"service_endpoint_authentication_scheme", fmt.Sprintf("%q", c.scheme)})
	}
	for _, attribute := range attributes {
		fmt.Fprintf(&b, "  %s = %s\n", attribute[0], attribute[1])
	}
	if c.credentials != "" {
		b.WriteString("  credentials {\n" + c.credentials + "  }\n")
	}
	b.WriteString("}\n")
	b.WriteString(c.extra)
	return b.String()
}

func (f azureCRFixture) keyCredentials(key string) string {
	return fmt.Sprintf("    serviceprincipalid  = %q\n    serviceprincipalkey = %q\n", f.principalID, key)
}

func (f azureCRFixture) federationCredentials() string {
	return fmt.Sprintf("    serviceprincipalid = %q\n", f.principalID)
}

func azureCRDataSources() string {
	return `
data "betterado_serviceendpoint_azurecr" "by_id" {
  project_id          = betterado_serviceendpoint_azurecr.test.project_id
  service_endpoint_id = betterado_serviceendpoint_azurecr.test.id
}

data "betterado_serviceendpoint_azurecr" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_azurecr.test.service_endpoint_name
}
`
}

// azureCRImportIgnore lists what the service never returns: the credentials block is
// write-only (the principal id comes back as service_principal_id).
var azureCRImportIgnore = []string{
	"credentials.#",
	"credentials.0.%",
	"credentials.0.serviceprincipalid",
	"credentials.0.serviceprincipalkey",
	"credentials.0.serviceprincipalcertificate",
}

// azureCRRealPrincipalEnv names what the ServicePrincipal test needs: a real
// service principal of a real Entra tenant. The service checks the key (or the
// certificate) of a ServicePrincipal connection against Entra when it is created,
// and refuses a made-up principal with "Service endpoint is not ready". The
// optional variables add the steps that rotate the key and switch to a
// certificate.
const (
	azureCRTenantEnv      = "AZDO_TEST_AZURECR_TENANT_ID"
	azureCRPrincipalEnv   = "AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_ID"
	azureCRKeyEnv         = "AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_KEY"
	azureCRSecondKeyEnv   = "AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_KEY_2"
	azureCRCertificateEnv = "AZDO_TEST_AZURECR_SERVICE_PRINCIPAL_CERTIFICATE"
)

// TestAccServiceEndpointAzureCR_manualServicePrincipal covers the manual
// service principal connection: credentials with a key, a non-default
// description and resource group, the computed values the service derives, the
// data source by ID and by name, a changed key and a switch to a certificate
// (when the optional second key and certificate are supplied) and a changed
// subscription (each replaces the connection: the service does not update the
// authorization data or the subscription of an Azure Container Registry
// connection), and import by project ID and by project name.
//
// It needs a real service principal (see azureCRRealPrincipalEnv) and skips
// without one. The expansion of the key and certificate, the replacement when
// they change and the state built from the write are covered by the unit tests
// of the resource (TestAzureCRExpand_Schemes, TestAzureCRCredentialsReplaceModifier,
// TestAzureCRCreate_BuildsStateFromTheWriteResponse); the data source by
// WorkloadIdentityFederation in TestAccServiceEndpointAzureCR_dataSource.
func TestAccServiceEndpointAzureCR_manualServicePrincipal(t *testing.T) {
	for _, v := range []string{azureCRTenantEnv, azureCRPrincipalEnv, azureCRKeyEnv} {
		if os.Getenv(v) == "" {
			t.Skipf("Skip test as `%s` is not set: the service validates the key of a ServicePrincipal connection against Entra", v)
		}
	}

	f := newAzureCRFixture()
	f.tenantID = os.Getenv(azureCRTenantEnv)
	f.principalID = os.Getenv(azureCRPrincipalEnv)
	name := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_azurecr"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"
	scope := fmt.Sprintf("/subscriptions/%s/resourceGroups/rg-first/providers/Microsoft.ContainerRegistry/registries/%s", f.subscriptionID, f.registryName)
	replaced := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(node, plancheck.ResourceActionDestroyBeforeCreate),
	}}

	// credentials is what the connection carries at the step being built.
	credentials := f.keyCredentials(os.Getenv(azureCRKeyEnv))
	manual := azureCRManualConfig{
		name: name, description: "first description", resourceGroup: "rg-first", subscriptionName: "first-sub",
		credentials: credentials,
	}
	first := f.hcl(manual)
	manual.extra = azureCRDataSources()
	withDataSources := f.hcl(manual)
	manual.extra = ""

	idempotent := func(config string) resource.TestStep {
		return resource.TestStep{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false}
	}
	steps := []resource.TestStep{
		{
			Config: first,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
				resource.TestCheckResourceAttr(node, "description", "first description"),
				resource.TestCheckResourceAttr(node, "service_endpoint_authentication_scheme", "ServicePrincipal"),
				resource.TestCheckResourceAttr(node, "azurecr_spn_tenantid", f.tenantID),
				resource.TestCheckResourceAttr(node, "azurecr_subscription_id", f.subscriptionID),
				resource.TestCheckResourceAttr(node, "azurecr_subscription_name", "first-sub"),
				resource.TestCheckResourceAttr(node, "azurecr_name", f.registryName),
				resource.TestCheckResourceAttr(node, "resource_group", "rg-first"),
				resource.TestCheckResourceAttr(node, "service_principal_id", f.principalID),
				resource.TestCheckResourceAttr(node, "credentials.0.serviceprincipalid", f.principalID),
				resource.TestCheckResourceAttr(node, "creation_mode", "Manual"),
				resource.TestCheckResourceAttr(node, "login_server", f.registryName+".azurecr.io"),
				resource.TestCheckResourceAttr(node, "registry_id", scope),
				resource.TestCheckResourceAttr(node, "authorization.scheme", "ServicePrincipal"),
				captureSvcEpEvidence(svcEpAzureCREvidenceLabel, node),
			),
		},
		idempotent(first),
		{
			Config: withDataSources,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
				resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
				resource.TestCheckResourceAttr(dsByID, "description", "first description"),
				resource.TestCheckResourceAttr(dsByID, "azurecr_name", f.registryName),
				resource.TestCheckResourceAttr(dsByID, "resource_group", "rg-first"),
				resource.TestCheckResourceAttr(dsByID, "azurecr_spn_tenantid", f.tenantID),
				resource.TestCheckResourceAttr(dsByID, "azurecr_subscription_name", "first-sub"),
				resource.TestCheckResourceAttr(dsByID, "service_principal_id", f.principalID),
				resource.TestCheckResourceAttr(dsByID, "service_endpoint_authentication_scheme", "ServicePrincipal"),
				resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
				resource.TestCheckResourceAttr(dsByName, "description", "first description"),
				resource.TestCheckResourceAttr(dsByName, "azurecr_name", f.registryName),
			),
		},
		idempotent(withDataSources),
	}

	if secondKey := os.Getenv(azureCRSecondKeyEnv); secondKey != "" {
		manual.credentials = f.keyCredentials(secondKey)
		rotatedKey := f.hcl(manual)
		steps = append(
			steps,
			resource.TestStep{
				Config:           rotatedKey,
				ConfigPlanChecks: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "credentials.0.serviceprincipalkey", secondKey),
					resource.TestCheckResourceAttr(node, "creation_mode", "Manual"),
				),
			},
			idempotent(rotatedKey),
		)
	}
	if certificate := os.Getenv(azureCRCertificateEnv); certificate != "" {
		manual.credentials = fmt.Sprintf("    serviceprincipalid          = %q\n    serviceprincipalcertificate = %q\n", f.principalID, certificate)
		withCertificate := f.hcl(manual)
		steps = append(
			steps,
			resource.TestStep{
				Config:           withCertificate,
				ConfigPlanChecks: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "credentials.0.serviceprincipalcertificate", certificate),
					resource.TestCheckResourceAttr(node, "creation_mode", "Manual"),
				),
			},
			idempotent(withCertificate),
		)
	}

	manual.subscriptionName = "second-sub"
	steps = append(
		steps,
		resource.TestStep{
			Config:           f.hcl(manual),
			ConfigPlanChecks: replaced,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(node, "azurecr_subscription_name", "second-sub"),
				resource.TestCheckResourceAttr(node, "creation_mode", "Manual"),
			),
		},
		resource.TestStep{
			ResourceName:            node,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateIdFunc:       svcEpImportID(node),
			ImportStateVerifyIgnore: azureCRImportIgnore,
		},
		resource.TestStep{
			ResourceName:            node,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateIdFunc:       svcEpImportIDByProjectName(node),
			ImportStateVerifyIgnore: azureCRImportIgnore,
		},
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps:                    steps,
	})
}

// TestAccServiceEndpointAzureCR_managedServiceIdentity covers the
// ManagedServiceIdentity scheme, which carries no credentials, with the
// resource group omitted: the scope is the registry under the subscription
// (no "resourceGroups//" segment) and resource_group reads back empty.
func TestAccServiceEndpointAzureCR_managedServiceIdentity(t *testing.T) {
	f := newAzureCRFixture()
	name := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_azurecr"
	node := resourceType + ".test"
	scope := fmt.Sprintf("/subscriptions/%s/providers/Microsoft.ContainerRegistry/registries/%s", f.subscriptionID, f.registryName)

	first := f.hcl(azureCRManualConfig{name: name, description: "msi description", subscriptionName: "msi-sub", scheme: "ManagedServiceIdentity"})
	updated := f.hcl(azureCRManualConfig{name: name, description: "msi description updated", subscriptionName: "msi-sub", scheme: "ManagedServiceIdentity"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_authentication_scheme", "ManagedServiceIdentity"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "ManagedServiceIdentity"),
					resource.TestCheckResourceAttr(node, "azurecr_spn_tenantid", f.tenantID),
					resource.TestCheckResourceAttr(node, "description", "msi description"),
					resource.TestCheckResourceAttr(node, "resource_group", ""),
					resource.TestCheckResourceAttr(node, "azurecr_name", f.registryName),
					resource.TestCheckResourceAttr(node, "login_server", f.registryName+".azurecr.io"),
					resource.TestCheckResourceAttr(node, "registry_id", scope),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "description", "msi description updated"),
					resource.TestCheckResourceAttr(node, "azurecr_subscription_name", "msi-sub"),
					resource.TestCheckResourceAttr(node, "registry_id", scope),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: svcEpImportID(node),
			},
		},
	})
}

// TestAccServiceEndpointAzureCR_workloadIdentityFederationManual covers a
// manually created WorkloadIdentityFederation connection (only the principal id
// is sent): the issuer and subject the service derives, an in-place update of
// the name and the description, the data source, a changed tenant (which
// replaces the connection: the service does not update the authorization
// data), and import.
func TestAccServiceEndpointAzureCR_workloadIdentityFederationManual(t *testing.T) {
	f := newAzureCRFixture()
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_azurecr"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"
	credentials := fmt.Sprintf("    serviceprincipalid = %q\n", f.principalID)

	manual := azureCRManualConfig{
		name: name, description: "wif description", resourceGroup: "rg-wif", subscriptionName: "wif-sub",
		scheme: "WorkloadIdentityFederation", credentials: credentials,
	}
	first := f.hcl(manual)
	manual.name, manual.description = updatedName, "wif description updated"
	updated := f.hcl(manual)
	manual.extra = azureCRDataSources()
	withDataSources := f.hcl(manual)
	otherTenant := azureCRFixture{tenantID: uuid.NewString(), subscriptionID: f.subscriptionID, principalID: f.principalID, registryName: f.registryName}
	otherTenantConfig := otherTenant.hcl(azureCRManualConfig{
		name: updatedName, description: "wif description updated", resourceGroup: "rg-wif", subscriptionName: "wif-sub",
		scheme: "WorkloadIdentityFederation", credentials: credentials,
	})
	inPlace := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate),
	}}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_authentication_scheme", "WorkloadIdentityFederation"),
					resource.TestCheckResourceAttr(node, "service_principal_id", f.principalID),
					resource.TestCheckResourceAttr(node, "creation_mode", "Manual"),
					resource.TestCheckResourceAttr(node, "resource_group", "rg-wif"),
					resource.TestCheckResourceAttrSet(node, "workload_identity_federation_issuer"),
					resource.TestCheckResourceAttrSet(node, "workload_identity_federation_subject"),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config:           updated,
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "wif description updated"),
					resource.TestCheckResourceAttr(node, "service_principal_id", f.principalID),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: withDataSources,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "workload_identity_federation_issuer", node, "workload_identity_federation_issuer"),
					resource.TestCheckResourceAttrPair(dsByID, "workload_identity_federation_subject", node, "workload_identity_federation_subject"),
					resource.TestCheckResourceAttr(dsByID, "description", "wif description updated"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "description", "wif description updated"),
				),
			},
			{
				Config: otherTenantConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(node, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "azurecr_spn_tenantid", otherTenant.tenantID),
				),
			},
			{
				Config:             otherTenantConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: azureCRImportIgnore,
			},
		},
	})
}

// TestAccServiceEndpointAzureCR_invalidConfig checks that an unsupported scheme
// and the combinations the service cannot honour are rejected at plan time,
// before anything is created.
func TestAccServiceEndpointAzureCR_invalidConfig(t *testing.T) {
	f := newAzureCRFixture()
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      f.hcl(azureCRManualConfig{name: name, subscriptionName: "sub", scheme: "Bogus"}),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)service_endpoint_authentication_scheme.*must be one of`),
			},
			{
				Config: f.hcl(azureCRManualConfig{
					name: name, subscriptionName: "sub", scheme: "ManagedServiceIdentity", credentials: f.keyCredentials("k"),
				}),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)credentials is not allowed with\s+ManagedServiceIdentity`),
			},
		},
	})
}

// TestAccServiceEndpointAzureCR_automaticRole covers the role and the on-behalf-of
// token of an automatically created service principal. Azure DevOps creates the
// principal in the tenant through the token, so it needs a real subscription, a
// tenant administrator's token and a registry.
func TestAccServiceEndpointAzureCR_automaticRole(t *testing.T) {
	required := []string{"TEST_ARM_SUBSCRIPTION_ID", "TEST_ARM_SUBSCRIPTION_NAME", "TEST_ARM_TENANT_ID", "TEST_ARM_RESOURCE_GROUP", "TEST_ARM_ACR_NAME", "AZDO_TEST_AZURECR_ACCESS_TOKEN"}
	for _, v := range required {
		if os.Getenv(v) == "" {
			t.Skipf("Skip test as `%s` is not set", v)
		}
	}

	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_azurecr"
	node := resourceType + ".test"
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurecr" "test" {
  project_id                   = data.betterado_project.test.id
  service_endpoint_name        = %[2]q
  azurecr_spn_tenantid         = %[3]q
  azurecr_subscription_id      = %[4]q
  azurecr_subscription_name    = %[5]q
  resource_group               = %[6]q
  azurecr_name                 = %[7]q
  role                         = "AcrPush"
  access_token                 = %[8]q
  access_token_fetching_method = "Interactive"
}
`, SharedFixtureProjectName, name, os.Getenv("TEST_ARM_TENANT_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_ID"),
		os.Getenv("TEST_ARM_SUBSCRIPTION_NAME"), os.Getenv("TEST_ARM_RESOURCE_GROUP"), os.Getenv("TEST_ARM_ACR_NAME"),
		os.Getenv("AZDO_TEST_AZURECR_ACCESS_TOKEN"))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "role", "AcrPush"),
					resource.TestCheckResourceAttr(node, "access_token_fetching_method", "Interactive"),
					resource.TestCheckResourceAttr(node, "creation_mode", "Automatic"),
					resource.TestCheckResourceAttrSet(node, "service_principal_id"),
					resource.TestCheckResourceAttrSet(node, "registry_id"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccServiceEndpointAzureCR_automaticWorkloadIdentityFederation covers the
// computed workload_identity_federation_issuer_type, which the service only
// returns for an automatically created WorkloadIdentityFederation connection.
// It needs a real subscription, a tenant administrator's token and a registry.
func TestAccServiceEndpointAzureCR_automaticWorkloadIdentityFederation(t *testing.T) {
	required := []string{"TEST_ARM_SUBSCRIPTION_ID", "TEST_ARM_SUBSCRIPTION_NAME", "TEST_ARM_TENANT_ID", "TEST_ARM_RESOURCE_GROUP", "TEST_ARM_ACR_NAME", "AZDO_TEST_AZURECR_ACCESS_TOKEN"}
	for _, v := range required {
		if os.Getenv(v) == "" {
			t.Skipf("Skip test as `%s` is not set", v)
		}
	}

	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_azurecr"
	node := resourceType + ".test"
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurecr" "test" {
  project_id                             = data.betterado_project.test.id
  service_endpoint_authentication_scheme = "WorkloadIdentityFederation"
  service_endpoint_name                  = %[2]q
  azurecr_spn_tenantid                   = %[3]q
  azurecr_subscription_id                = %[4]q
  azurecr_subscription_name              = %[5]q
  resource_group                         = %[6]q
  azurecr_name                           = %[7]q
  access_token                           = %[8]q
  access_token_fetching_method           = "Interactive"
}
`, SharedFixtureProjectName, name, os.Getenv("TEST_ARM_TENANT_ID"), os.Getenv("TEST_ARM_SUBSCRIPTION_ID"),
		os.Getenv("TEST_ARM_SUBSCRIPTION_NAME"), os.Getenv("TEST_ARM_RESOURCE_GROUP"), os.Getenv("TEST_ARM_ACR_NAME"),
		os.Getenv("AZDO_TEST_AZURECR_ACCESS_TOKEN"))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_authentication_scheme", "WorkloadIdentityFederation"),
					resource.TestCheckResourceAttrSet(node, "workload_identity_federation_issuer_type"),
					resource.TestCheckResourceAttrSet(node, "workload_identity_federation_issuer"),
					resource.TestCheckResourceAttrSet(node, "workload_identity_federation_subject"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
