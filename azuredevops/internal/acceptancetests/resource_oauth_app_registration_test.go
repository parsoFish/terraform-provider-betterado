//go:build (all || resource_oauth_app_registration) && !exclude_resource_oauth_app_registration

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthappregistration"
)

// oauthAppRegistrationWriteEnv opts a run in to creating an OAuth application
// registration in the live organisation. A registration is an access path into
// the organisation (it mints a client secret and can be authorised by users),
// so the tests that write one never run unless an operator sets this variable.
const oauthAppRegistrationWriteEnv = "AZDO_TEST_ORG_WRITE_OAUTH_APP"

func oauthAppRegistrationRequireWriteOptIn(t *testing.T) {
	t.Helper()
	if os.Getenv(oauthAppRegistrationWriteEnv) == "" {
		t.Skipf("%s not set: creating an OAuth app registration in the live organisation needs an explicit operator opt-in", oauthAppRegistrationWriteEnv)
	}
}

func oauthAppRegistrationDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// oauthAppRegistrationCheckDestroy asserts every registration of the state is
// gone from the service; it looks until the service stops returning it.
func oauthAppRegistrationCheckDestroy(s *terraform.State) error {
	clients, err := oauthAppRegistrationDirectClient()
	if err != nil {
		return fmt.Errorf("oauthAppRegistrationCheckDestroy: building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_oauth_app_registration" {
			continue
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("oauthAppRegistrationCheckDestroy: %q is not a registration id: %w", res.Primary.ID, err)
		}
		err = testutils.EventuallyGone(func() error {
			_, getErr := clients.OAuthAppRegistrationClient.GetRegistration(clients.Ctx, oauthappregistration.GetRegistrationArgs{RegistrationId: &id})
			if getErr == nil {
				return fmt.Errorf("OAuth app registration %s still exists", id)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return getErr
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// oauthAppRegistrationCaptureEvidence records the registration the service
// holds, read back through the API, as live evidence.
func oauthAppRegistrationCaptureEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		clients, err := oauthAppRegistrationDirectClient()
		if err != nil {
			return nil
		}
		reg, err := clients.OAuthAppRegistrationClient.GetRegistration(clients.Ctx, oauthappregistration.GetRegistrationArgs{RegistrationId: &id})
		if err != nil || reg == nil {
			return nil
		}
		reg.Secret = nil // never keep a secret in evidence
		url := oauthappregistration.BaseURLForOrganization(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")) +
			"/_apis/DelegatedAuth/Registration/" + id.String() + "?api-version=7.1"
		_ = testutils.CaptureLiveEvidence("acceptance-resource-oauth-app-registration", url, reg)
		return nil
	}
}

// TestAccOAuthAppRegistration_complete covers the registration and its data
// source: apply with non-default values, idempotency, an in-place update, the
// data source by id, then import. It creates a registration of its own, named
// by GenerateResourceName(), and removes it. Skipped unless
// AZDO_TEST_ORG_WRITE_OAUTH_APP is set: a registration is an access path into
// the organisation and the service may no longer accept new ones.
func TestAccOAuthAppRegistration_complete(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_oauth_app_registration")
	oauthAppRegistrationRequireWriteOptIn(t)

	name := testutils.GenerateResourceName()
	renamed := name + "-upd"
	tenantID := uuid.NewString()
	node := "betterado_oauth_app_registration.test"
	ds := "data.betterado_oauth_app_registration.test"

	first := hclOAuthAppRegistration(name, "first", "vso.work", tenantID)
	second := hclOAuthAppRegistration(renamed, "second", "vso.work vso.code", tenantID) + hclOAuthAppRegistrationDataSource()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             oauthAppRegistrationCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "registration_id", node, "id"),
					resource.TestCheckResourceAttr(node, "registration_name", name),
					resource.TestCheckResourceAttr(node, "registration_description", "first description"),
					resource.TestCheckResourceAttr(node, "registration_location", "https://first.contoso.example"),
					resource.TestCheckResourceAttr(node, "organization_name", "Contoso first"),
					resource.TestCheckResourceAttr(node, "organization_location", "https://org.first.contoso.example"),
					resource.TestCheckResourceAttr(node, "registration_logo_secure_location", "https://first.contoso.example/logo.png"),
					resource.TestCheckResourceAttr(node, "registration_privacy_statement_location", "https://first.contoso.example/privacy"),
					resource.TestCheckResourceAttr(node, "registration_terms_of_service_location", "https://first.contoso.example/terms"),
					resource.TestCheckResourceAttr(node, "redirect_uris.#", "2"),
					resource.TestCheckTypeSetElemAttr(node, "redirect_uris.*", "https://first.contoso.example/callback"),
					resource.TestCheckTypeSetElemAttr(node, "redirect_uris.*", "contoso-first://callback"),
					resource.TestCheckResourceAttr(node, "scopes", "vso.work"),
					resource.TestCheckResourceAttr(node, "response_types", "Assertion"),
					resource.TestCheckResourceAttr(node, "client_type", "confidential"),
					resource.TestCheckResourceAttr(node, "issuer", "first-issuer"),
					resource.TestCheckResourceAttr(node, "setup_uri", "https://first.contoso.example/setup"),
					resource.TestCheckResourceAttr(node, "tenant_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr(node, "tenant_ids.*", tenantID),
					resource.TestCheckResourceAttrSet(node, "identity_id"),
					resource.TestCheckResourceAttrSet(node, "is_valid"),
					resource.TestCheckResourceAttrSet(node, "is_well_known"),
					resource.TestCheckResourceAttrSet(node, "access_hash"),
					resource.TestCheckResourceAttrSet(node, "valid_from"),
					resource.TestCheckResourceAttrSet(node, "secret_valid_to"),
					resource.TestCheckResourceAttrSet(node, "secret_version_id"),
					oauthAppRegistrationCaptureEvidence(node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "registration_name", renamed),
					resource.TestCheckResourceAttr(node, "registration_description", "second description"),
					resource.TestCheckResourceAttr(node, "registration_location", "https://second.contoso.example"),
					resource.TestCheckResourceAttr(node, "scopes", "vso.work vso.code"),
					resource.TestCheckResourceAttr(node, "issuer", "second-issuer"),
					resource.TestCheckResourceAttr(node, "redirect_uris.#", "2"),
					resource.TestCheckTypeSetElemAttr(node, "redirect_uris.*", "https://second.contoso.example/callback"),
					resource.TestCheckResourceAttrPair(ds, "registration_id", node, "id"),
					resource.TestCheckResourceAttrPair(ds, "id", node, "id"),
					resource.TestCheckResourceAttr(ds, "registration_name", renamed),
					resource.TestCheckResourceAttrPair(ds, "scopes", node, "scopes"),
					resource.TestCheckResourceAttrPair(ds, "client_type", node, "client_type"),
					resource.TestCheckResourceAttrPair(ds, "identity_id", node, "identity_id"),
					resource.TestCheckResourceAttrPair(ds, "access_hash", node, "access_hash"),
					resource.TestCheckResourceAttrPair(ds, "secret_version_id", node, "secret_version_id"),
					resource.TestCheckResourceAttr(ds, "redirect_uris.#", "2"),
					resource.TestCheckResourceAttr(ds, "tenant_ids.#", "1"),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: node, ImportState: true, ImportStateVerify: true},
		},
	})
}

// oauthAppRegistrationMediumTrustKey is the certificate data of the medium
// trust acceptance test: valid base64 (length a multiple of four) so the
// provider's public_key validator accepts it, and a placeholder, never a real
// certificate. TestAccOAuthAppRegistration_mediumTrustFixtureValidates holds it.
const oauthAppRegistrationMediumTrustKey = "MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAcGxhY2Vob2xkZXI="

// TestAccOAuthAppRegistration_mediumTrust covers the certificate data a
// medium trust client authenticates with. The key is a placeholder, never a
// real certificate. Same opt-in as the complete test.
func TestAccOAuthAppRegistration_mediumTrust(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_oauth_app_registration")
	oauthAppRegistrationRequireWriteOptIn(t)

	name := testutils.GenerateResourceName()
	node := "betterado_oauth_app_registration.test"
	placeholderKey := oauthAppRegistrationMediumTrustKey

	config := fmt.Sprintf(`
resource "betterado_oauth_app_registration" "test" {
  registration_name = %[1]q
  client_type       = "mediumTrust"
  public_key        = %[2]q
  scopes            = "vso.work"
  redirect_uris     = ["https://medium.contoso.example/callback"]
}
`, name, placeholderKey)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             oauthAppRegistrationCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "client_type", "mediumTrust"),
					resource.TestCheckResourceAttr(node, "public_key", placeholderKey),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: node, ImportState: true, ImportStateVerify: true},
		},
	})
}

// hclOAuthAppRegistration returns HCL for a registration; prefix varies every
// value that can be updated.
func hclOAuthAppRegistration(name, prefix, scopes, tenantID string) string {
	return fmt.Sprintf(`
resource "betterado_oauth_app_registration" "test" {
  registration_name                       = %[1]q
  registration_description                = "%[2]s description"
  registration_location                   = "https://%[2]s.contoso.example"
  organization_name                       = "Contoso %[2]s"
  organization_location                   = "https://org.%[2]s.contoso.example"
  registration_logo_secure_location       = "https://%[2]s.contoso.example/logo.png"
  registration_privacy_statement_location = "https://%[2]s.contoso.example/privacy"
  registration_terms_of_service_location  = "https://%[2]s.contoso.example/terms"
  redirect_uris                           = ["https://%[2]s.contoso.example/callback", "contoso-%[2]s://callback"]
  scopes                                  = %[3]q
  response_types                          = "Assertion"
  client_type                             = "confidential"
  issuer                                  = "%[2]s-issuer"
  setup_uri                               = "https://%[2]s.contoso.example/setup"
  tenant_ids                              = [%[4]q]
}
`, name, prefix, scopes, tenantID)
}

func hclOAuthAppRegistrationDataSource() string {
	return `
data "betterado_oauth_app_registration" "test" {
  registration_id = betterado_oauth_app_registration.test.registration_id
}
`
}
