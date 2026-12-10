//go:build (all || data_dashboard_widget_types) && !exclude_data_dashboard_widget_types

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// A built-in widget present in every organisation.
const (
	dashboardWidgetTypesAccBurndownID   = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.AnalyticsSprintBurndownWidget"
	dashboardWidgetTypesAccBurndownName = "Sprint Burndown"
	dashboardWidgetTypesAccPullReqID    = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.PullrequestsWidget"
)

const dashboardWidgetTypesAccProject = `
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}
`

func dashboardWidgetTypesAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// dashboardWidgetTypesAccCheckMatchesService reads the catalogue through the
// service and asserts that every entry of the data source's widget_types carries
// the values the service returned, in the service's order.
func dashboardWidgetTypesAccCheckMatchesService(node string, scope dashboard.WidgetScope, withProject bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes

		clients, err := dashboardWidgetTypesAccClient()
		if err != nil {
			return fmt.Errorf("creating the client: %w", err)
		}
		args := dashboard.GetWidgetTypesArgs{Scope: &scope}
		url := fmt.Sprintf("%s/_apis/dashboard/widgettypes?$scope=%s&api-version=7.1-preview.1", os.Getenv("AZDO_ORG_SERVICE_URL"), scope)
		if withProject {
			project := attrs["project_id"]
			args.Project = &project
			url = fmt.Sprintf("%s/%s/_apis/dashboard/widgettypes?$scope=%s&api-version=7.1-preview.1", os.Getenv("AZDO_ORG_SERVICE_URL"), project, scope)
		}
		got, err := clients.DashboardClient.GetWidgetTypes(context.Background(), args)
		if err != nil {
			return fmt.Errorf("reading the widget types: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-dashboard_widget_types", url, got)
		if got == nil || got.WidgetTypes == nil || len(*got.WidgetTypes) == 0 {
			return fmt.Errorf("the service returned no widget types for scope %s", scope)
		}

		if want := strconv.Itoa(len(*got.WidgetTypes)); attrs["widget_types.#"] != want {
			return fmt.Errorf("widget_types.# = %q, want %s", attrs["widget_types.#"], want)
		}
		for i, w := range *got.WidgetTypes {
			want := map[string]string{}
			setStr := func(k string, v *string) {
				if v != nil {
					want[k] = *v
				}
			}
			// A field the service omits must read back as null (absent from state).
			setNullableStr := func(k string, v *string) {
				if v != nil {
					want[k] = *v
				} else {
					want[k] = ""
				}
			}
			setBool := func(k string, v *bool) {
				if v != nil {
					want[k] = strconv.FormatBool(*v)
				}
			}
			setLen := func(k string, n int) { want[k+".#"] = strconv.Itoa(n) }
			setStr("name", w.Name)
			setStr("publisher_name", w.PublisherName)
			setStr("contribution_id", w.ContributionId)
			setStr("description", w.Description)
			setStr("catalog_icon_url", w.CatalogIconUrl)
			setStr("catalog_info_url", w.CatalogInfoUrl)
			setStr("loading_image_url", w.LoadingImageUrl)
			setStr("configuration_contribution_id", w.ConfigurationContributionId)
			setNullableStr("configuration_contribution_relative_id", w.ConfigurationContributionRelativeId)
			setNullableStr("content_uri", w.ContentUri)
			setNullableStr("default_settings", w.DefaultSettings)
			setBool("is_enabled", w.IsEnabled)
			setBool("is_visible_from_catalog", w.IsVisibleFromCatalog)
			setBool("is_name_configurable", w.IsNameConfigurable)
			setBool("configuration_required", w.ConfigurationRequired)
			setBool("analytics_service_required", w.AnalyticsServiceRequired)
			if w.AllowedSizes != nil {
				setLen("allowed_sizes", len(*w.AllowedSizes))
			}
			if w.Tags != nil {
				setLen("tags", len(*w.Tags))
			}
			if w.Keywords != nil {
				setLen("keywords", len(*w.Keywords))
			}
			if w.Targets != nil {
				setLen("targets", len(*w.Targets))
			}
			if w.SupportedScopes != nil {
				setLen("supported_scopes", len(*w.SupportedScopes))
			}
			if lb := w.LightboxOptions; lb != nil {
				if lb.Width != nil {
					want["lightbox_options.width"] = strconv.Itoa(*lb.Width)
				}
				if lb.Height != nil {
					want["lightbox_options.height"] = strconv.Itoa(*lb.Height)
				}
				if lb.Resizable != nil {
					want["lightbox_options.resizable"] = strconv.FormatBool(*lb.Resizable)
				}
			}
			for k, v := range want {
				key := fmt.Sprintf("widget_types.%d.%s", i, k)
				if attrs[key] != v {
					return fmt.Errorf("%s = %q, want %q", key, attrs[key], v)
				}
			}
		}
		return nil
	}
}

// dashboardWidgetTypesAccCheckEntry asserts attributes of the widget type with the
// given contribution ID.
func dashboardWidgetTypesAccCheckEntry(node, contributionID string, attrs map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		got := res.Primary.Attributes
		count, err := strconv.Atoi(got["widget_types.#"])
		if err != nil {
			return fmt.Errorf("widget_types.# is not a number: %w", err)
		}
		for i := 0; i < count; i++ {
			if got[fmt.Sprintf("widget_types.%d.contribution_id", i)] != contributionID {
				continue
			}
			for k, want := range attrs {
				if v := got[fmt.Sprintf("widget_types.%d.%s", i, k)]; v != want {
					return fmt.Errorf("widget_types.%d.%s = %q, want %q", i, k, v, want)
				}
			}
			return nil
		}
		return fmt.Errorf("%s.widget_types has no element with contribution_id %q", node, contributionID)
	}
}

func TestAccDashboardWidgetTypesDataSource_project(t *testing.T) {
	const tfNode = "data.betterado_dashboard_widget_types.test"
	config := dashboardWidgetTypesAccProject + `
data "betterado_dashboard_widget_types" "test" {
  scope      = "project_Team"
  project_id = data.betterado_project.project.id
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "scope", "project_Team"),
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					dashboardWidgetTypesAccCheckEntry(tfNode, dashboardWidgetTypesAccBurndownID, map[string]string{
						"name":                       dashboardWidgetTypesAccBurndownName,
						"publisher_name":             "ms",
						"is_enabled":                 "true",
						"is_visible_from_catalog":    "true",
						"analytics_service_required": "true",
						"lightbox_options.width":     "900",
						"lightbox_options.height":    "700",
						"lightbox_options.resizable": "true",
					}),
					dashboardWidgetTypesAccCheckMatchesService(tfNode, dashboard.WidgetScopeValues.Project_Team, true),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDashboardWidgetTypesDataSource_collection(t *testing.T) {
	const tfNode = "data.betterado_dashboard_widget_types.test"
	config := `
data "betterado_dashboard_widget_types" "test" {
  scope = "collection_User"
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", "collection_User"),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					dashboardWidgetTypesAccCheckEntry(tfNode, dashboardWidgetTypesAccPullReqID, map[string]string{
						"name":               "Pull Requests",
						"publisher_name":     "ms",
						"supported_scopes.#": "2",
					}),
					dashboardWidgetTypesAccCheckMatchesService(tfNode, dashboard.WidgetScopeValues.Collection_User, false),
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
