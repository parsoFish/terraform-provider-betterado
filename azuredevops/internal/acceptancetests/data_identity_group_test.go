//go:build (all || data_identity_group) && !exclude_data_identity_group

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccIdentityGroupDataSource looks a built-in group up by a name that
// differs in case from the canonical one, and checks the identity fields the
// data source reads back. It runs against the shared fixture project.
func TestAccIdentityGroupDataSource(t *testing.T) {
	tfNode := "data.betterado_identity_group.test"
	canonical := fmt.Sprintf("[%s]\\Contributors", SharedFixtureProjectName)
	configured := strings.ToLower(canonical)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityGroupAccConfig(configured, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "subject_descriptor"),
					// The configured spelling is kept; the canonical one is read back.
					resource.TestCheckResourceAttr(tfNode, "name", configured),
					resource.TestCheckResourceAttr(tfNode, "provider_display_name", canonical),
					resource.TestCheckResourceAttr(tfNode, "is_container", "true"),
					resource.TestCheckResourceAttr(tfNode, "is_active", "true"),
					resource.TestCheckResourceAttr(tfNode, "meta_type_id", "255"),
					resource.TestCheckResourceAttrPair(tfNode, "master_id", tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "resource_version"),
					resource.TestCheckResourceAttr(tfNode, "properties.ScopeType", "TeamProject"),
					resource.TestCheckResourceAttr(tfNode, "properties.ScopeName", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(tfNode, "member_of.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "members.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "member_ids.#", "0"),
					identityGroupAccEvidence(tfNode),
				),
			},
			{
				Config:             hclIdentityGroupAccConfig(configured, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIdentityGroupDataSource_Membership reads the membership of two built-in
// groups with query_membership, with the listing filters set, then switches the
// membership query off.
func TestAccIdentityGroupDataSource_Membership(t *testing.T) {
	parent := "data.betterado_identity_group.test"
	valid := "data.betterado_identity_group.valid_users"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityGroupAccConfig(fmt.Sprintf("[%s]\\Build Administrators", SharedFixtureProjectName), `
  query_membership = "direct"
  include_deleted  = true
  recurse          = true
  property_names   = ["*"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(parent, "query_membership", "direct"),
					resource.TestCheckResourceAttr(parent, "include_deleted", "true"),
					resource.TestCheckResourceAttr(parent, "recurse", "true"),
					resource.TestCheckResourceAttr(parent, "property_names.#", "1"),
					resource.TestCheckResourceAttr(parent, "property_names.0", "*"),
					resource.TestCheckResourceAttrSet(parent, "member_of.0"),
					resource.TestCheckResourceAttrSet(parent, "properties.Account"),
					resource.TestCheckResourceAttrSet(valid, "members.0"),
					resource.TestCheckResourceAttrSet(valid, "member_ids.0"),
				),
			},
			{
				Config: hclIdentityGroupAccConfig(fmt.Sprintf("[%s]\\Build Administrators", SharedFixtureProjectName), `
  query_membership = "direct"
  include_deleted  = true
  recurse          = true
  property_names   = ["*"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclIdentityGroupAccConfig(fmt.Sprintf("[%s]\\Build Administrators", SharedFixtureProjectName), `
  query_membership = "none"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(parent, "query_membership", "none"),
					resource.TestCheckResourceAttr(parent, "member_of.#", "0"),
					resource.TestCheckResourceAttr(valid, "members.#", "0"),
				),
			},
		},
	})
}

// TestAccIdentityGroupDataSource_Validation checks that bad lookup input is
// refused at plan time.
func TestAccIdentityGroupDataSource_Validation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclIdentityGroupAccConfig("   ", ""),
				ExpectError: regexp.MustCompile(`must\s+not\s+be\s+empty\s+or\s+blank`),
			},
			{
				Config: `
data "betterado_identity_group" "test" {
  project_id = "not-a-uuid"
  name       = "Contributors"
}`,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`),
			},
			{
				Config: hclIdentityGroupAccConfig("Contributors", `
  query_membership = "everyone"`),
				ExpectError: regexp.MustCompile(`query_membership`),
			},
		},
	})
}

// hclIdentityGroupAccConfig looks groupName up in the shared project. extra is
// extra attribute lines for the lookup. A second lookup of the project's
// Project Valid Users group shares the extra lines so the membership shows.
func hclIdentityGroupAccConfig(groupName string, extra string) string {
	config := fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_identity_group" "test" {
  project_id = data.betterado_project.shared.id
  name       = %[2]q
  # extra
}

data "betterado_identity_group" "valid_users" {
  project_id = data.betterado_project.shared.id
  name       = "[${data.betterado_project.shared.name}]\\Project Valid Users"
  # extra
}
`, SharedFixtureProjectName, groupName)
	return strings.ReplaceAll(config, "  # extra", extra)
}

// identityGroupAccEvidence persists a live GET of the group as forge demo
// live-evidence. Best-effort: a failure never fails the test.
func identityGroupAccEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok || res.Primary.ID == "" {
			return nil
		}
		clients, err := client.GetAzdoClient(
			context.Background(),
			azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
			os.Getenv("AZDO_ORG_SERVICE_URL"),
		)
		if err != nil {
			return nil //nolint:nilerr // best-effort evidence capture: client failure never fails the test
		}
		got, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{
			IdentityId: converter.String(res.Primary.ID),
		})
		if err != nil || got == nil {
			return nil //nolint:nilerr // best-effort evidence capture: API failure never fails the test
		}
		url := fmt.Sprintf("%s/_apis/identities/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-identity-group", url, got)
		return nil
	}
}
