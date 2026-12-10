//go:build (all || data_user_entitlement) && !exclude_data_user_entitlement

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// userEntitlementDataSourceSubject is an entitlement already in the
// organisation, read with GET only: the test adds no user and no licence.
type userEntitlementDataSourceSubject struct {
	id            string
	principalName string
	descriptor    string
	licenceName   string
	status        string
}

func userEntitlementDataSourceExistingSubject(t *testing.T) userEntitlementDataSourceSubject {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Skipf("no client to look up an existing user entitlement: %v", err)
	}
	page, err := clients.MemberEntitleManagementClient.SearchUserEntitlements(context.Background(),
		memberentitlementmanagement.SearchUserEntitlementsArgs{})
	if err != nil {
		t.Skipf("cannot search the organisation's user entitlements: %v", err)
	}
	if page != nil && page.Members != nil {
		for _, m := range *page.Members {
			if m.Id == nil || m.User == nil || m.User.PrincipalName == nil || m.User.Descriptor == nil || m.AccessLevel == nil ||
				m.AccessLevel.LicenseDisplayName == nil || m.AccessLevel.Status == nil {
				continue
			}
			return userEntitlementDataSourceSubject{
				id:            m.Id.String(),
				principalName: *m.User.PrincipalName,
				descriptor:    *m.User.Descriptor,
				licenceName:   *m.AccessLevel.LicenseDisplayName,
				status:        string(*m.AccessLevel.Status),
			}
		}
	}
	t.Skip("the organisation has no user entitlement to read")
	return userEntitlementDataSourceSubject{}
}

// TestAccUserEntitlementDataSource_ReadsExisting reads an existing user
// entitlement by id, by principal name and by descriptor and compares the data source with
// the API.
func TestAccUserEntitlementDataSource_ReadsExisting(t *testing.T) {
	subject := userEntitlementDataSourceExistingSubject(t)
	byID := "data.betterado_user_entitlement.by_id"
	byName := "data.betterado_user_entitlement.by_name"
	byDescriptor := "data.betterado_user_entitlement.by_descriptor"

	check := func(node string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(node, "id", subject.id),
			resource.TestCheckResourceAttr(node, "principal_name", subject.principalName),
			resource.TestCheckResourceAttr(node, "license_display_name", subject.licenceName),
			resource.TestCheckResourceAttr(node, "license_status", subject.status),
			resource.TestCheckResourceAttrSet(node, "account_license_type"),
			resource.TestCheckResourceAttrSet(node, "licensing_source"),
			resource.TestCheckResourceAttrSet(node, "assignment_source"),
			resource.TestCheckResourceAttrSet(node, "descriptor"),
			resource.TestCheckResourceAttrSet(node, "display_name"),
			resource.TestCheckResourceAttrSet(node, "subject_kind"),
			resource.TestCheckResourceAttrSet(node, "origin"),
			resource.TestCheckResourceAttrSet(node, "origin_id"),
			resource.TestCheckResourceAttrSet(node, "domain"),
			resource.TestCheckResourceAttrSet(node, "mail_address"),
			resource.TestCheckResourceAttrSet(node, "github_license_type"),
			resource.TestCheckResourceAttrSet(node, "account_entitlement.rights_level"),
			resource.TestCheckResourceAttrSet(node, "account_entitlement.origin"),
			resource.TestCheckResourceAttrSet(node, "account_entitlement.assignment_date"),
			resource.TestCheckResourceAttrSet(node, "account_entitlement.last_updated"),
			resource.TestCheckResourceAttrSet(node, "date_created"),
			resource.TestCheckResourceAttrSet(node, "last_accessed_date"),
			resource.TestCheckResourceAttrSet(node, "is_deleted_in_origin"),
			resource.TestCheckResourceAttrSet(node, "group_assignments.#"),
			resource.TestCheckResourceAttrSet(node, "project_entitlements.#"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclUserEntitlementDataSource(subject),
				Check: resource.ComposeTestCheckFunc(
					check(byID),
					check(byName),
					check(byDescriptor),
					resource.TestCheckResourceAttr(byDescriptor, "descriptor", subject.descriptor),
					checkUserEntitlementDataSourceMatchesAPI(byID),
					checkUserEntitlementDataSourceMatchesAPI(byDescriptor),
					resource.TestCheckResourceAttrPair(byID, "descriptor", byName, "descriptor"),
					resource.TestCheckResourceAttrPair(byID, "id", byDescriptor, "id"),
				),
			},
			// Idempotency: re-plan must show no diff.
			{
				Config:             hclUserEntitlementDataSource(subject),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccUserEntitlementDataSource_UnknownUser: a lookup that matches nothing
// is an error that says so.
func TestAccUserEntitlementDataSource_UnknownUser(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `data "betterado_user_entitlement" "missing" { principal_name = "nobody-at-all@contoso.example" }`,
				ExpectError: regexp.MustCompile(`no user entitlement with principal name`),
			},
		},
	})
}

func checkUserEntitlementDataSourceMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in the state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}
		page, err := clients.MemberEntitleManagementClient.SearchUserEntitlements(context.Background(),
			memberentitlementmanagement.SearchUserEntitlementsArgs{})
		if err != nil {
			return fmt.Errorf("searching user entitlements: %v", err)
		}
		if page == nil || page.Members == nil {
			return fmt.Errorf("the API returned no user entitlements")
		}
		for _, m := range *page.Members {
			if m.Id == nil || m.Id.String() != res.Primary.ID {
				continue
			}
			if m.User == nil || m.User.Descriptor == nil || *m.User.Descriptor != res.Primary.Attributes["descriptor"] {
				return fmt.Errorf("descriptor: state %q differs from the API", res.Primary.Attributes["descriptor"])
			}
			if m.User.Domain == nil || *m.User.Domain != res.Primary.Attributes["domain"] {
				return fmt.Errorf("domain: state %q differs from the API", res.Primary.Attributes["domain"])
			}
			if m.User.MailAddress == nil || *m.User.MailAddress != res.Primary.Attributes["mail_address"] {
				return fmt.Errorf("mail_address: state %q differs from the API", res.Primary.Attributes["mail_address"])
			}
			if m.AccessLevel == nil || m.AccessLevel.GitHubLicenseType == nil ||
				string(*m.AccessLevel.GitHubLicenseType) != res.Primary.Attributes["github_license_type"] {
				return fmt.Errorf("github_license_type: state %q differs from the API", res.Primary.Attributes["github_license_type"])
			}
			return checkUserEntitlementAccountMatchesLicensing(res.Primary.Attributes, *m.Id)
		}
		return fmt.Errorf("user entitlement %s is not in the API's list", res.Primary.ID)
	}
}

func hclUserEntitlementDataSource(subject userEntitlementDataSourceSubject) string {
	return fmt.Sprintf(`
data "betterado_user_entitlement" "by_id" {
  id = "%s"
}

data "betterado_user_entitlement" "by_name" {
  principal_name = "%s"
}

data "betterado_user_entitlement" "by_descriptor" {
  descriptor = "%s"
}`, subject.id, subject.principalName, subject.descriptor)
}
