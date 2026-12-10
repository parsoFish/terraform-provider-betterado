//go:build (all || resource_group_entitlement) && !exclude_resource_group_entitlement

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// groupEntitlementRequireOptIn skips the test unless the operator opted in.
func groupEntitlementRequireOptIn(t *testing.T) {
	t.Helper()
	if os.Getenv(groupEntitlementOptInVar) == "" {
		t.Skipf("Skip test: creating a group entitlement needs the operator opt-in `%s`", groupEntitlementOptInVar)
	}
}

func TestAccGroupEntitlement_Create(t *testing.T) {
	groupEntitlementRequireOptIn(t)
	tfNode := "betterado_group_entitlement.test"
	displayName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{groupEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				// "Basic" is the alias of the service's "express": it must come back as configured.
				Config: hclGroupEntitlementResourceBasic(displayName, "Basic", "test acceptance group"),
				Check: resource.ComposeTestCheckFunc(
					checkGroupEntitlementExists(),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttr(tfNode, "display_name", displayName),
					resource.TestCheckResourceAttr(tfNode, "origin", "vsts"),
					resource.TestCheckResourceAttr(tfNode, "account_license_type", "Basic"),
					resource.TestCheckResourceAttr(tfNode, "licensing_source", "account"),
					resource.TestCheckResourceAttr(tfNode, "description", "test acceptance group"),
					resource.TestCheckResourceAttr(tfNode, "subject_kind", "group"),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
					resource.TestCheckResourceAttr(tfNode, "license_display_name", "Basic"),
					resource.TestCheckResourceAttr(tfNode, "msdn_license_type", "none"),
					resource.TestCheckResourceAttrSet(tfNode, "domain"),
					resource.TestCheckResourceAttrSet(tfNode, "principal_name"),
					resource.TestCheckResourceAttrSet(tfNode, "assignment_source"),
					resource.TestCheckResourceAttrSet(tfNode, "license_status"),
					resource.TestCheckResourceAttrSet(tfNode, "status"),
					resource.TestCheckResourceAttrSet(tfNode, "last_executed"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.#", "0"),
					checkGroupEntitlementLicence("express"),
					checkGroupEntitlementRuleAttributes(tfNode),
					captureGroupEntitlementEvidence(tfNode),
				),
			},
			// Idempotency: re-plan must show no diff.
			{
				Config:             hclGroupEntitlementResourceBasic(displayName, "Basic", "test acceptance group"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// In-place licence update (PATCH /licenseRule), read back from the service.
			{
				Config: hclGroupEntitlementResourceBasic(displayName, "stakeholder", "test acceptance group"),
				Check: resource.ComposeTestCheckFunc(
					checkGroupEntitlementExists(),
					resource.TestCheckResourceAttr(tfNode, "account_license_type", "stakeholder"),
					resource.TestCheckResourceAttr(tfNode, "license_display_name", "Stakeholder"),
					checkGroupEntitlementLicence("stakeholder"),
					checkGroupEntitlementRuleAttributes(tfNode),
				),
			},
			{
				Config:             hclGroupEntitlementResourceBasic(displayName, "stakeholder", "test acceptance group"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"rule_option", "remove_group_membership"},
			},
		},
	})
}

// TestAccGroupEntitlement_Options sets the destroy-time and rule options.
func TestAccGroupEntitlement_Options(t *testing.T) {
	groupEntitlementRequireOptIn(t)
	tfNode := "betterado_group_entitlement.test"
	displayName := testutils.GenerateResourceName()
	config := fmt.Sprintf(`
resource "betterado_group_entitlement" "test" {
  display_name            = "%s"
  account_license_type    = "express"
  licensing_source        = "account"
  rule_option             = "applyGroupRule"
  remove_group_membership = true
}`, displayName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{groupEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkGroupEntitlementExists(),
					resource.TestCheckResourceAttr(tfNode, "rule_option", "applyGroupRule"),
					resource.TestCheckResourceAttr(tfNode, "remove_group_membership", "true"),
					resource.TestCheckResourceAttr(tfNode, "status", "applied"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Changing only the options changes nothing in the service.
			{
				Config: strings.Replace(config, `remove_group_membership = true`, `remove_group_membership = false`, 1),
				Check:  resource.TestCheckResourceAttr(tfNode, "remove_group_membership", "false"),
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"rule_option", "remove_group_membership"},
			},
		},
	})
}

// TestAccGroupEntitlement_Msdn sets a non-default MSDN licence type with the
// "msdn" licensing source, reads it back from the service, then changes it.
func TestAccGroupEntitlement_Msdn(t *testing.T) {
	groupEntitlementRequireOptIn(t)
	tfNode := "betterado_group_entitlement.test"
	displayName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{groupEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupEntitlementResourceMsdn(displayName, "professional"),
				Check: resource.ComposeTestCheckFunc(
					checkGroupEntitlementExists(),
					resource.TestCheckResourceAttr(tfNode, "licensing_source", "msdn"),
					resource.TestCheckResourceAttr(tfNode, "msdn_license_type", "professional"),
					checkGroupEntitlementMsdnLicence("professional"),
				),
			},
			{Config: hclGroupEntitlementResourceMsdn(displayName, "professional"), PlanOnly: true, ExpectNonEmptyPlan: false},
			// In-place update of the MSDN licence type (PATCH /licenseRule).
			{
				Config: hclGroupEntitlementResourceMsdn(displayName, "enterprise"),
				Check: resource.ComposeTestCheckFunc(
					checkGroupEntitlementExists(),
					resource.TestCheckResourceAttr(tfNode, "msdn_license_type", "enterprise"),
					checkGroupEntitlementMsdnLicence("enterprise"),
				),
			},
			{Config: hclGroupEntitlementResourceMsdn(displayName, "enterprise"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"rule_option", "remove_group_membership"},
			},
		},
	})
}

// TestAccGroupEntitlement_ProjectEntitlements places the group in the shared
// fixture project as a Reader in one team, then moves it to Contributor in
// another team, reading team_ids and team_names back each time.
func TestAccGroupEntitlement_ProjectEntitlements(t *testing.T) {
	groupEntitlementRequireOptIn(t)
	tfNode := "betterado_group_entitlement.test"
	displayName := testutils.GenerateResourceName()
	teamA := testutils.GenerateResourceName()
	teamB := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{groupEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupEntitlementResourceProject(displayName, "projectReader", teamA, teamB, "a"),
				Check: resource.ComposeTestCheckFunc(
					checkGroupEntitlementExists(),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.#", "1"),
					resource.TestCheckResourceAttrPair(tfNode, "project_entitlements.0.project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.group_type", "projectReader"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.project_name", "betterado-standing-demo"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.0.group_display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.0.assignment_source"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.0.project_permission_inherited"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.team_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "project_entitlements.0.team_ids.*", "betterado_team.a", "id"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.team_names.#", "1"),
					resource.TestCheckTypeSetElemAttr(tfNode, "project_entitlements.0.team_names.*", teamA),
				),
			},
			{Config: hclGroupEntitlementResourceProject(displayName, "projectReader", teamA, teamB, "a"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclGroupEntitlementResourceProject(displayName, "projectContributor", teamA, teamB, "b"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.group_type", "projectContributor"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.team_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "project_entitlements.0.team_ids.*", "betterado_team.b", "id"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.team_names.#", "1"),
					resource.TestCheckTypeSetElemAttr(tfNode, "project_entitlements.0.team_names.*", teamB),
				),
			},
			{Config: hclGroupEntitlementResourceProject(displayName, "projectContributor", teamA, teamB, "b"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"rule_option", "remove_group_membership"}},
		},
	})
}

// TestAccGroupEntitlement_InvalidValues asserts the schema validators reject
// what the service rejects at plan time, before any API call (so nothing is
// created in the organisation and no opt-in is needed).
func TestAccGroupEntitlement_InvalidValues(t *testing.T) {
	invalid := func(attribute, value, expected string) resource.TestStep {
		return resource.TestStep{
			Config:      hclGroupEntitlementResourceWith(testutils.GenerateResourceName(), attribute, value),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(expected),
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			invalid("account_license_type", `"gold"`, `must be one of`),
			invalid("licensing_source", `"subscription"`, `must be one of`),
			invalid("msdn_license_type", `"gold"`, `must be one of`),
			invalid("rule_option", `"sometimes"`, `must be one of`),
			invalid("project_entitlements", `[{ project_id = "Fabrikam", group_type = "projectReader" }]`, `"Fabrikam"\s+given\s+for\s+"project_entitlements\.project_id"\s+is\s+not\s+a\s+UUID`),
			invalid("project_entitlements", `[{ project_id = "11111111-2222-3333-4444-555555555555", group_type = "custom" }]`, `must be one of`),
		},
	})
}

func TestAccGroupEntitlement_AAD_Create(t *testing.T) {
	if os.Getenv("AZDO_TEST_AAD_GROUP_ID") == "" {
		t.Skip("Skip test due to `AZDO_TEST_AAD_GROUP_ID` not set")
	}
	tfNode := "betterado_group_entitlement.test"
	originId := os.Getenv("AZDO_TEST_AAD_GROUP_ID")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_TEST_AAD_GROUP_ID"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupEntitlementResourceAAD(originId),
				Check: resource.ComposeTestCheckFunc(
					checkGroupEntitlementExists(),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					resource.TestCheckResourceAttr(tfNode, "origin_id", originId),
					resource.TestCheckResourceAttr(tfNode, "origin", "aad"),
					resource.TestCheckResourceAttrSet(tfNode, "mail_address"),
				),
			},
			{Config: hclGroupEntitlementResourceAAD(originId), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"rule_option", "remove_group_membership"}},
		},
	})
}

// checkGroupEntitlementExists verifies that the group entitlement (1) exists in
// the state and (2) exists in AzDO.
// Uses getDirectClient(): the provider the test harness starts runs in another process.
func checkGroupEntitlementExists() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_group_entitlement.test"]
		if !ok {
			return fmt.Errorf("Did not find a GroupEntitlement in the TF state")
		}
		groupEntitlement, err := groupEntitlementFetch(res)
		if err != nil {
			return fmt.Errorf("GroupEntitlement with ID=%s cannot be found! Error=%v", res.Primary.ID, err)
		}
		if groupEntitlement == nil || groupEntitlement.Id == nil {
			return fmt.Errorf("GroupEntitlement with ID=%s cannot be found", res.Primary.ID)
		}
		return nil
	}
}

// checkGroupEntitlementLicence asserts the licence the service holds for the
// group, independently of what the state says.
func checkGroupEntitlementLicence(want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_group_entitlement.test"]
		if !ok {
			return fmt.Errorf("Did not find a GroupEntitlement in the TF state")
		}
		groupEntitlement, err := groupEntitlementFetch(res)
		if err != nil {
			return err
		}
		if groupEntitlement == nil || groupEntitlement.LicenseRule == nil || groupEntitlement.LicenseRule.AccountLicenseType == nil {
			return fmt.Errorf("GroupEntitlement %s has no licence rule", res.Primary.ID)
		}
		if got := string(*groupEntitlement.LicenseRule.AccountLicenseType); got != want {
			return fmt.Errorf("the service holds licence %q for group entitlement %s, want %q", got, res.Primary.ID, want)
		}
		return nil
	}
}

// checkGroupEntitlementRuleAttributes asserts github_license_type and
// last_updated against what the service holds: the licence rule's GitHub
// licence type on the group entitlement, and the rule's lastUpdated from the
// licensing rule API. An attribute the service does not report must be absent
// from the state, never an empty string.
func checkGroupEntitlementRuleAttributes(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("Did not find %s in the TF state", tfNode)
		}
		groupEntitlement, err := groupEntitlementFetch(res)
		if err != nil {
			return err
		}
		if groupEntitlement == nil || groupEntitlement.Group == nil || groupEntitlement.Group.Descriptor == nil {
			return fmt.Errorf("GroupEntitlement %s has no group descriptor", res.Primary.ID)
		}

		gotGitHub, hasGitHub := res.Primary.Attributes["github_license_type"]
		switch {
		case groupEntitlement.LicenseRule != nil && groupEntitlement.LicenseRule.GitHubLicenseType != nil:
			if want := string(*groupEntitlement.LicenseRule.GitHubLicenseType); gotGitHub != want {
				return fmt.Errorf("github_license_type is %q in the state, the service holds %q", gotGitHub, want)
			}
		case hasGitHub:
			return fmt.Errorf("github_license_type is %q in the state, the service reports none", gotGitHub)
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}
		rule, err := clients.LicensingRuleClient.GetGroupLicensingRule(context.Background(),
			licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: groupEntitlement.Group.Descriptor})
		if err != nil && !utils.ResponseWasNotFound(err) {
			return fmt.Errorf("reading the licensing rule of %s: %v", *groupEntitlement.Group.Descriptor, err)
		}
		gotUpdated, hasUpdated := res.Primary.Attributes["last_updated"]
		if err != nil || rule == nil || rule.LicenseRule == nil || rule.LicenseRule.LastUpdated == nil {
			if hasUpdated {
				return fmt.Errorf("last_updated is %q in the state, the service reports no rule timestamp", gotUpdated)
			}
			return nil
		}
		parsed, perr := time.Parse(time.RFC3339Nano, gotUpdated)
		if perr != nil {
			return fmt.Errorf("last_updated %q in the state is not RFC 3339: %v", gotUpdated, perr)
		}
		// The rule is rewritten by an update, so the service may be ahead of the state by one
		// read: accept the same instant, or a state value no later than the service's.
		if serviceTime := rule.LicenseRule.LastUpdated.Time; parsed.After(serviceTime) {
			return fmt.Errorf("last_updated is %s in the state, later than the service's %s", parsed, serviceTime)
		}
		return nil
	}
}

// checkGroupEntitlementMsdnLicence asserts the MSDN licence type the service
// holds for the group, independently of what the state says.
func checkGroupEntitlementMsdnLicence(want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_group_entitlement.test"]
		if !ok {
			return fmt.Errorf("Did not find a GroupEntitlement in the TF state")
		}
		groupEntitlement, err := groupEntitlementFetch(res)
		if err != nil {
			return err
		}
		if groupEntitlement == nil || groupEntitlement.LicenseRule == nil || groupEntitlement.LicenseRule.MsdnLicenseType == nil {
			return fmt.Errorf("GroupEntitlement %s has no MSDN licence type", res.Primary.ID)
		}
		if got := string(*groupEntitlement.LicenseRule.MsdnLicenseType); !strings.EqualFold(got, want) {
			return fmt.Errorf("the service holds MSDN licence type %q for group entitlement %s, want %q", got, res.Primary.ID, want)
		}
		return nil
	}
}

// captureGroupEntitlementEvidence performs a real live API GET of the created
// group entitlement and persists the response as forge demo live-evidence
// (before the resource is destroyed). Best-effort: a capture failure never
// fails the test.
func captureGroupEntitlementEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		groupEntitlement, err := groupEntitlementFetch(res)
		if err != nil || groupEntitlement == nil {
			return nil // best-effort: a capture failure does not fail the test
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/memberentitlementmanagement/groupentitlements/%s?api-version=7.1", orgURL, res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-group-entitlement", url, groupEntitlement)
		return nil
	}
}

func hclGroupEntitlementResourceBasic(displayName, licenseType, description string) string {
	return fmt.Sprintf(`
resource "betterado_group_entitlement" "test" {
  display_name         = "%s"
  description          = "%s"
  account_license_type = "%s"
}`, displayName, description, licenseType)
}

func hclGroupEntitlementResourceWith(displayName, attribute, value string) string {
	return fmt.Sprintf(`
resource "betterado_group_entitlement" "test" {
  display_name = "%s"
  %s
}`, displayName, attribute+" = "+value)
}

func hclGroupEntitlementResourceMsdn(displayName, msdnLicenseType string) string {
	return fmt.Sprintf(`
resource "betterado_group_entitlement" "test" {
  display_name         = "%s"
  account_license_type = "express"
  licensing_source     = "msdn"
  msdn_license_type    = "%s"
}`, displayName, msdnLicenseType)
}

// hclGroupEntitlementResourceProject places the group in the fixture project in
// one of two teams created by the config ("a" or "b" selects which).
func hclGroupEntitlementResourceProject(displayName, groupType, teamA, teamB, team string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}

resource "betterado_team" "a" {
  project_id = data.betterado_project.project.id
  name       = "%s"
}

resource "betterado_team" "b" {
  project_id = data.betterado_project.project.id
  name       = "%s"
}

resource "betterado_group_entitlement" "test" {
  display_name         = "%s"
  account_license_type = "express"

  project_entitlements = [
    {
      project_id = data.betterado_project.project.id
      group_type = "%s"
      team_ids   = [betterado_team.%s.id]
    },
  ]
}`, teamA, teamB, displayName, groupType, team)
}

func hclGroupEntitlementResourceAAD(originId string) string {
	return fmt.Sprintf(`
resource "betterado_group_entitlement" "test" {
  origin_id            = "%s"
  origin               = "aad"
  account_license_type = "express"
}`, originId)
}
