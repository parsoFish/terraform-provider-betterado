//go:build (all || resource_delivery_plan) && !exclude_resource_delivery_plan

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const deliveryPlanTF = "betterado_delivery_plan.test"

// deliveryPlanDirectClient builds an AggregatedClient from the AZDO env vars,
// for read-back and destroy checks that look at the live service.
func deliveryPlanDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// deliveryPlanLive reads the plan behind a state resource straight from the API.
func deliveryPlanLive(s *terraform.State, node string) (*azwork.Plan, string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", node)
	}
	clients, err := deliveryPlanDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building the live client: %w", err)
	}
	project, id := res.Primary.Attributes["project_id"], res.Primary.ID
	plan, err := clients.WorkClient.GetPlan(context.Background(), azwork.GetPlanArgs{Project: &project, Id: &id})
	return plan, project, err
}

func deliveryPlanDestroyed(s *terraform.State) error {
	clients, err := deliveryPlanDirectClient()
	if err != nil {
		return fmt.Errorf("building the live client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_delivery_plan" {
			continue
		}
		project, id := res.Primary.Attributes["project_id"], res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			plan, getErr := clients.WorkClient.GetPlan(context.Background(), azwork.GetPlanArgs{Project: &project, Id: &id})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return getErr
			}
			// The service can answer a deleted plan with an empty body.
			if plan == nil || plan.Id == nil {
				return nil
			}
			return fmt.Errorf("delivery plan %s still exists", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// deliveryPlanCaptureEvidence records the live plan once per run.
func deliveryPlanCaptureEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		plan, project, err := deliveryPlanLive(s, node)
		if err != nil || plan == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/work/plans/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project, s.RootModule().Resources[node].Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-delivery-plan", url, plan)
		return nil
	}
}

// deliveryPlanLiveCardSettings checks the card settings the service holds.
func deliveryPlanLiveCardSettings(node string, want azwork.CardFieldSettings) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		plan, _, err := deliveryPlanLive(s, node)
		if err != nil {
			return err
		}
		props, ok := plan.Properties.(map[string]interface{})
		if !ok {
			return fmt.Errorf("live plan properties have type %T", plan.Properties)
		}
		cardSettings, _ := props["cardSettings"].(map[string]interface{})
		fields, _ := cardSettings["fields"].(map[string]interface{})
		for key, wanted := range map[string]interface{}{
			"showId":                  *want.ShowId,
			"showParent":              *want.ShowParent,
			"showState":               *want.ShowState,
			"showTags":                *want.ShowTags,
			"showAssignedTo":          *want.ShowAssignedTo,
			"showEmptyFields":         *want.ShowEmptyFields,
			"showChildRollup":         *want.ShowChildRollup,
			"assignedToDisplayFormat": string(*want.AssignedToDisplayFormat),
		} {
			if fields[key] != wanted {
				return fmt.Errorf("live card setting %s = %v, want %v", key, fields[key], wanted)
			}
		}
		return nil
	}
}

func deliveryPlanHCL(teamName, planName, cardSettings string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_delivery_plan" "test" {
  project_id = data.betterado_project.project.id
  name       = %[3]q
  team_backlog_mappings = [{
    team_id                 = betterado_team.test.id
    category_reference_name = "Microsoft.FeatureCategory"
  }]
%[4]s
}
`, SharedFixtureProjectName, teamName, planName, cardSettings)
}

const deliveryPlanCardSettingsFirst = `
  card_settings = {
    show_id                    = true
    show_parent                = true
    show_state                 = false
    show_tags                  = false
    show_empty_fields          = true
    show_child_rollup          = true
    show_assigned_to           = true
    assigned_to_display_format = "fullName"
  }
`

const deliveryPlanCardSettingsSecond = `
  card_settings = {
    show_id                    = false
    show_parent                = false
    show_state                 = true
    show_tags                  = true
    show_empty_fields          = false
    show_child_rollup          = false
    show_assigned_to           = false
    assigned_to_display_format = "avatarOnly"
  }
`

// TestAccDeliveryPlanResource_basic creates a delivery plan with non-default
// card settings, asserts them by read-back (state and the live service),
// checks idempotency, updates every card setting and the name, and imports it.
func TestAccDeliveryPlanResource_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanCardSettingsFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "id"),
					resource.TestCheckResourceAttrPair(deliveryPlanTF, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "name", planName),
					resource.TestCheckResourceAttr(deliveryPlanTF, "team_backlog_mappings.#", "1"),
					resource.TestCheckResourceAttrPair(deliveryPlanTF, "team_backlog_mappings.0.team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "team_backlog_mappings.0.category_reference_name", "Microsoft.FeatureCategory"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_id", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_parent", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_state", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_tags", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_empty_fields", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_child_rollup", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_assigned_to", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.assigned_to_display_format", "fullName"),
					// core_fields is derived by the service from the show_* settings.
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.#", "3"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.0.reference_name", "System.AssignedTo"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.0.is_identity", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.1.reference_name", "System.Id"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.1.display_name", "ID"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.1.field_type", "integer"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.2.reference_name", "System.Parent"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "created_by.display_name"),
					deliveryPlanLiveCardSettings(deliveryPlanTF, deliveryPlanWantFirst()),
					deliveryPlanCaptureEvidence(deliveryPlanTF),
				),
			},
			// Idempotency: the same config plans no change.
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanCardSettingsFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: rename and flip every card setting.
			{
				Config: deliveryPlanHCL(teamName, renamed, deliveryPlanCardSettingsSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "name", renamed),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_id", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_parent", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_state", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_tags", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_empty_fields", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_child_rollup", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_assigned_to", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.assigned_to_display_format", "avatarOnly"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.#", "2"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.0.reference_name", "System.State"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.1.reference_name", "System.Tags"),
					deliveryPlanLiveCardSettings(deliveryPlanTF, deliveryPlanWantSecond()),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, renamed, deliveryPlanCardSettingsSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<project ID>/<plan ID>".
			{
				ResourceName:      deliveryPlanTF,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[deliveryPlanTF]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", deliveryPlanTF)
					}
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
				},
			},
			// Import by "<project name>/<plan ID>".
			{
				ResourceName:      deliveryPlanTF,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[deliveryPlanTF]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", deliveryPlanTF)
					}
					return SharedFixtureProjectName + "/" + res.Primary.ID, nil
				},
			},
		},
	})
}

// TestAccDeliveryPlanResource_defaults creates a plan without card_settings and
// reads back the service's defaults, then adopts them without a diff.
func TestAccDeliveryPlanResource_defaults(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "id"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_assigned_to", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_state", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_tags", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.show_id", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.assigned_to_display_format", "avatarAndFullName"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "card_settings.core_fields.#", "3"),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDeliveryPlanDataSource_basic reads a plan back through the data source.
func TestAccDeliveryPlanDataSource_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()
	const ds = "data.betterado_delivery_plan.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanCardSettingsFirst) + `
data "betterado_delivery_plan" "test" {
  project_id = betterado_delivery_plan.test.project_id
  id         = betterado_delivery_plan.test.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "name", planName),
					resource.TestCheckResourceAttr(ds, "card_settings.show_id", "true"),
					resource.TestCheckResourceAttr(ds, "card_settings.assigned_to_display_format", "fullName"),
					resource.TestCheckResourceAttr(ds, "card_settings.core_fields.#", "3"),
					resource.TestCheckResourceAttr(ds, "team_backlog_mappings.#", "1"),
					resource.TestCheckResourceAttrPair(ds, "team_backlog_mappings.0.team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttrPair(ds, "created_by.display_name", deliveryPlanTF, "created_by.display_name"),
				),
			},
		},
	})
}

func deliveryPlanWantFirst() azwork.CardFieldSettings {
	return deliveryPlanWantSettings(true, true, false, false, true, true, true, azwork.IdentityDisplayFormatValues.FullName)
}

func deliveryPlanWantSecond() azwork.CardFieldSettings {
	return deliveryPlanWantSettings(false, false, true, true, false, false, false, azwork.IdentityDisplayFormatValues.AvatarOnly)
}

func deliveryPlanWantSettings(showID, showParent, showState, showTags, showEmpty, showRollup, showAssigned bool, format azwork.IdentityDisplayFormat) azwork.CardFieldSettings {
	return azwork.CardFieldSettings{
		ShowId: &showID, ShowParent: &showParent, ShowState: &showState, ShowTags: &showTags,
		ShowEmptyFields: &showEmpty, ShowChildRollup: &showRollup, ShowAssignedTo: &showAssigned,
		AssignedToDisplayFormat: &format,
	}
}
