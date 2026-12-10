//go:build all
// +build all

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccIdentityDataSources_Framework is the top-level test that groups the three
// framework-migrated identity data sources under a single test name so the WI-6
// quality gate can run them all with:
//
//	go test -tags all -run TestAccIdentityDataSources_Framework ./azuredevops/internal/acceptancetests/
func TestAccIdentityDataSources_Framework(t *testing.T) {
	t.Run("IdentityGroup", TestAccIdentityGroupDataSource_Framework_Read)
	t.Run("IdentityGroups", TestAccIdentityGroupsDataSource_Framework_Read)
	t.Run("IdentityUser", TestAccIdentityUserDataSource_Framework_Read)
}

// TestAccIdentityGroupDataSource_Framework_Read verifies that data.betterado_identity_group
// populates descriptor and subject_descriptor when given a group name and project_id,
// using the muxed (framework) provider. The idempotency re-plan must be clean.
//
// Uses the persistent shared project (betterado-standing-demo) — the ADO org is
// at the 1000-project cap so resource "betterado_project" creates fail.
func TestAccIdentityGroupDataSource_Framework_Read(t *testing.T) {
	tfNode := "data.betterado_identity_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityGroupFrameworkRead(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					captureIdentityGroupEvidence(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityGroupFrameworkRead(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIdentityGroupsDataSource_Framework_Read verifies that data.betterado_identity_groups
// populates the groups set (id, name, descriptor, subject_descriptor and the identity
// fields) when given a project_id, with an id derived from project_id, using the muxed
// (framework) provider.
//
// Uses the persistent shared project (betterado-standing-demo).
func TestAccIdentityGroupsDataSource_Framework_Read(t *testing.T) {
	tfNode := "data.betterado_identity_groups.test"
	var firstID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityGroupsFrameworkRead(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "groups.#"),
					checkIdentityGroupsDerivedID(tfNode, &firstID),
					identityGroupsCheckGroup(tfNode, identityGroupsBuiltInGroup("Build Administrators"), identityGroupsBuiltInChecks),
					captureIdentityGroupsEvidence(tfNode),
				),
			},
			// Refresh: the id is derived from project_id, so a second read gives the same one.
			{
				Config: hclIdentityGroupsFrameworkRead(),
				Check:  checkIdentityGroupsDerivedID(tfNode, &firstID),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityGroupsFrameworkRead(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIdentityUserDataSource_Framework_Read verifies that data.betterado_identity_user
// populates descriptor and subject_descriptor when given a name (and optional search_filter),
// using the muxed (framework) provider.
//
// Uses "Project Collection Build Service ({OrgName})" — the collection-level ADO build
// service identity that is always present in every organisation, regardless of whether
// any pipelines have been run. The org name is extracted at apply time from
// betterado_client_config.organization_url so no hard-coded org name is needed.
func TestAccIdentityUserDataSource_Framework_Read(t *testing.T) {
	tfNode := "data.betterado_identity_user.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityUserFrameworkRead(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityUserFrameworkRead(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkIdentityGroupsDerivedID asserts the data source id is derived from project_id and
// is the same on every read (first holds the id seen by the previous step).
func checkIdentityGroupsDerivedID(tfNode string, first *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		want := "identity-groups-" + rs.Primary.Attributes["project_id"]
		if got := rs.Primary.ID; got != want {
			return fmt.Errorf("id = %q, want %q", got, want)
		}
		if *first != "" && *first != rs.Primary.ID {
			return fmt.Errorf("id changed between reads: %q then %q", *first, rs.Primary.ID)
		}
		*first = rs.Primary.ID
		return nil
	}
}

// identityGroupsBuiltInChecks asserts the identity fields of the built-in Build Administrators group.
func identityGroupsBuiltInChecks(attrs map[string]string, prefix string) error {
	for key, want := range map[string]string{
		"is_container":               "true",
		"is_active":                  "true",
		"meta_type_id":               "255",
		"properties.SchemaClassName": "Group",
		"properties.ScopeName":       SharedFixtureProjectName,
		"master_id":                  attrs[prefix+"id"],
	} {
		if err := identityGroupsAttrEquals(attrs, prefix, key, want); err != nil {
			return err
		}
	}
	for _, key := range []string{"id", "descriptor", "subject_descriptor", "resource_version"} {
		if attrs[prefix+key] == "" {
			return fmt.Errorf("%s%s is not set", prefix, key)
		}
	}
	return nil
}

// captureIdentityGroupsEvidence records the identities GET the data source reads, for the
// first group of the data source. Best-effort: a failure never fails the test.
func captureIdentityGroupsEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		identityID := rs.Primary.Attributes["groups.0.id"]
		clients, err := identityGetDirectClient()
		if identityID == "" || err != nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		identityObj, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{
			IdentityId: converter.String(identityID),
		})
		if err != nil || identityObj == nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		url := fmt.Sprintf("%s/_apis/identities?identityIds=%s&api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), identityID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-identity-groups", url, identityObj)
		return nil
	}
}

// captureIdentityGroupEvidence performs a live ADO API GET of the identity group and
// persists the response as forge demo live-evidence. Best-effort: failures are ignored
// so they never cause a test assertion failure.
func captureIdentityGroupEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		identityID := res.Primary.ID
		if identityID == "" {
			return nil
		}
		clients, err := identityGetDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort evidence capture: client failure never fails the test
		}
		identityObj, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{
			IdentityId: converter.String(identityID),
		})
		if err != nil || identityObj == nil {
			return nil //nolint:nilerr // best-effort evidence capture: API failure never fails the test
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		url := fmt.Sprintf("%s/_apis/identities?identityIds=%s&api-version=7.1", orgURL, identityID)
		_ = testutils.CaptureLiveEvidence("identity-group-acceptance", url, identityObj)
		return nil
	}
}

// identityGetDirectClient builds an AggregatedClient directly from AZDO env vars.
// Used by evidence helpers: the provider the test harness starts runs in another process.
func identityGetDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// hclIdentityGroupFrameworkRead looks up "Build Administrators" in the shared project.
// The identity group name uses the ADO format [ProjectName]\GroupName.
// SharedFixtureProjectName is "betterado-standing-demo" (a constant), so the name
// is constructed in Go before being embedded as a literal HCL string.
func hclIdentityGroupFrameworkRead() string {
	groupName := fmt.Sprintf("[%s]\\Build Administrators", SharedFixtureProjectName)
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_identity_group" "test" {
  project_id = data.betterado_project.shared.id
  name       = %[2]q
}
`, SharedFixtureProjectName, groupName)
}

// hclIdentityGroupsFrameworkRead lists all identity groups in the shared project.
func hclIdentityGroupsFrameworkRead() string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_identity_groups" "test" {
  project_id = data.betterado_project.shared.id
}
`, SharedFixtureProjectName)
}

// hclIdentityUserFrameworkRead looks up the "Project Collection Build Service ({OrgName})"
// identity user by DisplayName. This is the collection-level build service account that is
// a permanent system identity present in every ADO organisation, so it is always findable
// without creating new projects or user entitlements. The org name is extracted at apply
// time from betterado_client_config.organization_url.
func hclIdentityUserFrameworkRead() string {
	return `
data "betterado_client_config" "current" {}

data "betterado_identity_user" "test" {
  name          = "Project Collection Build Service (${compact(split("/", data.betterado_client_config.current.organization_url))[2]})"
  search_filter = "DisplayName"
}
`
}
