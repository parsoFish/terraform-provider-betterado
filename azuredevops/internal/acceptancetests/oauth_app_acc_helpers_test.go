//go:build all || resource_oauth_app_registration || resource_oauth_host_authorization

package acceptancetests

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthappregistration"
)

// oauthAppSweepLeftovers withdraws the host authorizations of, and then deletes
// by id, every OAuth app registration whose name carries this run's tag prefix
// ("test-acc-<tag>-"): what an earlier run of the same tag left if its process
// died between creating them and destroying them. Without a run tag nothing is
// removed, because another run's registrations could not be told from this one's.
func oauthAppSweepLeftovers(t *testing.T) {
	t.Helper()
	prefix, ok := testutils.RunTagNamePrefix()
	if !ok {
		t.Log("no valid run tag: leftover OAuth app registrations are not swept")
		return
	}
	clients, err := client.GetAzdoClient(
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
	if err != nil {
		t.Errorf("sweeping leftover OAuth app registrations: building the client: %v", err)
		return
	}
	registrations, err := clients.OrgSettingsReadsClient.ListOAuthAppRegistrations(clients.Ctx)
	if err != nil {
		t.Errorf("sweeping leftover OAuth app registrations: listing them: %v", err)
		return
	}
	authorized := map[uuid.UUID]bool{}
	if hostID, err := clients.OAuthHostAuthorizationClient.HostID(clients.Ctx); err != nil {
		t.Errorf("sweeping leftover OAuth app registrations: reading the host id: %v", err)
	} else if items, err := clients.OAuthHostAuthorizationClient.ListHostAuthorizations(clients.Ctx, hostID); err != nil {
		t.Errorf("sweeping leftover OAuth app registrations: listing the host authorizations: %v", err)
	} else {
		for _, item := range items {
			if item.RegistrationId != nil {
				authorized[*item.RegistrationId] = true
			}
		}
	}
	for _, registration := range registrations {
		if !strings.HasPrefix(registration.RegistrationName, prefix) {
			continue
		}
		id, err := uuid.Parse(registration.RegistrationID)
		if err != nil {
			t.Errorf("leftover OAuth app registration %q has an id that is not a UUID: %v", registration.RegistrationName, err)
			continue
		}
		t.Logf("removing OAuth app registration %s (%s) left by an earlier run of tag %s", id, registration.RegistrationName, prefix)
		if authorized[id] {
			if err := clients.OAuthHostAuthorizationClient.RevokeHostAuthorization(clients.Ctx, id); err != nil && !utils.ResponseWasNotFound(err) {
				t.Errorf("withdrawing the host authorization of leftover registration %s: %v", id, err)
				continue
			}
		}
		if err := clients.OAuthAppRegistrationClient.DeleteRegistration(clients.Ctx, oauthappregistration.DeleteRegistrationArgs{RegistrationId: &id}); err != nil && !utils.ResponseWasNotFound(err) {
			t.Errorf("deleting leftover OAuth app registration %s: %v", id, err)
		}
	}
}
