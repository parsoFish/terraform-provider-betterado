//go:build (all || resource_oauth_host_authorization) && !exclude_resource_oauth_host_authorization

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
)

const (
	// oauthHostAuthorizationWriteEnv opts a run in to authorizing the live
	// organisation for an OAuth app registration. A host authorization governs
	// which apps may act for people of the organisation, so the tests that write
	// one never run unless an operator sets this variable.
	oauthHostAuthorizationWriteEnv = "AZDO_TEST_ORG_WRITE_OAUTH_HOST_AUTHORIZATION"
	// oauthHostAuthorizationRegistrationEnv names an OAuth app registration the
	// operator owns and agrees to authorize the organisation for.
	oauthHostAuthorizationRegistrationEnv = "AZDO_TEST_OAUTH_REGISTRATION_ID"
)

// oauthHostAuthorizationRequireOptIn returns the registration id to authorize,
// and skips the test unless the operator opted in and supplied one.
func oauthHostAuthorizationRequireOptIn(t *testing.T) string {
	t.Helper()
	if os.Getenv(oauthHostAuthorizationWriteEnv) == "" {
		t.Skipf("%s not set: authorizing the live organization for an OAuth app needs an explicit operator opt-in", oauthHostAuthorizationWriteEnv)
	}
	registration := os.Getenv(oauthHostAuthorizationRegistrationEnv)
	if registration == "" {
		t.Skipf("%s not set: the test needs an OAuth app registration to authorize the organization for", oauthHostAuthorizationRegistrationEnv)
	}
	if _, err := uuid.Parse(registration); err != nil {
		t.Skipf("%s is not a UUID", oauthHostAuthorizationRegistrationEnv)
	}
	return registration
}

func oauthHostAuthorizationDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// oauthHostAuthorizationCheckDestroy asserts the authorization of the state is
// gone from the host's list; it looks until the service stops listing it.
func oauthHostAuthorizationCheckDestroy(s *terraform.State) error {
	clients, err := oauthHostAuthorizationDirectClient()
	if err != nil {
		return fmt.Errorf("oauthHostAuthorizationCheckDestroy: building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_oauth_host_authorization" {
			continue
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("oauthHostAuthorizationCheckDestroy: %q is not a host authorization id: %w", res.Primary.ID, err)
		}
		err = testutils.EventuallyGone(func() error {
			hostID, hostErr := clients.OAuthHostAuthorizationClient.HostID(clients.Ctx)
			if hostErr != nil {
				return hostErr
			}
			items, listErr := clients.OAuthHostAuthorizationClient.ListHostAuthorizations(clients.Ctx, hostID)
			if listErr != nil {
				return listErr
			}
			for _, item := range items {
				if item.Id != nil && *item.Id == id {
					return fmt.Errorf("host authorization %s still exists", id)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// oauthHostAuthorizationCaptureEvidence records the host authorizations the
// service lists, read back through the API, as live evidence.
func oauthHostAuthorizationCaptureEvidence(s *terraform.State) error {
	clients, err := oauthHostAuthorizationDirectClient()
	if err != nil {
		return nil
	}
	hostID, err := clients.OAuthHostAuthorizationClient.HostID(clients.Ctx)
	if err != nil {
		return nil
	}
	items, err := clients.OAuthHostAuthorizationClient.ListHostAuthorizations(clients.Ctx, hostID)
	if err != nil {
		return nil
	}
	url := oauthHostAuthorizationEvidenceURL(hostID)
	_ = testutils.CaptureLiveEvidence("acceptance-resource-oauth-host-authorization", url, items)
	return nil
}

func oauthHostAuthorizationEvidenceURL(hostID uuid.UUID) string {
	base := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	base = strings.Replace(base, "://dev.azure.com/", "://vssps.dev.azure.com/", 1)
	return base + "/_apis/DelegatedAuth/HostAuthorization?hostId=" + hostID.String() + "&api-version=7.1-preview.1"
}

// hclOAuthHostAuthorization is the resource, authorizing the organization for
// a registration, with the data source that reads the same authorization back.
func hclOAuthHostAuthorization(registrationID string) string {
	return fmt.Sprintf(`
resource "betterado_oauth_host_authorization" "test" {
  registration_id = %[1]q
}

data "betterado_oauth_host_authorization" "by_registration" {
  registration_id = betterado_oauth_host_authorization.test.registration_id
}

data "betterado_oauth_host_authorization" "by_id" {
  id = betterado_oauth_host_authorization.test.id
}
`, registrationID)
}

// TestAccOAuthHostAuthorization_complete authorizes the organization for an
// operator-supplied OAuth app registration, reads it back through the resource
// and both lookups of the data source, checks idempotency, imports it by id and
// withdraws it. Skipped unless AZDO_TEST_ORG_WRITE_OAUTH_HOST_AUTHORIZATION and
// AZDO_TEST_OAUTH_REGISTRATION_ID are set: a host authorization governs which
// apps may act for the organization's people. The registration is the only
// writable attribute and replaces the authorization when changed, so there is
// no update step.
func TestAccOAuthHostAuthorization_complete(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_oauth_host_authorization")
	registrationID := oauthHostAuthorizationRequireOptIn(t)

	node := "betterado_oauth_host_authorization.test"
	config := hclOAuthHostAuthorization(registrationID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             oauthHostAuthorizationCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "registration_id", registrationID),
					resource.TestCheckResourceAttrSet(node, "host_id"),
					resource.TestCheckResourceAttr(node, "is_valid", "true"),
					resource.TestCheckResourceAttrPair("data.betterado_oauth_host_authorization.by_registration", "id", node, "id"),
					resource.TestCheckResourceAttrPair("data.betterado_oauth_host_authorization.by_registration", "host_id", node, "host_id"),
					resource.TestCheckResourceAttrPair("data.betterado_oauth_host_authorization.by_id", "registration_id", node, "registration_id"),
					resource.TestCheckResourceAttrPair("data.betterado_oauth_host_authorization.by_id", "is_valid", node, "is_valid"),
					oauthHostAuthorizationCaptureEvidence,
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
