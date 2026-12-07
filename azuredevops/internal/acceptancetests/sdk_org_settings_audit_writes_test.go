//go:build (all || sdk_org_settings_audit) && !exclude_sdk_org_settings_audit

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"os"
	"strings"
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

// The write routes of the SDK clients the org-settings-audit lane adds. Each one
// governs how people or tokens get into the organisation, or how the
// organisation looks, so none of them runs unless the operator sets an explicit
// opt-in variable, AZDO_TEST_ORG_WRITE_<WHAT>, naming the object to work on.
// Where the write can be undone, the test records the prior value, restores it
// in t.Cleanup and reads the restored value back. None of these was run by the
// agent that wrote it: the variables are never set by an agent.

const orgSettingsAuditWriteVariablePrefix = "AZDO_TEST_ORG_WRITE_"

// orgSettingsAuditWriteOptIn returns the value of the opt-in variable of one
// write family and skips the test when the variable is not set.
func orgSettingsAuditWriteOptIn(t *testing.T, what string) string {
	t.Helper()
	value := strings.TrimSpace(os.Getenv(orgSettingsAuditWriteVariablePrefix + what))
	if value == "" {
		t.Skipf("%s%s not set", orgSettingsAuditWriteVariablePrefix, what)
	}
	return value
}

// orgSettingsAuditTestImage returns a small PNG the test generates.
func orgSettingsAuditTestImage(t *testing.T) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := 0; x < 8; x++ {
		for y := 0; y < 8; y++ {
			canvas.Set(x, y, color.RGBA{R: 0x20, G: 0x80, B: 0xc0, A: 0xff})
		}
	}
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, canvas))
	return encoded.Bytes()
}

// orgSettingsAuditPolicyFlip is the write of one boolean policy: it flips the
// organisation's own value, restores it in cleanup and reads it back.
func orgSettingsAuditPolicyFlip(t *testing.T, name string, read func() (string, bool, error), write func(bool) error) {
	t.Helper()
	prior, defined, err := read()
	require.NoError(t, err)
	if !defined {
		t.Skipf("policy %s has no value of its own, so it could not be restored to unset", name)
	}
	priorValue, isBool := organizationpolicy.PolicyValue(prior).Bool()
	if !isBool {
		t.Skipf("policy %s is not a boolean policy", name)
	}
	t.Cleanup(func() {
		if err := write(priorValue); err != nil {
			t.Errorf("restoring policy %s to %t: %v", name, priorValue, err)
			return
		}
		restored, _, err := read()
		require.NoError(t, err)
		assert.EqualValues(t, strings.ToLower(prior), strings.ToLower(restored), "policy %s read back after the restore", name)
	})
	require.NoError(t, write(!priorValue))
	flipped, _, err := read()
	require.NoError(t, err)
	got, _ := organizationpolicy.PolicyValue(flipped).Bool()
	assert.Equal(t, !priorValue, got, "policy %s read back after the write", name)
}

// AZDO_TEST_ORG_WRITE_ORG_POLICY names a boolean organisation policy whose own
// value is set; the test flips it and puts it back.
func TestAccOrgSettingsAuditSDK_WriteOrganizationPolicy(t *testing.T) {
	name := orgSettingsAuditWriteOptIn(t, "ORG_POLICY")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client := organizationpolicy.NewClient(connection)
	orgSettingsAuditPolicyFlip(t, name,
		func() (string, bool, error) {
			policy, err := client.GetPolicy(ctx, organizationpolicy.GetPolicyArgs{PolicyName: &name})
			if err != nil || policy == nil || policy.Value == nil {
				return "", false, err
			}
			defined := policy.IsValueUndefined == nil || !*policy.IsValueUndefined
			return string(*policy.Value), defined, nil
		},
		func(value bool) error {
			return client.UpdatePolicy(ctx, organizationpolicy.UpdatePolicyArgs{PolicyName: &name, Value: &value})
		})
}

// AZDO_TEST_ORG_WRITE_TENANT_POLICY names a boolean tenant policy that has a
// value; the signed-in user must be a tenant administrator.
func TestAccOrgSettingsAuditSDK_WriteTenantPolicy(t *testing.T) {
	name := orgSettingsAuditWriteOptIn(t, "TENANT_POLICY")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client := tenantpolicy.NewClient(connection)
	orgSettingsAuditPolicyFlip(t, name,
		func() (string, bool, error) {
			policy, err := client.GetPolicy(ctx, tenantpolicy.GetPolicyArgs{PolicyName: &name})
			if err != nil || policy == nil || policy.Value == nil {
				return "", false, err
			}
			return string(*policy.Value), true, nil
		},
		func(value bool) error {
			return client.UpdatePolicy(ctx, tenantpolicy.UpdatePolicyArgs{PolicyName: &name, Value: &value})
		})
}

// AZDO_TEST_ORG_WRITE_OAUTH_WHITELIST holds the JSON of the entry to add, for
// example one naming an application registration of the operator's choice. The
// test lists the entries, adds the entry, removes it in cleanup and reads the
// list back.
func TestAccOrgSettingsAuditSDK_WriteOAuthWhitelist(t *testing.T) {
	raw := orgSettingsAuditWriteOptIn(t, "OAUTH_WHITELIST")
	var entry oauthwhitelist.Entry
	require.NoError(t, json.Unmarshal([]byte(raw), &entry), "the variable holds the JSON of one whitelist entry")
	require.NotEmpty(t, entry)
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client := oauthwhitelist.NewClient(connection)

	before, err := client.ListEntries(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := client.DeleteEntry(ctx, oauthwhitelist.DeleteEntryArgs{Entry: &entry}); err != nil {
			t.Errorf("removing the whitelist entry: %v", err)
			return
		}
		after, err := client.ListEntries(ctx)
		require.NoError(t, err)
		assert.Len(t, *after, len(*before), "the whitelist read back after the removal")
	})
	_, err = client.CreateEntry(ctx, oauthwhitelist.CreateEntryArgs{Entry: &entry})
	require.NoError(t, err)
	added, err := client.ListEntries(ctx)
	require.NoError(t, err)
	assert.Len(t, *added, len(*before)+1, "the whitelist read back after the add")
}

// AZDO_TEST_ORG_WRITE_TOKEN_REVOCATION holds the id of a revocation rule the
// operator no longer wants. Deleting it cannot be undone by the test.
func TestAccOrgSettingsAuditSDK_WriteTokenRevocationRuleDelete(t *testing.T) {
	ruleId := orgSettingsAuditWriteOptIn(t, "TOKEN_REVOCATION")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client, err := tokenadmin.NewClient(ctx, connection)
	require.NoError(t, err)

	idOf := func(rule tokenadmin.TokenRevocationRule) string {
		switch {
		case rule.RuleId != nil:
			return string(*rule.RuleId)
		case rule.Id != nil:
			return string(*rule.Id)
		}
		return ""
	}
	rules, err := client.ListRevocationRules(ctx)
	require.NoError(t, err)
	found := false
	for _, rule := range *rules {
		found = found || idOf(rule) == ruleId
	}
	require.True(t, found, "the rule named by the variable is listed")

	require.NoError(t, client.DeleteRevocationRule(ctx, tokenadmin.DeleteRevocationRuleArgs{RuleId: &ruleId}))
	rules, err = client.ListRevocationRules(ctx)
	require.NoError(t, err)
	for _, rule := range *rules {
		assert.NotEqual(t, ruleId, idOf(rule), "the rule read back after the delete")
	}
}

// AZDO_TEST_ORG_WRITE_TOKEN_REVOKE holds the access token key of a personal
// access token the operator created for this test. Revoking it cannot be undone.
func TestAccOrgSettingsAuditSDK_WriteTokenRevoke(t *testing.T) {
	key := orgSettingsAuditWriteOptIn(t, "TOKEN_REVOKE")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client, err := tokenadmin.NewClient(ctx, connection)
	require.NoError(t, err)

	before, err := client.GetPersonalAccessToken(ctx, tokenadmin.GetPersonalAccessTokenArgs{AccessTokenKey: &key})
	require.NoError(t, err)
	require.NotNil(t, before.HasError)
	require.False(t, *before.HasError, "the key names a token that exists")

	require.NoError(t, client.RevokePersonalAccessToken(ctx, tokenadmin.RevokePersonalAccessTokenArgs{AccessTokenKey: &key}))
	after, err := client.GetPersonalAccessToken(ctx, tokenadmin.GetPersonalAccessTokenArgs{AccessTokenKey: &key})
	require.NoError(t, err)
	if after.HasError != nil && !*after.HasError && after.SessionToken != nil && after.SessionToken.IsValid != nil {
		assert.False(t, *after.SessionToken.IsValid, "the token read back after the revoke is not valid")
	}
}

// orgSettingsAuditOrganizationName is the organisation name of the service URL.
func orgSettingsAuditOrganizationName(t *testing.T) string {
	t.Helper()
	parsed, err := url.Parse(os.Getenv("AZDO_ORG_SERVICE_URL"))
	require.NoError(t, err)
	name := strings.Trim(parsed.Path, "/")
	require.NotEmpty(t, name, "the service URL names the organisation")
	return name
}

// orgSettingsAuditCollectionId is the id of the organisation under test, read at run time.
func orgSettingsAuditCollectionId(t *testing.T, ctx context.Context, client organization.Client) (string, *organization.Account) {
	t.Helper()
	account, err := client.GetCurrentOrganization(ctx)
	require.NoError(t, err)
	require.NotNil(t, account.Collections)
	for _, collection := range *account.Collections {
		if collection.Id != nil && collection.Name != nil && strings.EqualFold(*collection.Name, orgSettingsAuditOrganizationName(t)) {
			return *collection.Id, account
		}
	}
	require.Fail(t, "the account does not hold the organisation under test")
	return "", account
}

// AZDO_TEST_ORG_WRITE_COLLECTION opts in to the writes of the organisation's
// collection: a property under a test-acc key (added, read back, removed) and
// the avatar (replaced with a generated image, restored from the bytes read
// first). Creating, renaming, re-owning and deleting a collection are covered
// by unit tests only: they cannot be undone safely.
func TestAccOrgSettingsAuditSDK_WriteCollection(t *testing.T) {
	orgSettingsAuditWriteOptIn(t, "COLLECTION")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client := organization.NewClient(ctx, connection)
	collectionId, _ := orgSettingsAuditCollectionId(t, ctx, client)

	t.Run("property", func(t *testing.T) {
		name := testutils.GenerateResourceName()
		propertyPresent := func() bool {
			current, err := client.GetOrganization(ctx, orgSettingsAuditOrganizationName(t))
			require.NoError(t, err)
			encoded, err := json.Marshal(current.Properties)
			require.NoError(t, err)
			return strings.Contains(string(encoded), name)
		}
		t.Cleanup(func() {
			operations := []organization.PropertyOperation{{Op: "remove", Name: name}}
			if err := client.UpdateCollectionProperties(ctx, organization.UpdateCollectionPropertiesArgs{CollectionId: &collectionId, Operations: &operations}); err != nil {
				t.Errorf("removing the property %s: %v", name, err)
				return
			}
			assert.False(t, propertyPresent(), "the property read back after the removal")
		})
		operations := []organization.PropertyOperation{{Op: "add", Name: name, Value: "value"}}
		require.NoError(t, client.UpdateCollectionProperties(ctx, organization.UpdateCollectionPropertiesArgs{CollectionId: &collectionId, Operations: &operations}))
		assert.True(t, propertyPresent(), "the property read back after the add")
	})

	t.Run("avatar", func(t *testing.T) {
		prior, err := client.GetCollectionAvatar(ctx, organization.GetCollectionAvatarArgs{CollectionId: &collectionId})
		if err != nil || len(prior) == 0 {
			t.Skipf("the prior avatar cannot be read back as bytes to restore: %v", err)
		}
		mediaType := "image/png"
		t.Cleanup(func() {
			if err := client.SetCollectionAvatar(ctx, organization.SetCollectionAvatarArgs{CollectionId: &collectionId, Image: &prior, MediaType: &mediaType}); err != nil {
				t.Errorf("restoring the avatar: %v", err)
				return
			}
			restored, err := client.GetCollectionAvatar(ctx, organization.GetCollectionAvatarArgs{CollectionId: &collectionId})
			require.NoError(t, err)
			assert.Equal(t, prior, restored, "the avatar read back after the restore")
		})
		generated := orgSettingsAuditTestImage(t)
		require.NoError(t, client.SetCollectionAvatar(ctx, organization.SetCollectionAvatarArgs{CollectionId: &collectionId, Image: &generated, MediaType: &mediaType}))
		changed, err := client.GetCollectionAvatar(ctx, organization.GetCollectionAvatarArgs{CollectionId: &collectionId})
		require.NoError(t, err)
		assert.NotEqual(t, prior, changed, "the avatar read back after the write")
	})
}

// AZDO_TEST_ORG_WRITE_ORG_LOGO opts in to replacing the logo of the account
// with a generated image and putting the prior logo back (operator ruling of
// 2026-12-07, exception (ii)). The logo read route answered 404 on every GET
// tried, so while the prior logo cannot be read back as bytes the test skips
// instead of writing.
func TestAccOrgSettingsAuditSDK_WriteOrganizationLogo(t *testing.T) {
	orgSettingsAuditWriteOptIn(t, "ORG_LOGO")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client := organization.NewClient(ctx, connection)
	_, account := orgSettingsAuditCollectionId(t, ctx, client)
	require.NotNil(t, account.Id)

	prior, err := client.GetOrganizationLogo(ctx, organization.GetOrganizationLogoArgs{OrganizationId: account.Id})
	if err != nil || len(prior) == 0 {
		t.Skipf("the prior logo cannot be read back as bytes to restore: %v (status %d)", err, azuredevops.StatusCodeOf(err))
	}
	mediaType := "image/png"
	t.Cleanup(func() {
		if err := client.SetOrganizationLogo(ctx, organization.SetOrganizationLogoArgs{OrganizationId: account.Id, Image: &prior, MediaType: &mediaType}); err != nil {
			t.Errorf("restoring the logo: %v", err)
			return
		}
		restored, err := client.GetOrganizationLogo(ctx, organization.GetOrganizationLogoArgs{OrganizationId: account.Id})
		require.NoError(t, err)
		assert.Equal(t, prior, restored, "the logo read back after the restore")
	})
	generated := orgSettingsAuditTestImage(t)
	require.NoError(t, client.SetOrganizationLogo(ctx, organization.SetOrganizationLogoArgs{OrganizationId: account.Id, Image: &generated, MediaType: &mediaType}))
	changed, err := client.GetOrganizationLogo(ctx, organization.GetOrganizationLogoArgs{OrganizationId: account.Id})
	require.NoError(t, err)
	assert.NotEqual(t, prior, changed, "the logo read back after the write")
}

// orgSettingsAuditDelegatedRegistration is the registration the delegated
// authorization write tests create: a generated name, an example redirect URI
// and the narrowest scope.
func orgSettingsAuditDelegatedRegistration() *delegatedauthorization.Registration {
	name := testutils.GenerateResourceName()
	clientType := delegatedauthorization.ClientTypeValues.Confidential
	redirectUris := []string{"https://example.com/" + name}
	scopes := "vso.profile"
	return &delegatedauthorization.Registration{
		RegistrationName:        &name,
		RegistrationDescription: &name,
		ClientType:              &clientType,
		RedirectUris:            &redirectUris,
		Scopes:                  &scopes,
	}
}

// orgSettingsAuditCreateDelegatedRegistration creates a registration and removes
// it in cleanup, reading the registration list back after the removal. The
// registration's secret in the answer is never printed or stored.
func orgSettingsAuditCreateDelegatedRegistration(t *testing.T, ctx context.Context, client delegatedauthorization.Client) *delegatedauthorization.Registration {
	t.Helper()
	created, err := client.CreateRegistration(ctx, delegatedauthorization.CreateRegistrationArgs{Registration: orgSettingsAuditDelegatedRegistration()})
	require.NoError(t, err)
	require.NotNil(t, created)
	require.NotNil(t, created.RegistrationId, "the service answers the registration with its id")
	registrationId := *created.RegistrationId
	t.Cleanup(func() {
		if err := client.DeleteRegistration(ctx, delegatedauthorization.DeleteRegistrationArgs{RegistrationId: &registrationId}); err != nil {
			t.Errorf("removing the registration %s: %v", registrationId, err)
			return
		}
		listed, err := client.GetRegistrations(ctx)
		require.NoError(t, err)
		for _, registration := range *listed {
			if registration.RegistrationId != nil {
				assert.NotEqual(t, registrationId, *registration.RegistrationId, "the registration list read back after the removal")
			}
		}
	})
	return created
}

// AZDO_TEST_ORG_WRITE_DELEGATED_AUTH opts in to the registration writes of the
// DelegatedAuth client: a registration is created under a generated name, read
// back, updated (its description) and removed in cleanup, and the list is read
// back after the removal. Any non-empty value opts in. The registration is an
// application that could get into the organisation, so the variable is never
// set by an agent.
func TestAccOrgSettingsAuditSDK_WriteDelegatedAuthRegistration(t *testing.T) {
	orgSettingsAuditWriteOptIn(t, "DELEGATED_AUTH")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client := delegatedauthorization.NewClient(connection)

	created := orgSettingsAuditCreateDelegatedRegistration(t, ctx, client)
	read, err := client.GetRegistration(ctx, delegatedauthorization.GetRegistrationArgs{RegistrationId: created.RegistrationId})
	require.NoError(t, err)
	require.NotNil(t, read)
	require.NotNil(t, read.RegistrationName)
	assert.Equal(t, *created.RegistrationName, *read.RegistrationName, "the registration read back after the create")

	updated := *read
	description := testutils.GenerateResourceName()
	updated.RegistrationDescription = &description
	updated.Secret = nil
	_, err = client.UpdateRegistration(ctx, delegatedauthorization.UpdateRegistrationArgs{Registration: &updated})
	require.NoError(t, err)
	reread, err := client.GetRegistration(ctx, delegatedauthorization.GetRegistrationArgs{RegistrationId: created.RegistrationId})
	require.NoError(t, err)
	require.NotNil(t, reread)
	require.NotNil(t, reread.RegistrationDescription)
	assert.Equal(t, description, *reread.RegistrationDescription, "the registration read back after the update")
}

// AZDO_TEST_ORG_WRITE_DELEGATED_AUTH also opts in to the host authorization
// writes: a registration the test creates is authorized for the organisation's
// host, read back, and the authorization and the registration are removed in
// cleanup. Any non-empty value opts in.
func TestAccOrgSettingsAuditSDK_WriteDelegatedAuthHostAuthorization(t *testing.T) {
	orgSettingsAuditWriteOptIn(t, "DELEGATED_AUTH")
	connection := orgSettingsAuditSDKConnection(t)
	ctx := context.Background()
	client := delegatedauthorization.NewClient(connection)
	collectionId, _ := orgSettingsAuditCollectionId(t, ctx, organization.NewClient(ctx, connection))
	hostId, err := uuid.Parse(collectionId)
	require.NoError(t, err)

	created := orgSettingsAuditCreateDelegatedRegistration(t, ctx, client)
	registrationId := *created.RegistrationId
	// Registered first, so it is cleaned up after the authorization below (cleanups run last in, first out).
	t.Cleanup(func() {
		if err := client.DeleteHostAuthorization(ctx, delegatedauthorization.DeleteHostAuthorizationArgs{RegistrationId: &registrationId, HostId: &hostId}); err != nil {
			t.Errorf("removing the host authorization of %s: %v", registrationId, err)
			return
		}
		after, err := client.GetHostAuthorization(ctx, delegatedauthorization.GetHostAuthorizationArgs{HostId: &hostId, RegistrationId: &registrationId})
		require.NoError(t, err)
		if after != nil && after.IsValid != nil {
			assert.False(t, *after.IsValid, "the host authorization read back after the removal")
		}
	})

	decision, err := client.AuthorizeHost(ctx, delegatedauthorization.AuthorizeHostArgs{RegistrationId: &registrationId, HostId: &hostId})
	require.NoError(t, err)
	if decision != nil && decision.HasError != nil {
		require.False(t, *decision.HasError, "the service accepted the host authorization")
	}
	authorized, err := client.GetHostAuthorization(ctx, delegatedauthorization.GetHostAuthorizationArgs{HostId: &hostId, RegistrationId: &registrationId})
	require.NoError(t, err)
	require.NotNil(t, authorized, "the host authorization read back after the write")
	if authorized.RegistrationId != nil {
		assert.Equal(t, registrationId, *authorized.RegistrationId)
	}
}
