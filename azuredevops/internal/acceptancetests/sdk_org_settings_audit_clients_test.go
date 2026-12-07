//go:build (all || sdk_org_settings_audit) && !exclude_sdk_org_settings_audit

package acceptancetests

import (
	"context"
	"net/http"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/organizationpolicy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tenantpolicy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tokenadmin"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// orgSettingsAuditSDKConnection builds a connection to the live organisation.
func orgSettingsAuditSDKConnection(t *testing.T) *azuredevops.Connection {
	t.Helper()
	testutils.PreCheck(t, nil)
	return azuredevops.NewPatConnection(os.Getenv("AZDO_ORG_SERVICE_URL"), os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
}

// TestAccOrgSettingsAuditSDK_ReadRoutes calls the read routes of the SDK
// clients the org-settings-audit lane adds, against the live organisation. It
// only reads: every write route of these clients governs how people or tokens
// get in, or what the organisation is called, and is covered by unit tests
// against a fake. It asserts that values are set, never what a person or the
// organisation is called.
func TestAccOrgSettingsAuditSDK_ReadRoutes(t *testing.T) {
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()

	t.Run("organization policy", func(t *testing.T) {
		client := organizationpolicy.NewClient(connection)
		name := "Policy.DisallowOAuthAuthentication"
		information, err := client.GetPolicyInformation(ctx, organizationpolicy.GetPolicyInformationArgs{PolicyName: &name})
		require.NoError(t, err)
		assert.NotNil(t, information.Description, "the policy information has a description")
		assert.NotNil(t, information.MoreInfoLink)
		_ = testutils.CaptureLiveEvidence("acceptance-sdk-organization-policy-information", "GET _apis/OrganizationPolicy/PolicyInformation/"+name, information)

		policy, err := client.GetPolicy(ctx, organizationpolicy.GetPolicyArgs{PolicyName: &name})
		require.NoError(t, err)
		require.NotNil(t, policy.Name)
		assert.Equal(t, name, *policy.Name)
		require.NotNil(t, policy.EffectiveValue, "the policy has an effective value")
		_, isBool := policy.EffectiveValue.Bool()
		assert.True(t, isBool, "the effective value of a Disallow policy is a boolean")
	})

	t.Run("tenant policy", func(t *testing.T) {
		client := tenantpolicy.NewClient(connection)
		unknown := "Policy.TestAcc" + testutils.GenerateResourceName()
		policy, err := client.GetPolicy(ctx, tenantpolicy.GetPolicyArgs{PolicyName: &unknown})
		require.NoError(t, err)
		assert.Nil(t, policy, "a tenant policy that does not exist reads as null")

		_, err = client.GetPolicyInformation(ctx, tenantpolicy.GetPolicyInformationArgs{PolicyName: &unknown})
		assert.Equal(t, http.StatusBadRequest, azuredevops.StatusCodeOf(err), "the information of an unknown tenant policy is a 400: %v", err)
	})

	t.Run("oauth whitelist", func(t *testing.T) {
		entries, err := oauthwhitelist.NewClient(connection).ListEntries(ctx)
		require.NoError(t, err)
		require.NotNil(t, entries)
		_ = testutils.CaptureLiveEvidence("acceptance-sdk-oauth-whitelist-entries", "GET _apis/OAuthWhitelist/OAuthWhitelistEntries", map[string]int{"entries": len(*entries)})
	})

	t.Run("organization", func(t *testing.T) {
		client := organization.NewClient(ctx, connection)
		account, err := client.GetCurrentOrganization(ctx)
		require.NoError(t, err)
		assert.NotNil(t, account.Id)
		require.NotNil(t, account.Collections)
		assert.NotEmpty(t, *account.Collections, "the account holds the organisation under test")
		_ = testutils.CaptureLiveEvidence("acceptance-sdk-organization-account", "GET _apis/Organization/Organizations/me", map[string]int{"collections": len(*account.Collections)})

		// The collection id of the organisation under test, from the collection read the provider already uses.
		var collectionId *string
		for _, collection := range *account.Collections {
			if collection.Id != nil {
				collectionId = collection.Id
				break
			}
		}
		require.NotNil(t, collectionId)
		avatar, err := client.GetCollectionAvatar(ctx, organization.GetCollectionAvatarArgs{CollectionId: collectionId})
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(avatar), 4, "the avatar has at least the PNG signature")
		assert.Equal(t, []byte("\x89PNG"), avatar[:4], "the avatar of the organisation is a PNG image")
	})

	t.Run("delegated authorization", func(t *testing.T) {
		client := delegatedauthorization.NewClient(connection)
		registrations, err := client.GetRegistrations(ctx)
		require.NoError(t, err)
		require.NotNil(t, registrations)
		_ = testutils.CaptureLiveEvidence("acceptance-sdk-delegated-registrations", "GET _apis/DelegatedAuth/Registration", map[string]int{"registrations": len(*registrations)})

		unknown := uuid.New()
		_, err = client.GetRegistration(ctx, delegatedauthorization.GetRegistrationArgs{RegistrationId: &unknown})
		assert.True(t, azuredevops.IsNotFound(err), "a registration that does not exist is a 404: %v", err)

		authorizations, err := client.GetAuthorizations(ctx, delegatedauthorization.GetAuthorizationsArgs{UserId: &unknown})
		require.NoError(t, err)
		assert.NotNil(t, authorizations)
	})

	t.Run("token admin", func(t *testing.T) {
		// A lookup of a key that matches no token: the service answers from the
		// route with 200 and hasError, not with the "No HTTP resource was found"
		// of an unknown route or a 400 for a request it cannot read. Nothing is
		// revoked or changed.
		client, err := tokenadmin.NewClient(ctx, connection)
		require.NoError(t, err)
		key := uuid.NewString()
		result, err := client.GetPersonalAccessToken(ctx, tokenadmin.GetPersonalAccessTokenArgs{AccessTokenKey: &key})
		require.NoError(t, err)
		require.NotNil(t, result.HasError)
		assert.True(t, *result.HasError, "a key that matches no token is reported as an error")
		require.NotNil(t, result.SessionTokenError)
		assert.Equal(t, "authorizationNotFound", *result.SessionTokenError)
		assert.Nil(t, result.SessionToken)
	})

	t.Run("token revocation rules", func(t *testing.T) {
		client, err := tokenadmin.NewClient(ctx, connection)
		require.NoError(t, err)
		rules, err := client.ListRevocationRules(ctx)
		require.NoError(t, err)
		require.NotNil(t, rules)
		_ = testutils.CaptureLiveEvidence("acceptance-sdk-token-revocation-rules", "GET _apis/TokenRevocation/Rules", map[string]int{"rules": len(*rules)})
	})
}
