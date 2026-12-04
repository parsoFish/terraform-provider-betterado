//go:build (all || data_identity) && !exclude_data_identity

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// captureIdentityDataSourceEvidence reads the identity the data source returned straight
// from the API and keeps the response as live evidence. Best effort.
func captureIdentityDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		clients, err := identityResourceDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort evidence capture never fails the test
		}
		rec, err := clients.IdentityClient.ReadIdentity(clients.Ctx, identity.ReadIdentityArgs{
			IdentityId: converter.String(res.Primary.ID),
		})
		if err != nil || rec == nil {
			return nil //nolint:nilerr // best-effort evidence capture never fails the test
		}
		url := fmt.Sprintf("%s/_apis/identities/%s?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-identity", url, rec)
		return nil
	}
}

// TestAccIdentityDataSource_byKeys reads the identity of a project group the test creates
// by its subject descriptor, then by the id, the legacy descriptor and the descriptor-by-id
// lookup, and expects the same identity each time.
func TestAccIdentityDataSource_byKeys(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	bySubject := "data.betterado_identity.by_subject"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIdentityResourceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclIdentityDataSourceByKeys(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(bySubject, "id"),
					resource.TestCheckResourceAttrPair(bySubject, "subject_descriptor", identityGroupNode, "descriptor"),
					resource.TestCheckResourceAttrSet(bySubject, "descriptor"),
					resource.TestCheckResourceAttr(bySubject, "provider_display_name", fmt.Sprintf("[%s]\\%s", SharedFixtureProjectName, groupName)),
					resource.TestCheckResourceAttr(bySubject, "is_container", "true"),
					resource.TestCheckResourceAttr(bySubject, "is_active", "true"),
					resource.TestCheckResourceAttrSet(bySubject, "meta_type_id"),
					resource.TestCheckResourceAttrSet(bySubject, "resource_version"),
					resource.TestCheckResourceAttr(bySubject, "properties.SchemaClassName", "Group"),
					resource.TestCheckResourceAttr(bySubject, "properties.Account", groupName),
					// the same identity through the other keys
					resource.TestCheckResourceAttrPair("data.betterado_identity.by_id", "id", bySubject, "id"),
					resource.TestCheckResourceAttrPair("data.betterado_identity.by_id", "descriptor", bySubject, "descriptor"),
					resource.TestCheckResourceAttrPair("data.betterado_identity.by_id", "subject_descriptor", bySubject, "subject_descriptor"),
					resource.TestCheckResourceAttrPair("data.betterado_identity.by_descriptor", "id", bySubject, "id"),
					resource.TestCheckResourceAttrPair("data.betterado_identity.by_descriptor", "subject_descriptor", bySubject, "subject_descriptor"),
					resource.TestCheckResourceAttrPair("data.betterado_identity.by_id_descriptor_lookup", "id", bySubject, "id"),
					resource.TestCheckResourceAttrPair("data.betterado_identity.by_id_descriptor_lookup", "descriptor", bySubject, "descriptor"),
					// membership and the property filter
					resource.TestCheckResourceAttr("data.betterado_identity.direct", "members.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_identity.direct", "member_ids.#", "1"),
					resource.TestCheckResourceAttrPair("data.betterado_identity.direct", "member_ids.0", "data.betterado_identity.child", "id"),
					checkIdentityListContains("data.betterado_identity.child", "member_of", bySubject, "descriptor"),
					resource.TestCheckResourceAttr("data.betterado_identity.filtered", "properties.Account", groupName),
					captureIdentityDataSourceEvidence(bySubject),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityDataSourceByKeys(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclIdentityDataSourceByKeys(groupName string) string {
	return hclIdentityGroupOnly(groupName) + `
data "betterado_identity" "by_subject" {
  subject_descriptor = betterado_group.test.descriptor
}

data "betterado_identity" "by_id" {
  id = data.betterado_identity.by_subject.id
}

data "betterado_identity" "by_descriptor" {
  descriptor = data.betterado_identity.by_subject.descriptor
}

data "betterado_identity" "by_id_descriptor_lookup" {
  id           = data.betterado_identity.by_subject.id
  is_master_id = false
}

resource "betterado_group" "child" {
  scope        = data.betterado_project.shared.id
  display_name = "${betterado_group.test.display_name}-child"
}

resource "betterado_group_membership" "link" {
  group   = betterado_group.test.id
  mode    = "overwrite"
  members = [betterado_group.child.id]
}

data "betterado_identity" "direct" {
  id               = data.betterado_identity.by_subject.id
  query_membership = "Direct"

  depends_on = [betterado_group_membership.link]
}

data "betterado_identity" "child" {
  subject_descriptor = betterado_group.child.descriptor
  query_membership   = "Direct"

  depends_on = [betterado_group_membership.link]
}

data "betterado_identity" "filtered" {
  id                = data.betterado_identity.by_subject.id
  properties_filter = "Account"
}
`
}

// TestAccIdentityDataSource_serviceIdentity reads the collection-level build service
// identity, which the service always has, by its id.
func TestAccIdentityDataSource_serviceIdentity(t *testing.T) {
	node := "data.betterado_identity.service"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityDataSourceService(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_identity_user.build_service", "id"),
					resource.TestCheckResourceAttrSet(node, "descriptor"),
					resource.TestCheckResourceAttrSet(node, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(node, "custom_display_name"),
					resource.TestCheckResourceAttrSet(node, "provider_display_name"),
					resource.TestCheckResourceAttr(node, "is_container", "false"),
					resource.TestCheckResourceAttr(node, "is_active", "true"),
					resource.TestCheckResourceAttrSet(node, "meta_type_id"),
					resource.TestCheckResourceAttr(node, "properties.SchemaClassName", "User"),
					captureIdentityDataSourceEvidence(node),
				),
			},
			{
				Config:             hclIdentityDataSourceService(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclIdentityDataSourceService() string {
	return `
data "betterado_client_config" "current" {}

data "betterado_identity_user" "build_service" {
  name          = "Project Collection Build Service (${compact(split("/", data.betterado_client_config.current.organization_url))[2]})"
  search_filter = "DisplayName"
}

data "betterado_identity" "service" {
  id                = data.betterado_identity_user.build_service.id
  properties_filter = "*"
}
`
}

// checkIdentityListContains checks that one of the elements of the list attribute equals
// another node's attribute: a group is also a member of groups the service puts it in.
func checkIdentityListContains(node, listAttr, otherNode, otherAttr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		other, ok := s.RootModule().Resources[otherNode]
		if !ok {
			return fmt.Errorf("%s not found in state", otherNode)
		}
		want := other.Primary.Attributes[otherAttr]
		if want == "" {
			return fmt.Errorf("%s.%s is not set", otherNode, otherAttr)
		}
		count, err := strconv.Atoi(res.Primary.Attributes[listAttr+".#"])
		if err != nil {
			return fmt.Errorf("%s.%s has no element count: %w", node, listAttr, err)
		}
		for i := 0; i < count; i++ {
			if res.Primary.Attributes[fmt.Sprintf("%s.%d", listAttr, i)] == want {
				return nil
			}
		}
		return fmt.Errorf("%s.%s does not contain %q", node, listAttr, want)
	}
}

// TestAccIdentityDataSource_defaultTeam reads the identity of the shared project's default
// team, which the service serves with a master id, and its direct members.
func TestAccIdentityDataSource_defaultTeam(t *testing.T) {
	node := "data.betterado_identity.team"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityDataSourceDefaultTeam(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_identity_group.team", "id"),
					resource.TestCheckResourceAttrPair(node, "master_id", node, "id"),
					resource.TestCheckResourceAttr(node, "is_container", "true"),
					resource.TestCheckResourceAttrSet(node, "members.#"),
					resource.TestCheckResourceAttrSet(node, "member_ids.#"),
					resource.TestCheckResourceAttrSet(node, "member_of.#"),
					resource.TestCheckResourceAttr(node, "properties.SchemaClassName", "Group"),
					captureIdentityDataSourceEvidence(node),
				),
			},
			{
				Config:             hclIdentityDataSourceDefaultTeam(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclIdentityDataSourceDefaultTeam() string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_identity_group" "team" {
  project_id = data.betterado_project.shared.id
  name       = "[%[1]s]\\%[1]s Team"
}

data "betterado_identity" "team" {
  id               = data.betterado_identity_group.team.id
  query_membership = "Direct"
}
`, SharedFixtureProjectName)
}
