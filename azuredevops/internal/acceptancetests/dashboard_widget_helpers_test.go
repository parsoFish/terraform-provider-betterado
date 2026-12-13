//go:build (all || resource_dashboard_widget || data_dashboard_widget) && !exclude_resource_dashboard_widget && !exclude_data_dashboard_widget

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const dashboardWidgetMarkdownContribution = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget"

func getDashboardWidgetDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// dashboardWidgetArgsOf reads the route of the widget in resource tfNode out of the state.
func dashboardWidgetArgsOf(s *terraform.State, tfNode string) (dashboard.GetWidgetArgs, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return dashboard.GetWidgetArgs{}, fmt.Errorf("resource %s not found in state", tfNode)
	}
	dashboardID, err := uuid.Parse(res.Primary.Attributes["dashboard_id"])
	if err != nil {
		return dashboard.GetWidgetArgs{}, fmt.Errorf("parsing dashboard_id: %w", err)
	}
	widgetID, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return dashboard.GetWidgetArgs{}, fmt.Errorf("parsing widget id: %w", err)
	}
	args := dashboard.GetWidgetArgs{
		Project:     converter.String(res.Primary.Attributes["project_id"]),
		DashboardId: &dashboardID,
		WidgetId:    &widgetID,
	}
	if teamID := res.Primary.Attributes["team_id"]; teamID != "" {
		args.Team = converter.String(teamID)
	}
	return args, nil
}

// checkDashboardWidgetLive reads the widget back from the service and hands it to verify.
func checkDashboardWidgetLive(tfNode string, verify func(w *dashboard.Widget) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		args, err := dashboardWidgetArgsOf(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := getDashboardWidgetDirectClient()
		if err != nil {
			return fmt.Errorf("getting client: %w", err)
		}
		w, err := clients.DashboardClient.GetWidget(context.Background(), args)
		if err != nil {
			return fmt.Errorf("reading widget %s: %w", args.WidgetId, err)
		}
		return verify(w)
	}
}

func checkDashboardWidgetDestroyed(s *terraform.State) error {
	clients, err := getDashboardWidgetDirectClient()
	if err != nil {
		return fmt.Errorf("getting client: %w", err)
	}
	for name, res := range s.RootModule().Resources {
		if res.Type != "betterado_dashboard_widget" {
			continue
		}
		args, err := dashboardWidgetArgsOf(s, name)
		if err != nil {
			return err
		}
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.DashboardClient.GetWidget(context.Background(), args)
			if err == nil {
				return fmt.Errorf("widget %s still exists", args.WidgetId)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("unexpected error looking up widget %s: %w", args.WidgetId, err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func dashboardWidgetSameJSON(a, b string) bool {
	var av, bv any
	if json.Unmarshal([]byte(a), &av) != nil || json.Unmarshal([]byte(b), &bv) != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}
