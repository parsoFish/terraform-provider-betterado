//go:build (all || data_delivery_plans) && !exclude_data_delivery_plans

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const deliveryPlansTF = "data.betterado_delivery_plans.test"

// TestAccDeliveryPlansDataSource_lists creates one delivery plan through the
// service's API (the data source is read-only, and the plan resource is another
// package's), lists the fixture project's plans, and asserts the new plan's
// attributes against what the service holds. The plan is deleted when the test
// ends. Other tests may hold plans in the project at the same time, so the list
// is searched by the generated name rather than counted.
func TestAccDeliveryPlansDataSource_lists(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	team, err := clients.CoreClient.GetTeam(clients.Ctx, adocore.GetTeamArgs{
		ProjectId: converter.String(projectID),
		TeamId:    converter.String(SharedFixtureProjectName + " Team"),
	})
	if err != nil || team == nil || team.Id == nil {
		t.Fatalf("reading the default team of the fixture project: %v", err)
	}

	planName := testutils.GenerateResourceName()
	planType := adowork.PlanTypeValues.DeliveryTimelineView
	created, err := clients.WorkClient.CreatePlan(clients.Ctx, adowork.CreatePlanArgs{
		Project: converter.String(projectID),
		PostedPlan: &adowork.CreatePlan{
			Name:        converter.String(planName),
			Description: converter.String("created by the delivery plans data source test"),
			Type:        &planType,
			Properties: map[string]interface{}{
				"teamBacklogMappings": []map[string]string{
					{"teamId": team.Id.String(), "categoryReferenceName": "Microsoft.FeatureCategory"},
				},
			},
		},
	})
	if err != nil || created == nil || created.Id == nil {
		t.Fatalf("creating the delivery plan the data source lists: %v", err)
	}
	planID := created.Id.String()
	t.Cleanup(func() {
		if delErr := clients.WorkClient.DeletePlan(clients.Ctx, adowork.DeletePlanArgs{
			Project: converter.String(projectID),
			Id:      converter.String(planID),
		}); delErr != nil {
			t.Errorf("deleting delivery plan %s (%s): %v", planName, planID, delErr)
		}
	})

	config := fmt.Sprintf(`
data "betterado_delivery_plans" "test" {
  project_id = %[1]q
}
`, projectID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deliveryPlansTF, "id", projectID),
					checkDeliveryPlansListsPlan(planName, planID, team.Id.String()),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDeliveryPlansListsPlan asserts the plan appears in the data source with
// the attributes the service holds for it, and captures the service's answer as
// live evidence.
func checkDeliveryPlansListsPlan(name, id, teamID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[deliveryPlansTF]
		if !ok {
			return fmt.Errorf("data source %s not found in state", deliveryPlansTF)
		}
		attrs := rs.Primary.Attributes
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		live, err := clients.WorkClient.GetPlan(clients.Ctx, adowork.GetPlanArgs{
			Project: converter.String(attrs["project_id"]),
			Id:      converter.String(id),
		})
		if err != nil {
			return fmt.Errorf("reading plan %s from the service: %w", id, err)
		}
		url := fmt.Sprintf("%s/%s/_apis/work/plans/%s?api-version=7.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), attrs["project_id"], id)
		_ = testutils.CaptureLiveEvidence("acceptance-data-delivery-plans", url, live)

		n, _ := strconv.Atoi(attrs["plans.#"])
		for i := 0; i < n; i++ {
			prefix := fmt.Sprintf("plans.%d.", i)
			if attrs[prefix+"name"] != name {
				continue
			}
			want := map[string]string{
				"id":                              id,
				"type":                            "deliveryTimelineView",
				"description":                     "created by the delivery plans data source test",
				"revision":                        strconv.Itoa(converter.ToInt(live.Revision, -1)),
				"team_backlog_mappings.#":         "1",
				"team_backlog_mappings.0.team_id": teamID,
				"team_backlog_mappings.0.category_reference_name": "Microsoft.FeatureCategory",
			}
			for key, w := range want {
				if got := attrs[prefix+key]; got != w {
					return fmt.Errorf("%s%s = %q, want %q", prefix, key, got, w)
				}
			}
			for _, key := range []string{"created_date", "modified_date", "created_by.display_name", "user_permissions"} {
				if attrs[prefix+key] == "" {
					return fmt.Errorf("%s%s is not set", prefix, key)
				}
			}
			return nil
		}
		return fmt.Errorf("plan %q is not in the data source (%d plans)", name, n)
	}
}
