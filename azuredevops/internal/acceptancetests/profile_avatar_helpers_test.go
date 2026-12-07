//go:build all || data_profile_avatar || resource_profile_avatar

package acceptancetests

import (
	"encoding/base64"
	"os"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/profileavatar"
)

// profileAvatarBasicAuth builds the Authorization header value for a personal access token.
func profileAvatarBasicAuth(pat string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("_:"+pat))
}

// profileAvatarLiveClient builds a client for read-back from the test environment.
func profileAvatarLiveClient(t testing.TB) profileavatar.Client {
	t.Helper()
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	if pat == "" || orgURL == "" {
		t.Skip("AZDO_PERSONAL_ACCESS_TOKEN / AZDO_ORG_SERVICE_URL not set")
	}
	return profileavatar.NewClient(orgURL, profileAvatarBasicAuth(pat))
}
