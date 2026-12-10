//go:build (all || resource_user_entitlement) && !exclude_resource_user_entitlement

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	userEntitlementTfNode = "betterado_user_entitlement.user"
	// userEntitlementOptInVar names the identity the operator allows the tests
	// to add to the organisation. Without it every test that adds a user skips:
	// no user or licence is added to a live organisation unasked.
	userEntitlementOptInVar = "AZDO_TEST_AAD_USER_EMAIL"
	// userEntitlementMsdnOptInVar names an identity holding a Visual Studio
	// subscription, which the msdn licensing source needs.
	userEntitlementMsdnOptInVar = "AZDO_TEST_MSDN_USER_EMAIL"
)

// userEntitlementImportVerifyIgnore lists what an import step does not compare:
// the access time, which the service updates on its own, and the principal name,
// which the state holds as configured while an import stores the service's
// letter case. extra names any further attribute whose configured spelling
// differs from the service's.
func userEntitlementImportVerifyIgnore(extra ...string) []string {
	return append([]string{"last_accessed_date", "principal_name"}, extra...)
}

// userEntitlementOptIn returns the opted-in identity or skips the test.
func userEntitlementOptIn(t *testing.T, variable string) string {
	t.Helper()
	value := os.Getenv(variable)
	if value == "" {
		t.Skipf("Skip test due to `%s` not set", variable)
	}
	return value
}

func TestAccUserEntitlement_Create(t *testing.T) {
	principalName := userEntitlementOptIn(t, userEntitlementOptInVar)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{userEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkUserEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclUserEntitlementResource(principalName),
				Check: resource.ComposeTestCheckFunc(
					checkUserEntitlementExists(principalName),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "descriptor"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "account_license_type", "express"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "licensing_source", "account"),
					// The read-only fields the service reports for every user.
					resource.TestCheckResourceAttr(userEntitlementTfNode, "subject_kind", "user"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "display_name"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "domain"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "mail_address"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "meta_type"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "origin"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "origin_id"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "is_deleted_in_origin", "false"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "date_created"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "assignment_source"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "license_display_name"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "license_status"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "msdn_license_type"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "github_license_type"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "account_entitlement.rights_level"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "account_entitlement.origin"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "account_entitlement.assignment_date"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "group_assignments.#"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "project_entitlements.#"),
					checkUserEntitlementMatchesAPI(userEntitlementTfNode),
					captureUserEntitlementEvidence(userEntitlementTfNode),
				),
			},
			// Idempotency: re-plan must show no diff.
			{
				Config:             hclUserEntitlementResource(principalName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by id: every attribute must round-trip.
			{
				ResourceName:      userEntitlementTfNode,
				ImportState:       true,
				ImportStateVerify: true,
				// The service updates the last access time on its own.
				ImportStateVerifyIgnore: userEntitlementImportVerifyIgnore(),
			},
			// Import by principal name resolves to the same entitlement.
			{
				ResourceName:      userEntitlementTfNode,
				ImportState:       true,
				ImportStateId:     principalName,
				ImportStateVerify: true,
				// The id is what the import resolved to; the service updates
				// the last access time on its own.
				ImportStateVerifyIgnore: userEntitlementImportVerifyIgnore(),
			},
		},
	})
}

// TestAccUserEntitlement_Update changes the licence in place: the entitlement
// keeps its id, and no replacement is planned.
func TestAccUserEntitlement_Update(t *testing.T) {
	principalName := userEntitlementOptIn(t, userEntitlementOptInVar)
	var idBefore string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{userEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkUserEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclUserEntitlementLicence(principalName, "Stakeholder"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(userEntitlementTfNode, "account_license_type", "Stakeholder"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "license_display_name", "Stakeholder"),
					recordUserEntitlementID(userEntitlementTfNode, &idBefore),
				),
			},
			{
				Config: hclUserEntitlementLicence(principalName, "Stakeholder"),
				// Idempotency.
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclUserEntitlementLicence(principalName, "Express"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(userEntitlementTfNode, "account_license_type", "Express"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "license_display_name", "Basic"),
					checkUserEntitlementIDUnchanged(userEntitlementTfNode, &idBefore),
					checkUserEntitlementMatchesAPI(userEntitlementTfNode),
				),
			},
			{
				Config:             hclUserEntitlementLicence(principalName, "Express"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The state holds the configured spelling "Express"; an import
				// starts from nothing and stores the service's "express".
				ResourceName:            userEntitlementTfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: userEntitlementImportVerifyIgnore("account_license_type"),
			},
		},
	})
}

// TestAccUserEntitlement_BasicAlias: `basic` is accepted as the name of the
// express licence, in any letter case, the apply does not end in an
// inconsistent result and the configured spelling is planned and stored as
// written (Terraform rejects a plan that rewrites a configured value).
func TestAccUserEntitlement_BasicAlias(t *testing.T) {
	principalName := userEntitlementOptIn(t, userEntitlementOptInVar)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{userEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkUserEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclUserEntitlementLicence(principalName, "Basic"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(userEntitlementTfNode, "account_license_type", "Basic"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "license_display_name", "Basic"),
				),
			},
			{
				Config:             hclUserEntitlementLicence(principalName, "Basic"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclUserEntitlementLicence(principalName, "basic"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(userEntitlementTfNode, "account_license_type", "basic"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "license_display_name", "Basic"),
				),
			},
			{
				Config:             hclUserEntitlementLicence(principalName, "basic"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccUserEntitlement_ProjectEntitlements places the user in a project of
// the shared fixture, in a team, and moves the user to another project group.
func TestAccUserEntitlement_ProjectEntitlements(t *testing.T) {
	principalName := userEntitlementOptIn(t, userEntitlementOptInVar)
	teamName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{userEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkUserEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclUserEntitlementProject(principalName, teamName, "projectReader"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(userEntitlementTfNode, "project_entitlements.#", "1"),
					resource.TestCheckResourceAttrPair(userEntitlementTfNode, "project_entitlements.0.project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "project_entitlements.0.group_type", "projectReader"),
					resource.TestCheckResourceAttrPair(userEntitlementTfNode, "project_entitlements.0.project_name", "data.betterado_project.project", "name"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "project_entitlements.0.group_display_name"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "project_entitlements.0.team_ids.#", "1"),
					resource.TestCheckResourceAttrPair(userEntitlementTfNode, "project_entitlements.0.team_ids.0", "betterado_team.team", "id"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "project_entitlements.0.team_names.#", "1"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "project_entitlements.0.team_names.0", teamName),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "project_entitlements.0.assignment_source"),
					resource.TestCheckResourceAttrSet(userEntitlementTfNode, "project_entitlements.0.project_permission_inherited"),
					checkUserEntitlementMatchesAPI(userEntitlementTfNode),
				),
			},
			{
				Config:             hclUserEntitlementProject(principalName, teamName, "projectReader"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update the project group in place.
			{
				Config: hclUserEntitlementProject(principalName, teamName, "projectContributor"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(userEntitlementTfNode, "project_entitlements.0.group_type", "projectContributor"),
					checkUserEntitlementMatchesAPI(userEntitlementTfNode),
				),
			},
			{
				Config:             hclUserEntitlementProject(principalName, teamName, "projectContributor"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            userEntitlementTfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: userEntitlementImportVerifyIgnore(),
			},
		},
	})
}

// TestAccUserEntitlement_MsdnLicense sets a non-default msdn licence type on a
// user who holds a Visual Studio subscription.
func TestAccUserEntitlement_MsdnLicense(t *testing.T) {
	principalName := userEntitlementOptIn(t, userEntitlementMsdnOptInVar)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{userEntitlementMsdnOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkUserEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclUserEntitlementMsdn(principalName, "professional"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(userEntitlementTfNode, "licensing_source", "msdn"),
					resource.TestCheckResourceAttr(userEntitlementTfNode, "msdn_license_type", "professional"),
					checkUserEntitlementMatchesAPI(userEntitlementTfNode),
				),
			},
			{
				Config:             hclUserEntitlementMsdn(principalName, "professional"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclUserEntitlementMsdn(principalName, "enterprise"),
				Check:  resource.TestCheckResourceAttr(userEntitlementTfNode, "msdn_license_type", "enterprise"),
			},
			{
				ResourceName:            userEntitlementTfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: userEntitlementImportVerifyIgnore(),
			},
		},
	})
}

// TestAccUserEntitlement_Validation: values the service rejects are rejected
// at plan time, before anything is sent. Nothing is created, so this needs no
// opt-in identity.
func TestAccUserEntitlement_Validation(t *testing.T) {
	const placeholder = "validation-only@contoso.example"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclUserEntitlementLicence(placeholder, "premium"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)account_license_type.*must be one of|value must be one of`),
			},
			{
				Config:      hclUserEntitlementSource(placeholder, "invoice"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)licensing_source.*must be one of|value must be one of`),
			},
			{
				Config:      hclUserEntitlementMsdn(placeholder, "gold"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)msdn_license_type.*must be one of|value must be one of`),
			},
			{
				Config:      hclUserEntitlementMsdnWithAccountSource(placeholder),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid msdn_license_type`),
			},
		},
	})
}

// TestAccUserEntitlement_ImportMissing: importing an id that does not exist is
// an error that says so; it writes no state. Nothing is created, so this needs
// no opt-in identity.
func TestAccUserEntitlement_ImportMissing(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:        hclUserEntitlementResource("import-missing@contoso.example"),
				ResourceName:  userEntitlementTfNode,
				ImportState:   true,
				ImportStateId: uuid.NewString(),
				ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object`),
			},
		},
	})
}

// userEntitlementResourceSubject is an entitlement already in the
// organisation, read with GET only: the test adds no user and no licence.
type userEntitlementResourceSubject struct {
	id            string
	principalName string
	licenceName   string
	status        string
}

func userEntitlementExistingSubject(t *testing.T) userEntitlementResourceSubject {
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
			if m.Id == nil || m.User == nil || m.User.PrincipalName == nil || m.AccessLevel == nil ||
				m.AccessLevel.LicenseDisplayName == nil || m.AccessLevel.Status == nil {
				continue
			}
			return userEntitlementResourceSubject{
				id:            m.Id.String(),
				principalName: *m.User.PrincipalName,
				licenceName:   *m.AccessLevel.LicenseDisplayName,
				status:        string(*m.AccessLevel.Status),
			}
		}
	}
	t.Skip("the organisation has no user entitlement to read")
	return userEntitlementResourceSubject{}
}

// TestAccUserEntitlement_ImportExisting imports an entitlement that is already
// in the organisation, by id and by principal name, and checks the imported
// attributes against the service. An import step keeps no state, so nothing is
// added, changed or removed: the test only reads. It needs no opt-in identity.
func TestAccUserEntitlement_ImportExisting(t *testing.T) {
	subject := userEntitlementExistingSubject(t)
	checkImported := func(states []*terraform.InstanceState) error {
		if len(states) != 1 {
			return fmt.Errorf("expected one imported instance, got %d", len(states))
		}
		attrs := states[0].Attributes
		if attrs["id"] != subject.id {
			return fmt.Errorf("imported id %q, expected %q", attrs["id"], subject.id)
		}
		if !strings.EqualFold(attrs["principal_name"], subject.principalName) {
			return fmt.Errorf("imported principal_name %q differs from the service's", attrs["principal_name"])
		}
		if attrs["license_display_name"] != subject.licenceName {
			return fmt.Errorf("imported license_display_name %q, expected %q", attrs["license_display_name"], subject.licenceName)
		}
		if attrs["license_status"] != subject.status {
			return fmt.Errorf("imported license_status %q, expected %q", attrs["license_status"], subject.status)
		}
		for _, name := range []string{
			"descriptor", "display_name", "subject_kind", "origin", "origin_id", "date_created",
			"last_accessed_date", "assignment_source", "account_license_type", "licensing_source",
			"msdn_license_type", "is_deleted_in_origin", "group_assignments.#", "project_entitlements.#",
			"domain", "mail_address", "github_license_type", "account_entitlement.rights_level",
			"account_entitlement.origin", "account_entitlement.assignment_date", "account_entitlement.last_updated",
		} {
			if _, ok := attrs[name]; !ok {
				return fmt.Errorf("imported state has no %s", name)
			}
		}
		return checkUserEntitlementImportedMatchesAPI(attrs)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:           hclUserEntitlementResource(subject.principalName),
				ResourceName:     userEntitlementTfNode,
				ImportState:      true,
				ImportStateId:    subject.id,
				ImportStateCheck: checkImported,
			},
			{
				Config:           hclUserEntitlementResource(subject.principalName),
				ResourceName:     userEntitlementTfNode,
				ImportState:      true,
				ImportStateId:    subject.principalName,
				ImportStateCheck: checkImported,
			},
		},
	})
}

// Given the principalName of an AzDO userEntitlement, this will return a function that will check whether
// or not the userEntitlement (1) exists in the state and (2) exist in AzDO and (3) has the correct name.
// Uses getDirectClient(): the provider the test harness starts runs in another process.
func checkUserEntitlementExists(expectedPrincipalName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[userEntitlementTfNode]
		if !ok {
			return fmt.Errorf("Did not find a UserEntitlement in the TF state")
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}

		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parsing UserEntitlement ID, got %s: %v", res.Primary.ID, err)
		}

		userEntitlement, err := clients.MemberEntitleManagementClient.GetUserEntitlement(context.Background(),
			memberentitlementmanagement.GetUserEntitlementArgs{
				UserId: &id,
			})
		if err != nil {
			return fmt.Errorf("UserEntitlement with ID=%s cannot be found! Error=%v", id, err)
		}

		if userEntitlement.User == nil || userEntitlement.User.PrincipalName == nil {
			return fmt.Errorf("UserEntitlement with ID=%s has no principal name", id)
		}
		if !strings.EqualFold(*userEntitlement.User.PrincipalName, expectedPrincipalName) {
			return fmt.Errorf("UserEntitlement with ID=%s has PrincipalName=%s, but expected Name=%s",
				res.Primary.ID, *userEntitlement.User.PrincipalName, expectedPrincipalName)
		}

		return nil
	}
}

// checkUserEntitlementImportedMatchesAPI compares the attributes an import
// produced with GET reads of the service: the member entitlement API for the
// identity fields and the GitHub licence type, the licensing API for the
// account entitlement.
func checkUserEntitlementImportedMatchesAPI(attrs map[string]string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("failed to build ADO client: %v", err)
	}
	id, err := uuid.Parse(attrs["id"])
	if err != nil {
		return fmt.Errorf("parsing the imported id %q: %v", attrs["id"], err)
	}
	ue, err := clients.MemberEntitleManagementClient.GetUserEntitlement(context.Background(),
		memberentitlementmanagement.GetUserEntitlementArgs{UserId: &id})
	if err != nil {
		return fmt.Errorf("reading user entitlement %s: %v", id, err)
	}
	if ue.User == nil || ue.User.Domain == nil || ue.User.MailAddress == nil {
		return fmt.Errorf("user entitlement %s carries no domain or mail address to compare", id)
	}
	if attrs["domain"] != *ue.User.Domain {
		return fmt.Errorf("imported domain %q, the service has %q", attrs["domain"], *ue.User.Domain)
	}
	if attrs["mail_address"] != *ue.User.MailAddress {
		return fmt.Errorf("imported mail_address %q, the service has %q", attrs["mail_address"], *ue.User.MailAddress)
	}
	if ue.AccessLevel == nil || ue.AccessLevel.GitHubLicenseType == nil {
		return fmt.Errorf("user entitlement %s carries no GitHub licence type", id)
	}
	if attrs["github_license_type"] != string(*ue.AccessLevel.GitHubLicenseType) {
		return fmt.Errorf("imported github_license_type %q, the service has %q", attrs["github_license_type"], *ue.AccessLevel.GitHubLicenseType)
	}
	return checkUserEntitlementAccountMatchesLicensing(attrs, id)
}

// checkUserEntitlementMatchesAPI compares the state with a read straight from
// the API: the licence, its display name and status, and the project placements.
func checkUserEntitlementMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in the state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("parsing the user entitlement id %s: %v", res.Primary.ID, err)
		}
		ue, err := clients.MemberEntitleManagementClient.GetUserEntitlement(context.Background(),
			memberentitlementmanagement.GetUserEntitlementArgs{UserId: &id})
		if err != nil {
			return fmt.Errorf("reading user entitlement %s: %v", id, err)
		}
		if ue.AccessLevel == nil || ue.AccessLevel.LicenseDisplayName == nil || ue.AccessLevel.Status == nil {
			return fmt.Errorf("user entitlement %s carries no access level", id)
		}
		attrs := res.Primary.Attributes
		if got, want := attrs["license_display_name"], *ue.AccessLevel.LicenseDisplayName; got != want {
			return fmt.Errorf("license_display_name: state %q, API %q", got, want)
		}
		if got, want := attrs["license_status"], string(*ue.AccessLevel.Status); got != want {
			return fmt.Errorf("license_status: state %q, API %q", got, want)
		}
		if ue.ProjectEntitlements != nil {
			for i, pe := range *ue.ProjectEntitlements {
				if pe.ProjectRef == nil || pe.ProjectRef.Id == nil {
					continue
				}
				found := false
				for j := 0; attrs[fmt.Sprintf("project_entitlements.%d.project_id", j)] != ""; j++ {
					if strings.EqualFold(attrs[fmt.Sprintf("project_entitlements.%d.project_id", j)], pe.ProjectRef.Id.String()) {
						found = true
					}
				}
				if !found {
					return fmt.Errorf("API project entitlement %d (%s) is missing from the state", i, pe.ProjectRef.Id)
				}
			}
		}
		return nil
	}
}

func recordUserEntitlementID(tfNode string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in the state", tfNode)
		}
		*into = res.Primary.ID
		return nil
	}
}

func checkUserEntitlementIDUnchanged(tfNode string, before *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in the state", tfNode)
		}
		if res.Primary.ID != *before {
			return fmt.Errorf("the entitlement was replaced: id %s became %s", *before, res.Primary.ID)
		}
		return nil
	}
}

// checkUserEntitlementDestroyed verifies that all user entitlements referenced in the state are
// destroyed (status == none or deleted) after terraform destroy.
// Uses getDirectClient(): the provider the test harness starts runs in another process.
func checkUserEntitlementDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkUserEntitlementDestroyed: failed to build ADO client: %v", err)
	}

	// verify that every user referenced in the state does not exist in AzDO
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_user_entitlement" {
			continue
		}

		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parsing UserEntitlement ID, got %s: %v", res.Primary.ID, err)
		}

		err = testutils.EventuallyGone(func() error {
			userEntitlement, getErr := clients.MemberEntitleManagementClient.GetUserEntitlement(context.Background(),
				memberentitlementmanagement.GetUserEntitlementArgs{
					UserId: &id,
				})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("Bad: Get UserEntitlement: %+v", getErr)
			}
			if userEntitlement != nil && userEntitlement.AccessLevel != nil && userEntitlement.AccessLevel.Status != nil &&
				string(*userEntitlement.AccessLevel.Status) != "none" {
				return fmt.Errorf("Status should be none: %s", string(*userEntitlement.AccessLevel.Status))
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// captureUserEntitlementEvidence performs a real live API GET of the created user entitlement
// and persists the response as forge demo live-evidence (before the resource is destroyed).
// Best-effort: a capture failure never fails the test.
func captureUserEntitlementEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort: client build failure does not fail the test
		}
		userEntitlement, err := clients.MemberEntitleManagementClient.GetUserEntitlement(context.Background(),
			memberentitlementmanagement.GetUserEntitlementArgs{
				UserId: &id,
			})
		if err != nil || userEntitlement == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/memberentitlementmanagement/userentitlements/%s?api-version=7.1", orgURL, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-user-entitlement", url, userEntitlement)
		return nil
	}
}

func hclUserEntitlementResource(principalName string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "user" {
  principal_name       = "%s"
  account_license_type = "express"
}`, principalName)
}

func hclUserEntitlementLicence(principalName, licence string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "user" {
  principal_name       = "%s"
  account_license_type = "%s"
}`, principalName, licence)
}

func hclUserEntitlementSource(principalName, source string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "user" {
  principal_name   = "%s"
  licensing_source = "%s"
}`, principalName, source)
}

func hclUserEntitlementMsdn(principalName, msdn string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "user" {
  principal_name    = "%s"
  licensing_source  = "msdn"
  msdn_license_type = "%s"
}`, principalName, msdn)
}

func hclUserEntitlementMsdnWithAccountSource(principalName string) string {
	return fmt.Sprintf(`
resource "betterado_user_entitlement" "user" {
  principal_name    = "%s"
  licensing_source  = "account"
  msdn_license_type = "professional"
}`, principalName)
}

func hclUserEntitlementProject(principalName, teamName, groupType string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

resource "betterado_team" "team" {
  project_id = data.betterado_project.project.id
  name       = "%s"
}

resource "betterado_user_entitlement" "user" {
  principal_name       = "%s"
  account_license_type = "stakeholder"

  project_entitlements = [{
    project_id = data.betterado_project.project.id
    group_type = "%s"
    team_ids   = [betterado_team.team.id]
  }]
}`, SharedFixtureProjectName, teamName, principalName, groupType)
}
