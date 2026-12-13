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

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The write routes of the SDK clients the org-settings-audit work added. Each one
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
// first). The provider never creates, renames, re-owns or deletes a collection:
// those cannot be undone safely.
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
