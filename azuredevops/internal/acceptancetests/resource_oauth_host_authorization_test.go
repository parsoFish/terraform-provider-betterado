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

// hclOAuthHostAuthorization is the host authorization of a registration the
// test creates for the purpose, with the data source that reads the same
// authorization back. The registration is a confidential client whose minted
// secret the provider never keeps and whose redirect URIs are on a reserved
// domain, so nobody can use it while the organisation is authorized for it.
func hclOAuthHostAuthorization(registrationName string) string {
	return fmt.Sprintf(`
resource "betterado_oauth_app_registration" "test" {
  registration_name = %[1]q
  client_type       = "confidential"
  scopes            = "vso.work"
  redirect_uris     = ["https://host.contoso.example/callback"]
}

resource "betterado_oauth_host_authorization" "test" {
  registration_id = betterado_oauth_app_registration.test.registration_id
}

data "betterado_oauth_host_authorization" "by_registration" {
  registration_id = betterado_oauth_host_authorization.test.registration_id
}

data "betterado_oauth_host_authorization" "by_id" {
  id = betterado_oauth_host_authorization.test.id
}
`, registrationName)
}

// TestAccOAuthHostAuthorization_complete creates an OAuth app registration of its
// own, authorizes the organization for it, reads the authorization back through
// the resource and both lookups of the data source, checks idempotency, imports
// it by id and withdraws it; the registration is then deleted. The registration
// is the only writable attribute and replaces the authorization when changed, so
// there is no update step. If the service refuses new registrations (see
// TestAccOAuthAppRegistration_complete) there is nothing to authorize and both
// resources are removed. A registration and authorization a dead earlier run of
// this tag left behind are removed before the test starts. Serial, like the
// registration tests: the sweep matches every registration of the run's tag.
func TestAccOAuthHostAuthorization_complete(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_oauth_host_authorization")
	testutils.PreCheck(t, nil)
	oauthAppSweepLeftovers(t)
	t.Cleanup(func() { oauthAppSweepLeftovers(t) })

	node := "betterado_oauth_host_authorization.test"
	registration := "betterado_oauth_app_registration.test"
	config := hclOAuthHostAuthorization(testutils.GenerateResourceName())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             oauthHostAuthorizationCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "registration_id", registration, "registration_id"),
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
