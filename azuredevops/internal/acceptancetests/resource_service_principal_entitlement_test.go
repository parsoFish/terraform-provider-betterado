//go:build (all || resource_service_principal_entitlement) && !exclude_resource_service_principal_entitlement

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

func TestAccServicePrincipalEntitlement_create(t *testing.T) {
	if os.Getenv("AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID") == "" {
		t.Skip("Skip test due to `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID` not set")
	}
	tfNode := "betterado_service_principal_entitlement.service_principal"
	ServicePrincipalId := os.Getenv("AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicePrincipalEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				// Mixed-case values are accepted and kept as configured.
				Config: hclServicePrincipalEntitlementResource(ServicePrincipalId, "Express", "Account"),
				Check: resource.ComposeTestCheckFunc(
					checkServicePrincipalEntitlementExists(ServicePrincipalId),
					resource.TestCheckResourceAttrSet(tfNode, "display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "origin_id"),
					resource.TestCheckResourceAttr(tfNode, "account_license_type", "Express"),
					resource.TestCheckResourceAttr(tfNode, "licensing_source", "Account"),
					resource.TestCheckResourceAttr(tfNode, "subject_kind", "servicePrincipal"),
					resource.TestCheckResourceAttr(tfNode, "is_deleted_in_origin", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "principal_name"),
					resource.TestCheckResourceAttrSet(tfNode, "domain"),
					resource.TestCheckResourceAttrSet(tfNode, "meta_type"),
					resource.TestCheckResourceAttrSet(tfNode, "application_id"),
					resource.TestCheckResourceAttrSet(tfNode, "date_created"),
					resource.TestCheckResourceAttrSet(tfNode, "last_accessed_date"),
					resource.TestCheckResourceAttrSet(tfNode, "assignment_source"),
					resource.TestCheckResourceAttrSet(tfNode, "license_display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "license_status"),
					resource.TestCheckResourceAttrSet(tfNode, "github_license_type"),
					resource.TestCheckResourceAttrSet(tfNode, "msdn_license_type"),
					resource.TestCheckResourceAttrSet(tfNode, "group_assignments.#"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.#"),
					captureServicePrincipalEntitlementEvidence(tfNode),
				),
			},
			// Idempotency: re-plan must show no diff.
			{
				Config:             hclServicePrincipalEntitlementResource(ServicePrincipalId, "Express", "Account"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// In-place licence update (PATCH /accessLevel).
			{
				Config: hclServicePrincipalEntitlementResource(ServicePrincipalId, "stakeholder", "account"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "account_license_type", "stakeholder"),
					checkServicePrincipalEntitlementLicense(ServicePrincipalId, "stakeholder"),
				),
			},
			{
				Config:             hclServicePrincipalEntitlementResource(ServicePrincipalId, "stakeholder", "account"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				// The service refreshes the last access time between the two reads.
				ImportStateVerifyIgnore: []string{"last_accessed_date"},
			},
		},
	})
}

// TestAccServicePrincipalEntitlement_invalidValues needs no Entra tenant: every
// step is rejected while terraform validates the configuration, before any
// request reaches the organization, so no entitlement is created.
func TestAccServicePrincipalEntitlement_invalidValues(t *testing.T) {
	originID := uuid.NewString()
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclServicePrincipalEntitlementResource(originID, "gold", "account"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)account_license_type.*value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      hclServicePrincipalEntitlementResource(originID, "express", "github"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)licensing_source.*value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      hclServicePrincipalEntitlementMsdn(originID, "account", "premium"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`msdn_license_type\s+can\s+only\s+be\s+set`),
			},
		},
	})
}

func TestAccServicePrincipalEntitlement_projectEntitlements(t *testing.T) {
	if os.Getenv("AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID") == "" {
		t.Skip("Skip test due to `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID` not set")
	}
	tfNode := "betterado_service_principal_entitlement.service_principal"
	ServicePrincipalId := os.Getenv("AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID")
	teamName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicePrincipalEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicePrincipalEntitlementProjects(ServicePrincipalId, "projectReader", teamName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.#", "1"),
					resource.TestCheckResourceAttrPair(tfNode, "project_entitlements.0.project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.group_type", "projectReader"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.0.project_name"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.0.group_display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.0.assignment_source"),
					resource.TestCheckResourceAttrSet(tfNode, "project_entitlements.0.project_permission_inherited"),
					// The configured team is read back as the only team of the project entitlement.
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.team_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "project_entitlements.0.team_ids.*", "betterado_team.team", "id"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.team_names.#", "1"),
				),
			},
			{
				Config:             hclServicePrincipalEntitlementProjects(ServicePrincipalId, "projectReader", teamName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// The project group is changed in place.
			{
				Config: hclServicePrincipalEntitlementProjects(ServicePrincipalId, "projectContributor", teamName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.group_type", "projectContributor"),
					resource.TestCheckResourceAttr(tfNode, "project_entitlements.0.team_ids.#", "1"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				// The service refreshes the last access time between the two reads.
				ImportStateVerifyIgnore: []string{"last_accessed_date"},
			},
		},
	})
}

// checkServicePrincipalEntitlementExists verifies that the service principal entitlement
// (1) exists in the state, (2) exists in AzDO, and (3) has the correct OriginId.
// Uses getDirectClient(): the provider the test harness starts runs in another process.
func checkServicePrincipalEntitlementExists(expectedServicePrincipalId string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_service_principal_entitlement.service_principal"]
		if !ok {
			return fmt.Errorf("Did not find a ServicePrincipalEntitlement in the TF state")
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}

		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parsing ServicePrincipalEntitlement ID, got %s: %v", res.Primary.ID, err)
		}

		servicePrincipalEntitlement, err := clients.MemberEntitleManagementClient.GetServicePrincipalEntitlement(context.Background(), memberentitlementmanagement.GetServicePrincipalEntitlementArgs{
			ServicePrincipalId: &id,
		})
		if err != nil {
			return fmt.Errorf("ServicePrincipalEntitlement with ID=%s cannot be found!. Error=%v", id, err)
		}

		if !strings.EqualFold(strings.ToLower(*servicePrincipalEntitlement.ServicePrincipal.OriginId), strings.ToLower(expectedServicePrincipalId)) {
			return fmt.Errorf("ServicePrincipalEntitlement with ID=%s has OriginId=%s, but expected OriginId=%s", res.Primary.ID, *servicePrincipalEntitlement.ServicePrincipal.OriginId, expectedServicePrincipalId)
		}

		return nil
	}
}

// checkServicePrincipalEntitlementLicense asserts the account licence type the service holds.
func checkServicePrincipalEntitlementLicense(expectedServicePrincipalId, expected string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_service_principal_entitlement.service_principal"]
		if !ok {
			return fmt.Errorf("Did not find a ServicePrincipalEntitlement in the TF state")
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parsing ServicePrincipalEntitlement ID, got %s: %v", res.Primary.ID, err)
		}
		got, err := clients.MemberEntitleManagementClient.GetServicePrincipalEntitlement(context.Background(), memberentitlementmanagement.GetServicePrincipalEntitlementArgs{
			ServicePrincipalId: &id,
		})
		if err != nil {
			return fmt.Errorf("ServicePrincipalEntitlement with ID=%s (origin %s) cannot be found: %v", id, expectedServicePrincipalId, err)
		}
		if got.AccessLevel == nil || got.AccessLevel.AccountLicenseType == nil || !strings.EqualFold(string(*got.AccessLevel.AccountLicenseType), expected) {
			return fmt.Errorf("ServicePrincipalEntitlement with ID=%s has account license type %v, expected %s", id, got.AccessLevel, expected)
		}
		return nil
	}
}

// checkServicePrincipalEntitlementDestroyed verifies that all service principal
// entitlements referenced in the state are destroyed after terraform destroy.
// Uses getDirectClient(): the provider the test harness starts runs in another process.
func checkServicePrincipalEntitlementDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkServicePrincipalEntitlementDestroyed: failed to build ADO client: %v", err)
	}

	// verify that every service principal referenced in the state does not exist in AzDO
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_service_principal_entitlement" {
			continue
		}

		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parsing ServicePrincipalEntitlement ID, got %s: %v", res.Primary.ID, err)
		}

		err = testutils.EventuallyGone(func() error {
			servicePrincipalEntitlement, err := clients.MemberEntitleManagementClient.GetServicePrincipalEntitlement(context.Background(), memberentitlementmanagement.GetServicePrincipalEntitlementArgs{
				ServicePrincipalId: &id,
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("Bad: Get ServicePrincipalEntitlement: %+v", err)
			}

			if servicePrincipalEntitlement != nil && servicePrincipalEntitlement.AccessLevel != nil &&
				servicePrincipalEntitlement.AccessLevel.Status != nil && string(*servicePrincipalEntitlement.AccessLevel.Status) != "none" {
				return fmt.Errorf("Status should be none: %s", string(*servicePrincipalEntitlement.AccessLevel.Status))
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// captureServicePrincipalEntitlementEvidence performs a real live API GET of the
// created service principal entitlement and persists the response as forge demo
// live-evidence (before the resource is destroyed). Best-effort: a capture
// failure never fails the test.
func captureServicePrincipalEntitlementEvidence(tfNode string) resource.TestCheckFunc {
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
		spe, err := clients.MemberEntitleManagementClient.GetServicePrincipalEntitlement(context.Background(),
			memberentitlementmanagement.GetServicePrincipalEntitlementArgs{
				ServicePrincipalId: &id,
			})
		if err != nil || spe == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/memberentitlementmanagement/serviceprincipals/%s?api-version=7.1", orgURL, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-sp-entitlement", url, spe)
		return nil
	}
}

func hclServicePrincipalEntitlementResource(servicePrincipalId, accountLicenseType, licensingSource string) string {
	return fmt.Sprintf(`
resource "betterado_service_principal_entitlement" "service_principal" {
  origin_id            = "%s"
  origin               = "aad"
  account_license_type = "%s"
  licensing_source     = "%s"
}`, servicePrincipalId, accountLicenseType, licensingSource)
}

func hclServicePrincipalEntitlementMsdn(servicePrincipalId, licensingSource, msdnLicenseType string) string {
	return fmt.Sprintf(`
resource "betterado_service_principal_entitlement" "service_principal" {
  origin_id         = "%s"
  origin            = "aad"
  licensing_source  = "%s"
  msdn_license_type = "%s"
}`, servicePrincipalId, licensingSource, msdnLicenseType)
}

func hclServicePrincipalEntitlementProjects(servicePrincipalId, groupType, teamName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}

resource "betterado_team" "team" {
  project_id = data.betterado_project.project.id
  name       = "%s"
}

resource "betterado_service_principal_entitlement" "service_principal" {
  origin_id = "%s"
  origin    = "aad"
  project_entitlements = [
    {
      project_id = data.betterado_project.project.id
      group_type = "%s"
      team_ids   = [betterado_team.team.id]
    }
  ]
}`, teamName, servicePrincipalId, groupType)
}
