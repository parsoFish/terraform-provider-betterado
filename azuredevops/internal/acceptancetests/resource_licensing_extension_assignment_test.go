//go:build (all || resource_licensing_extension_assignment) && !exclude_resource_licensing_extension_assignment

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	// licensingExtensionAssignmentAccExtensionEnv names an installed extension with an assignable seat.
	licensingExtensionAssignmentAccExtensionEnv = "AZDO_TEST_LICENSING_EXTENSION_ID"
	// licensingExtensionAssignmentAccUserEnv names the organisation user to give the seat to.
	licensingExtensionAssignmentAccUserEnv = "AZDO_TEST_LICENSING_USER_ID"
)

// TestAccLicensingExtensionAssignment_Basic assigns an installed extension to a user, checks the
// assignment against the service, re-plans, imports it and checks the seat is released on destroy.
// Taking a seat of a paid extension is billed, so it runs only when the operator names an
// extension and a user in the environment.
func TestAccLicensingExtensionAssignment_Basic(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_licensing_extension_assignment")
	extensionID := os.Getenv(licensingExtensionAssignmentAccExtensionEnv)
	userID := os.Getenv(licensingExtensionAssignmentAccUserEnv)
	if extensionID == "" || userID == "" {
		t.Skipf("%s and %s not set: an installed extension with an assignable seat and a user are needed", licensingExtensionAssignmentAccExtensionEnv, licensingExtensionAssignmentAccUserEnv)
	}
	tf := "betterado_licensing_extension_assignment.assignment"
	config := licensingExtensionAssignmentAccConfig(extensionID, userID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             licensingExtensionAssignmentAccCheckDestroy(extensionID, userID),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", extensionID+"/"+userID),
					resource.TestCheckResourceAttr(tf, "extension_id", extensionID),
					resource.TestCheckResourceAttr(tf, "user_id", userID),
					resource.TestCheckResourceAttr(tf, "licensing_source", "account"),
					resource.TestCheckResourceAttr(tf, "is_auto_assignment", "false"),
					licensingExtensionAssignmentAccCheckAssigned(extensionID, userID),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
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

func licensingExtensionAssignmentAccConfig(extensionID, userID string) string {
	return fmt.Sprintf(`
resource "betterado_licensing_extension_assignment" "assignment" {
  extension_id = %q
  user_id      = %q
}
`, extensionID, userID)
}

// licensingExtensionAssignmentAccStatus asks the service whether the user holds the extension.
func licensingExtensionAssignmentAccStatus(extensionID, userID string) (bool, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return false, fmt.Errorf("building the Azure DevOps client: %w", err)
	}
	status, err := clients.LicensingClient.GetExtensionStatusForUsers(clients.Ctx, licensing.GetExtensionStatusForUsersArgs{ExtensionId: &extensionID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return false, nil
		}
		return false, err
	}
	_ = testutils.CaptureLiveEvidence("acceptance-resource-licensing-extension-assignment",
		licensingAccServiceURL("vssps", "_apis/licensing/extensionentitlements/all/"+extensionID), status)
	if status == nil {
		return false, nil
	}
	for id, details := range *status {
		if strings.EqualFold(id, userID) && details.AssignmentStatus != nil {
			return strings.EqualFold(*details.AssignmentStatus, "assigned"), nil
		}
	}
	return false, nil
}

func licensingExtensionAssignmentAccCheckAssigned(extensionID, userID string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if _, err := uuid.Parse(userID); err != nil {
			return fmt.Errorf("%s is not a user id: %w", licensingExtensionAssignmentAccUserEnv, err)
		}
		assigned, err := licensingExtensionAssignmentAccStatus(extensionID, userID)
		if err != nil {
			return err
		}
		if !assigned {
			return fmt.Errorf("the service does not list user %s as holding extension %s", userID, extensionID)
		}
		return nil
	}
}

func licensingExtensionAssignmentAccCheckDestroy(extensionID, userID string) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			assigned, err := licensingExtensionAssignmentAccStatus(extensionID, userID)
			if err != nil {
				return err
			}
			if assigned {
				return fmt.Errorf("user %s still holds extension %s after destroy", userID, extensionID)
			}
			return nil
		})
	}
}
