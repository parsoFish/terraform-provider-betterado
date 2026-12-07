//go:build (all || data_oauth_host_authorization) && !exclude_data_oauth_host_authorization

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccOAuthHostAuthorizationDataSource_notFound looks up the host
// authorization of a registration that does not exist. It writes nothing: it
// checks, against the live service, that the data source resolves the
// organization's host id, reaches the HostAuthorization route and reports an
// absent authorization as a clear error. The data source returning a found
// authorization is covered by TestAccOAuthHostAuthorization_complete, which
// needs the write opt-in.
func TestAccOAuthHostAuthorizationDataSource_notFound(t *testing.T) {
	missing := uuid.NewString()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_oauth_host_authorization" "missing" {
  registration_id = %q
}
`, missing),
				ExpectError: regexp.MustCompile(`OAuth host authorization not found`),
			},
		},
	})
}
