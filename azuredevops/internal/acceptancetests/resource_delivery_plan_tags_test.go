//go:build (all || resource_delivery_plan) && !exclude_resource_delivery_plan

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const deliveryPlanTagsFirst = `
  type = "deliveryTimelineView"
  tag_style_settings = [
    {
      name       = "urgent"
      is_enabled = true
      settings = {
        "background-color" = "#ff0000"
      }
    },
    {
      name = "later"
      settings = {
        "background-color" = "#00ff00"
      }
    },
  ]
`

const deliveryPlanTagsSecond = `
  tag_style_settings = [
    {
      name       = "urgent"
      is_enabled = false
      settings = {
        "background-color" = "#0000ff"
      }
    },
  ]
`

const deliveryPlanTagsEmptied = `
  tag_style_settings = []
`

// deliveryPlanLiveTagStyles checks the number of tag style rules the service
// holds and, for the first one, its name and whether it is on.
func deliveryPlanLiveTagStyles(node string, count int, firstName, firstColor string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		plan, _, err := deliveryPlanLive(s, node)
		if err != nil {
			return err
		}
		props, ok := plan.Properties.(map[string]interface{})
		if !ok {
			return fmt.Errorf("live plan properties have type %T", plan.Properties)
		}
		rules, _ := props["tagStyleSettings"].([]interface{})
		if len(rules) != count {
			return fmt.Errorf("live tagStyleSettings has %d entries, want %d", len(rules), count)
		}
		if count == 0 {
			return nil
		}
		first, _ := rules[0].(map[string]interface{})
		settings, _ := first["settings"].(map[string]interface{})
		if first["name"] != firstName || settings["background-color"] != firstColor {
			return fmt.Errorf("live first tag style = %v, want name %q colour %q", first, firstName, firstColor)
		}
		if plan.Type == nil || string(*plan.Type) != "deliveryTimelineView" {
			return fmt.Errorf("live plan type = %v, want deliveryTimelineView", plan.Type)
		}
		return nil
	}
}

// TestAccDeliveryPlanResource_tagStyleSettings sets the tag style rules to
// non-default values, asserts them (and the plan type and the caller's
// permissions) by read-back from state and the live service, changes them in an
// update step, removes them with an empty list and imports the plan.
func TestAccDeliveryPlanResource_tagStyleSettings(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanTagsFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "type", "deliveryTimelineView"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "user_permissions"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.#", "2"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.0.name", "urgent"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.0.settings.background-color", "#ff0000"),
					// A rule is on unless it says otherwise.
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.1.name", "later"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.1.is_enabled", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.1.settings.background-color", "#00ff00"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.#", "0"),
					deliveryPlanLiveTagStyles(deliveryPlanTF, 2, "urgent", "#ff0000"),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanTagsFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanTagsSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "type", "deliveryTimelineView"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.0.is_enabled", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.0.settings.background-color", "#0000ff"),
					deliveryPlanLiveTagStyles(deliveryPlanTF, 1, "urgent", "#0000ff"),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanTagsSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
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
			// An empty list removes the tag styles.
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanTagsEmptied),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "tag_style_settings.#", "0"),
					deliveryPlanLiveTagStyles(deliveryPlanTF, 0, "", ""),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanTagsEmptied),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDeliveryPlanDataSource_tagStyleSettings reads the tag style rules, the
// plan type and the caller's permissions back through the data source.
func TestAccDeliveryPlanDataSource_tagStyleSettings(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()
	const ds = "data.betterado_delivery_plan.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanTagsFirst) + `
data "betterado_delivery_plan" "test" {
  project_id = betterado_delivery_plan.test.project_id
  id         = betterado_delivery_plan.test.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "type", "deliveryTimelineView"),
					resource.TestCheckResourceAttrPair(ds, "user_permissions", deliveryPlanTF, "user_permissions"),
					resource.TestCheckResourceAttr(ds, "tag_style_settings.#", "2"),
					resource.TestCheckResourceAttr(ds, "tag_style_settings.0.name", "urgent"),
					resource.TestCheckResourceAttr(ds, "tag_style_settings.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(ds, "tag_style_settings.0.settings.background-color", "#ff0000"),
					resource.TestCheckResourceAttr(ds, "tag_style_settings.1.name", "later"),
				),
			},
		},
	})
}
