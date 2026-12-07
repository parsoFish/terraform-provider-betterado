//go:build (all || resource_delivery_plan) && !exclude_resource_delivery_plan

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const deliveryPlanViewFirst = `
  description = "first description"
  criteria = [
    {
      field_name = "System.Tags"
      operator   = "Contains"
      value      = "roadmap"
    },
    {
      field_name       = "System.State"
      operator         = "="
      value            = "Active"
      logical_operator = "AND"
    },
  ]
  markers = [
    {
      color = "#ff0000"
      date  = "2031-01-31T00:00:00Z"
      label = "Launch"
    },
    {
      color = "#00ff00"
      date  = "2031-06-30T00:00:00Z"
      label = "Review"
    },
  ]
  style_settings = [
    {
      name       = "Roadmap cards"
      is_enabled = true
      filter     = "[System.Tags] Contains 'roadmap' AND [System.State] = 'Active'"
      clauses = [
        {
          field_name = "System.Tags"
          operator   = "Contains"
          value      = "roadmap"
        },
        {
          field_name       = "System.State"
          operator         = "="
          value            = "Active"
          logical_operator = "AND"
        },
      ]
      settings = {
        "background-color" = "#ffcc00"
        "title-color"      = "#333333"
      }
    },
  ]
`

const deliveryPlanViewSecond = `
  description = "second description"
  criteria = [
    {
      field_name = "System.State"
      operator   = "="
      value      = "New"
    },
  ]
  markers = [
    {
      color = "#0000ff"
      date  = "2032-03-15T02:00:00+02:00"
      label = "Freeze"
    },
  ]
  style_settings = [
    {
      name       = "Urgent cards"
      is_enabled = false
      filter     = "[System.Tags] Contains 'urgent'"
      clauses = [
        {
          field_name = "System.Tags"
          operator   = "Contains"
          value      = "urgent"
        },
      ]
      settings = {
        "background-color" = "#ff0000"
      }
    },
  ]
`

const deliveryPlanViewEmptied = `
  criteria       = []
  markers        = []
  style_settings = []
`

// deliveryPlanViewRevision remembers an attribute of the first step so a later
// step can assert that it moved.
func deliveryPlanViewRevision(node string, seen *int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		revision, err := strconv.Atoi(res.Primary.Attributes["revision"])
		if err != nil {
			return fmt.Errorf("revision %q is not a number: %w", res.Primary.Attributes["revision"], err)
		}
		if *seen != 0 && revision <= *seen {
			return fmt.Errorf("revision %d did not grow past %d after an update", revision, *seen)
		}
		*seen = revision
		return nil
	}
}

// TestAccDeliveryPlanResource_viewSettings sets the description, criteria,
// markers and card style rules to non-default values, asserts them by
// read-back (state and the live service) together with the computed identity,
// date and revision attributes, changes every one in an update step, and
// imports the plan.
func TestAccDeliveryPlanResource_viewSettings(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()
	var revision int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanViewFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "description", "first description"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.#", "2"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.0.field_name", "System.Tags"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.0.operator", "Contains"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.0.value", "roadmap"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.1.field_name", "System.State"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.1.logical_operator", "AND"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "criteria.1.index"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.#", "2"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.0.color", "#ff0000"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.0.date", "2031-01-31T00:00:00Z"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.0.label", "Launch"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.1.label", "Review"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.name", "Roadmap cards"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.settings.background-color", "#ffcc00"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.filter", "[System.Tags] Contains 'roadmap' AND [System.State] = 'Active'"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.#", "2"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.0.field_name", "System.Tags"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.0.index", "0"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.0.operator", "Contains"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.0.value", "roadmap"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.1.field_name", "System.State"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.1.index", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.1.logical_operator", "AND"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.1.operator", "="),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.1.value", "Active"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.0.index", "0"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.1.index", "1"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "id"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "revision"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "created_date"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "modified_date"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "created_by.id"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "created_by.display_name"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "modified_by.id"),
					resource.TestCheckResourceAttrSet(deliveryPlanTF, "modified_by.display_name"),
					deliveryPlanViewRevision(deliveryPlanTF, &revision),
					deliveryPlanLiveView(deliveryPlanTF, "first description", 2, 2, 1),
					deliveryPlanCaptureEvidence(deliveryPlanTF),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanViewFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanViewSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "description", "second description"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.0.value", "New"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.0.label", "Freeze"),
					// The service keeps the instant; the plan keeps the spelling it was written in.
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.0.date", "2032-03-15T02:00:00+02:00"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.name", "Urgent cards"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.is_enabled", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.0.value", "urgent"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.settings.background-color", "#ff0000"),
					deliveryPlanViewRevision(deliveryPlanTF, &revision),
					deliveryPlanLiveView(deliveryPlanTF, "second description", 1, 1, 1),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanViewSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      deliveryPlanTF,
				ImportState:       true,
				ImportStateVerify: true,
				// The service answers a marker date in UTC; an import has no
				// written spelling to keep.
				ImportStateVerifyIgnore: []string{"markers.0.date"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[deliveryPlanTF]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", deliveryPlanTF)
					}
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
				},
			},
			// Empty lists remove criteria, markers and style rules.
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanViewEmptied),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.#", "0"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.#", "0"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.#", "0"),
					deliveryPlanLiveView(deliveryPlanTF, "second description", 0, 0, 0),
				),
			},
			// An empty description empties the description.
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanViewEmptied+"  description = \"\"\n"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "description", ""),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanViewEmptied+"  description = \"\"\n"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// deliveryPlanLiveView checks the description and the number of criteria,
// markers and style rules the service holds.
func deliveryPlanLiveView(node, description string, criteria, markers, styles int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		plan, _, err := deliveryPlanLive(s, node)
		if err != nil {
			return err
		}
		if plan.Description == nil || *plan.Description != description {
			return fmt.Errorf("live description = %v, want %q", plan.Description, description)
		}
		props, ok := plan.Properties.(map[string]interface{})
		if !ok {
			return fmt.Errorf("live plan properties have type %T", plan.Properties)
		}
		for key, want := range map[string]int{"criteria": criteria, "markers": markers, "styleSettings": styles} {
			list, _ := props[key].([]interface{})
			if len(list) != want {
				return fmt.Errorf("live %s has %d entries, want %d", key, len(list), want)
			}
		}
		return nil
	}
}

const deliveryPlanStylePlain = `
  style_settings = [
    {
      name = "Plain"
      settings = {
        "title-color" = "#112233"
      }
    },
  ]
`

const deliveryPlanStyleFull = `
  style_settings = [
    {
      name       = "Full"
      is_enabled = false
      filter     = "[System.Tags] Contains 'full'"
      clauses = [
        {
          field_name = "System.Tags"
          operator   = "Contains"
          value      = "full"
        },
      ]
      settings = {
        "title-color" = "#445566"
      }
    },
  ]
`

// TestAccDeliveryPlanResource_styleRuleDefaults gives a rule only a name and a
// style: the service holds no filter or clauses for it, and the rule is on.
func TestAccDeliveryPlanResource_styleRuleDefaults(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanStylePlain),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.filter", ""),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.#", "0"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "criteria.#", "0"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "markers.#", "0"),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanStylePlain),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// A rule given a filter, clauses and a switch.
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanStyleFull),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.name", "Full"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.is_enabled", "false"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.filter", "[System.Tags] Contains 'full'"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.#", "1"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.0.field_name", "System.Tags"),
				),
			},
			// Back to a name and a style: the rule falls back to its defaults.
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanStylePlain),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.name", "Plain"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.filter", ""),
					resource.TestCheckResourceAttr(deliveryPlanTF, "style_settings.0.clauses.#", "0"),
				),
			},
			{
				Config:             deliveryPlanHCL(teamName, planName, deliveryPlanStylePlain),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDeliveryPlanDataSource_viewSettings reads the description, criteria,
// markers, style rules, dates, revision and identities of a plan back through
// the data source.
func TestAccDeliveryPlanDataSource_viewSettings(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	planName := testutils.GenerateResourceName()
	const ds = "data.betterado_delivery_plan.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             deliveryPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: deliveryPlanHCL(teamName, planName, deliveryPlanViewFirst) + `
data "betterado_delivery_plan" "test" {
  project_id = betterado_delivery_plan.test.project_id
  id         = betterado_delivery_plan.test.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "description", "first description"),
					resource.TestCheckResourceAttr(ds, "criteria.#", "2"),
					resource.TestCheckResourceAttr(ds, "criteria.1.logical_operator", "AND"),
					resource.TestCheckResourceAttr(ds, "markers.#", "2"),
					resource.TestCheckResourceAttr(ds, "markers.0.label", "Launch"),
					resource.TestCheckResourceAttr(ds, "markers.0.date", "2031-01-31T00:00:00Z"),
					resource.TestCheckResourceAttr(ds, "style_settings.#", "1"),
					resource.TestCheckResourceAttr(ds, "style_settings.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(ds, "style_settings.0.clauses.#", "2"),
					resource.TestCheckResourceAttr(ds, "style_settings.0.settings.title-color", "#333333"),
					resource.TestCheckResourceAttrPair(ds, "revision", deliveryPlanTF, "revision"),
					resource.TestCheckResourceAttrPair(ds, "created_date", deliveryPlanTF, "created_date"),
					resource.TestCheckResourceAttrPair(ds, "modified_date", deliveryPlanTF, "modified_date"),
					resource.TestCheckResourceAttrPair(ds, "created_by.id", deliveryPlanTF, "created_by.id"),
					resource.TestCheckResourceAttrPair(ds, "modified_by.id", deliveryPlanTF, "modified_by.id"),
					resource.TestCheckResourceAttrSet(ds, "modified_by.display_name"),
				),
			},
		},
	})
}
