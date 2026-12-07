//go:build (all || data_oauth_app_registration) && !exclude_data_oauth_app_registration

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccOAuthAppRegistrationDataSource_notFound reads a registration id that
// no registration has. It writes nothing: it checks, against the live service,
// that the data source reaches the DelegatedAuth route and reports the
// service's "Client registration not found" as a clear error. The data source
// returning a found registration is covered by
// TestAccOAuthAppRegistration_complete, which needs the write opt-in.
func TestAccOAuthAppRegistrationDataSource_notFound(t *testing.T) {
	missing := uuid.NewString()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_oauth_app_registration" "missing" {
  registration_id = %q
}
`, missing),
				ExpectError: regexp.MustCompile(`OAuth app registration not found`),
			},
		},
	})
}
