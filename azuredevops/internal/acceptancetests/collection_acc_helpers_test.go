//go:build all || resource_collection || resource_collection_avatar || resource_collection_properties || data_collection_avatar

package acceptancetests

import (
	"encoding/base64"
	"os"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

// collectionLiveClient builds a collection client from the AZDO environment, for
// read-back and CheckDestroy (the provider factories do not expose their client).
func collectionLiveClient(t *testing.T) orgcollection.Client {
	t.Helper()
	testutils.PreCheck(t, nil)
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	if orgURL == "" || pat == "" {
		t.Fatal("AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN must be set")
	}
	return orgcollection.NewClient(orgURL, "Basic "+base64.StdEncoding.EncodeToString([]byte(":"+pat)))
}
