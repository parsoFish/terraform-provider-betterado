//go:build (all || data_identities) && !exclude_data_identities

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// identitiesAccUnknownSocialDescriptor is a social descriptor no identity holds.
const identitiesAccUnknownSocialDescriptor = "msa.00000000000000000000000000000000"

const (
	identitiesAccGroupNode     = "data.betterado_identity_group.group"
	identitiesAccByIDNode      = "data.betterado_identities.by_id"
	identitiesAccByDescNode    = "data.betterado_identities.by_descriptor"
	identitiesAccBySubjectNode = "data.betterado_identities.by_subject"
	identitiesAccBySocialNode  = "data.betterado_identities.by_social"
)

// identitiesAccConfig looks up the Build Administrators group of the shared
// fixture project and then reads it back through betterado_identities by each
// key kind. membership and restricted are the non-default knobs of the by-id
// lookup; the update step changes them.
func identitiesAccConfig(membership string, restricted bool) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_identity_group" "group" {
  project_id = data.betterado_project.shared.id
  name       = %[5]q
}

data "betterado_identities" "by_id" {
  identity_ids                  = [data.betterado_identity_group.group.id]
  property_names                = ["*"]
  query_membership              = %[2]q
  include_restricted_visibility = %[3]t
}

data "betterado_identities" "by_descriptor" {
  descriptors = [data.betterado_identity_group.group.descriptor]
}

data "betterado_identities" "by_subject" {
  subject_descriptors = [data.betterado_identity_group.group.subject_descriptor]
}

data "betterado_identities" "by_social" {
  social_descriptors = [%[4]q]
}
`, SharedFixtureProjectName, membership, restricted,
		identitiesAccUnknownSocialDescriptor,
		fmt.Sprintf("[%s]\\Build Administrators", SharedFixtureProjectName))
}

func identitiesAccDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// identitiesAccCheckReadBack compares the by_id lookup with the same batch
// request sent straight to the service, and captures the evidence.
func identitiesAccCheckReadBack(membership string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		group := s.RootModule().Resources[identitiesAccGroupNode]
		if group == nil {
			return fmt.Errorf("%s not in state", identitiesAccGroupNode)
		}
		id, err := uuid.Parse(group.Primary.ID)
		if err != nil {
			return fmt.Errorf("group id %q: %w", group.Primary.ID, err)
		}
		clients, err := identitiesAccDirectClient()
		if err != nil {
			return err
		}
		qm := identity.QueryMembership(membership)
		live, err := clients.IdentityClient.ReadIdentityBatch(context.Background(), identity.ReadIdentityBatchArgs{
			BatchInfo: &identity.IdentityBatchInfo{IdentityIds: &[]uuid.UUID{id}, QueryMembership: &qm},
		})
		if err != nil {
			return fmt.Errorf("reading the identity from the service: %w", err)
		}
		if live == nil || len(*live) != 1 || (*live)[0].Id == nil || *(*live)[0].Id != id {
			return fmt.Errorf("the service did not return exactly identity %s: %+v", id, live)
		}
		state := s.RootModule().Resources[identitiesAccByIDNode].Primary.Attributes
		if got := state["identities.0.descriptor"]; got != *(*live)[0].Descriptor {
			return fmt.Errorf("identities.0.descriptor = %q, the service says %q", got, *(*live)[0].Descriptor)
		}
		if got := state["identities.0.provider_display_name"]; got != *(*live)[0].ProviderDisplayName {
			return fmt.Errorf("identities.0.provider_display_name = %q, the service says %q", got, *(*live)[0].ProviderDisplayName)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/identities?identityIds=%s&queryMembership=%s&api-version=7.1", orgURL, id, membership)
		_ = testutils.CaptureLiveEvidence("acceptance-data-identities", url, live)
		return nil
	}
}

// TestAccIdentitiesDataSource_lookupByKeys looks up one built-in project group
// by identity id, descriptor and subject descriptor and asserts what each
// lookup returns, then changes the membership expansion.
func TestAccIdentitiesDataSource_lookupByKeys(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: identitiesAccConfig("direct", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(identitiesAccByIDNode, "id"),
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "query_membership", "direct"),
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "include_restricted_visibility", "true"),
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "property_names.#", "1"),
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "identities.#", "1"),
					resource.TestCheckResourceAttrPair(identitiesAccByIDNode, "identities.0.id", identitiesAccGroupNode, "id"),
					resource.TestCheckResourceAttrPair(identitiesAccByIDNode, "identities.0.descriptor", identitiesAccGroupNode, "descriptor"),
					resource.TestCheckResourceAttrPair(identitiesAccByIDNode, "identities.0.subject_descriptor", identitiesAccGroupNode, "subject_descriptor"),
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "identities.0.is_container", "true"),
					resource.TestMatchResourceAttr(identitiesAccByIDNode, "identities.0.provider_display_name", regexp.MustCompile(`(?i)Build Administrators`)),
					resource.TestCheckResourceAttrSet(identitiesAccByIDNode, "identities.0.members.#"),
					resource.TestCheckResourceAttrSet(identitiesAccByIDNode, "identities.0.properties.%"),

					resource.TestCheckResourceAttr(identitiesAccByDescNode, "identities.#", "1"),
					resource.TestCheckResourceAttrPair(identitiesAccByDescNode, "identities.0.id", identitiesAccGroupNode, "id"),
					resource.TestCheckResourceAttrPair(identitiesAccByDescNode, "descriptors.0", identitiesAccGroupNode, "descriptor"),

					resource.TestCheckResourceAttr(identitiesAccBySubjectNode, "identities.#", "1"),
					resource.TestCheckResourceAttrPair(identitiesAccBySubjectNode, "identities.0.id", identitiesAccGroupNode, "id"),
					resource.TestCheckResourceAttrPair(identitiesAccBySubjectNode, "subject_descriptors.0", identitiesAccGroupNode, "subject_descriptor"),

					// A social descriptor nobody holds matches no identity: an empty list, not an error.
					resource.TestCheckResourceAttr(identitiesAccBySocialNode, "social_descriptors.#", "1"),
					resource.TestCheckResourceAttr(identitiesAccBySocialNode, "identities.#", "0"),

					identitiesAccCheckReadBack("direct"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             identitiesAccConfig("direct", true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: another membership expansion and the default visibility.
			{
				Config: identitiesAccConfig("expanded", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "query_membership", "expanded"),
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "include_restricted_visibility", "false"),
					resource.TestCheckResourceAttr(identitiesAccByIDNode, "identities.#", "1"),
					identitiesAccCheckReadBack("expanded"),
				),
			},
		},
	})
}
