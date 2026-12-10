//go:build (all || resource_service_principal) && !exclude_resource_service_principal

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const servicePrincipalObjectIDEnv = "AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID"

// servicePrincipalObjectID returns the operator-supplied Entra service principal
// object id, skipping the test when it is not set: adding a service principal
// to the organization is an identity change that needs a Microsoft Entra
// backed organization and a real service principal.
func servicePrincipalObjectID(t *testing.T) string {
	t.Helper()
	id := os.Getenv(servicePrincipalObjectIDEnv)
	if id == "" {
		t.Skip("Skip test: " + servicePrincipalObjectIDEnv + " not set (needs a Microsoft Entra backed organization and an Entra service principal)")
	}
	return id
}

// TestAccServicePrincipal_basic adds an Entra service principal to the
// organization, puts it in a group created by the test, moves it to a second
// group, imports it and destroys (disables) it.
//
// Serial, not parallel: the test adds, and then disables, one shared identity.
//
// Requires AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID.
func TestAccServicePrincipal_basic(t *testing.T) {
	objectID := servicePrincipalObjectID(t)
	groupA := testutils.GenerateResourceName()
	groupB := testutils.GenerateResourceName()
	tf := "betterado_service_principal.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{servicePrincipalObjectIDEnv}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicePrincipalDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicePrincipalResource(objectID, "", groupA, groupB, "a"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "origin_id", objectID),
					resource.TestCheckResourceAttr(tf, "origin", "aad"),
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "descriptor", tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "display_name"),
					resource.TestCheckResourceAttrSet(tf, "service_principal_id"),
					resource.TestCheckResourceAttrSet(tf, "subject_kind"),
					resource.TestCheckResourceAttrSet(tf, "domain"),
					resource.TestCheckResourceAttrSet(tf, "principal_name"),
					resource.TestCheckResourceAttrSet(tf, "application_id"),
					resource.TestCheckResourceAttr(tf, "member_of.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tf, "member_of.*", "betterado_group.a", "descriptor"),
					checkServicePrincipalMemberOfLive(tf, "betterado_group.a", true),
					captureServicePrincipalEvidence(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclServicePrincipalResource(objectID, "", groupA, groupB, "a"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: move the service principal to the second group.
			{
				Config: hclServicePrincipalResource(objectID, "", groupA, groupB, "b"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "member_of.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tf, "member_of.*", "betterado_group.b", "descriptor"),
					checkServicePrincipalMemberOfLive(tf, "betterado_group.b", true),
					checkServicePrincipalMemberOfLive(tf, "betterado_group.a", false),
				),
			},
			// Import by descriptor; member_of is not recoverable from the API.
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"member_of"},
			},
		},
	})
}

// TestAccServicePrincipal_storageKey adds a service principal under a
// caller-chosen storage key and asserts the service honoured it.
//
// Requires AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID naming a service principal
// that has not been in the organization before: the service keeps the storage
// key a service principal was first added with.
func TestAccServicePrincipal_storageKey(t *testing.T) {
	objectID := servicePrincipalObjectID(t)
	key := uuid.NewString()
	tf := "betterado_service_principal.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{servicePrincipalObjectIDEnv}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicePrincipalDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicePrincipalResource(objectID, key, "", "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "service_principal_id", key),
					checkServicePrincipalStorageKeyLive(tf, key),
				),
			},
			{
				Config:             hclServicePrincipalResource(objectID, key, "", "", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// hclServicePrincipalResource renders the resource. With a non-empty groupA it
// also creates two groups, and a non-empty memberOf ("a" or "b") puts the
// service principal in the one named; a non-empty storageKey sets
// service_principal_id.
func hclServicePrincipalResource(objectID, storageKey, groupA, groupB, memberOf string) string {
	groups := ""
	if groupA != "" {
		groups = hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "a" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}

resource "betterado_group" "b" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}
`, groupA, groupB)
	}
	key := "null"
	if storageKey != "" {
		key = strconv.Quote(storageKey)
	}
	parents := "null"
	if memberOf != "" {
		parents = fmt.Sprintf("[betterado_group.%s.descriptor]", memberOf)
	}
	return groups + fmt.Sprintf(`
resource "betterado_service_principal" "test" {
  origin_id            = %q
  service_principal_id = %s
  member_of            = %s
}
`, objectID, key, parents)
}

func servicePrincipalFromState(s *terraform.State, tfNode string) (string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	return res.Primary.ID, nil
}

// checkServicePrincipalMemberOfLive asserts through the API whether the service
// principal is a direct member of the group.
func checkServicePrincipalMemberOfLive(tfNode, groupNode string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		descriptor, err := servicePrincipalFromState(s, tfNode)
		if err != nil {
			return err
		}
		group, ok := s.RootModule().Resources[groupNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", groupNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}
		memberships, err := clients.GraphClient.ListMemberships(context.Background(), graph.ListMembershipsArgs{
			SubjectDescriptor: &descriptor,
			Direction:         &graph.GraphTraversalDirectionValues.Up,
			Depth:             converter.Int(1),
		})
		if err != nil {
			return fmt.Errorf("listing memberships of %s: %w", descriptor, err)
		}
		found := false
		if memberships != nil {
			for _, m := range *memberships {
				if m.ContainerDescriptor != nil && *m.ContainerDescriptor == group.Primary.Attributes["descriptor"] {
					found = true
				}
			}
		}
		if found != want {
			return fmt.Errorf("service principal %s direct member of %s: got %v, want %v", descriptor, groupNode, found, want)
		}
		return nil
	}
}

// checkServicePrincipalStorageKeyLive asserts through the API the storage key
// of the service principal.
func checkServicePrincipalStorageKeyLive(tfNode, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		descriptor, err := servicePrincipalFromState(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}
		key, err := clients.GraphClient.GetStorageKey(context.Background(), graph.GetStorageKeyArgs{SubjectDescriptor: &descriptor})
		if err != nil {
			return fmt.Errorf("getting storage key of %s: %w", descriptor, err)
		}
		if key == nil || key.Value == nil || !strings.EqualFold(key.Value.String(), want) {
			return fmt.Errorf("storage key of %s: got %v, want %s", descriptor, key, want)
		}
		return nil
	}
}

// captureServicePrincipalEvidence records the live GET of the service principal.
func captureServicePrincipalEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		descriptor, err := servicePrincipalFromState(s, tfNode)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort: client build failure does not fail the test
		}
		sp, err := clients.GraphClient.GetServicePrincipal(context.Background(), graph.GetServicePrincipalArgs{ServicePrincipalDescriptor: &descriptor})
		if err != nil || sp == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/graph/serviceprincipals/%s?api-version=7.1-preview.1", strings.Replace(orgURL, "//dev.azure.com", "//vssps.dev.azure.com", 1), descriptor)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-service-principal", url, sp)
		return nil
	}
}

// checkServicePrincipalDestroyed asserts that every service principal of the
// state is gone (disabled service principals answer 404).
func checkServicePrincipalDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkServicePrincipalDestroyed: building client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_service_principal" {
			continue
		}
		descriptor := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			_, getErr := clients.GraphClient.GetServicePrincipal(context.Background(), graph.GetServicePrincipalArgs{ServicePrincipalDescriptor: &descriptor})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("looking up service principal %s: %w", descriptor, getErr)
			}
			return fmt.Errorf("service principal %s still exists after destroy", descriptor)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
