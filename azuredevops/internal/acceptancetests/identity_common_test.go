//go:build all || data_identity || resource_identity

package acceptancetests

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const identityGroupNode = "betterado_group.test"

// identityResourceDirectClient builds an AggregatedClient from the AZDO env vars; the
// provider the test harness starts runs in another process.
func identityResourceDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// checkIdentityResourceDestroyed checks that the groups the test created are gone: the
// service keeps serving a deleted group's identity, but without isActive.
func checkIdentityResourceDestroyed(s *terraform.State) error {
	clients, err := identityResourceDirectClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_group" {
			continue
		}
		descriptor := res.Primary.Attributes["descriptor"]
		if descriptor == "" {
			continue
		}
		if err := testutils.EventuallyGone(func() error {
			records, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SubjectDescriptors: &descriptor})
			if err != nil {
				return err
			}
			if records != nil {
				for _, rec := range *records {
					if rec.Id != nil && rec.IsActive != nil && *rec.IsActive {
						return fmt.Errorf("identity %s of group %s is still served", rec.Id, res.Primary.ID)
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// hclIdentityGroupOnly creates a project group in the shared fixture project and reads its
// identity.
func hclIdentityGroupOnly(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %[2]q
}

data "betterado_identity" "group" {
  subject_descriptor = betterado_group.test.descriptor
}
`, SharedFixtureProjectName, groupName)
}
