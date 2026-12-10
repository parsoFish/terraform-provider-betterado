//go:build (all || resource_reporting_chart_configuration) && !exclude_resource_reporting_chart_configuration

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
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/reportingchart"
)

const reportingChartQueryScope = "WorkItemTracking.Queries"

func reportingChartClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// reportingChartLive reads a chart straight from the API. A chart whose query
// no longer exists answers 403 (TF237179): it is as good as gone.
func reportingChartLive(project, id string) (*reportingchart.ChartConfiguration, error) {
	clients, err := reportingChartClient()
	if err != nil {
		return nil, err
	}
	chartID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	chart, err := clients.ReportingChartClient.GetChartConfiguration(context.Background(), reportingchart.GetArgs{Project: &project, ID: &chartID})
	if err != nil {
		if utils.ResponseWasNotFound(err) || strings.Contains(err.Error(), "TF237179") {
			return nil, nil
		}
		return nil, err
	}
	return chart, nil
}

func hclReportingChart(queryName, title, chartType, groupBy, direction string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
  area       = "My Queries"
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
}

resource "betterado_reporting_chart_configuration" "test" {
  project_id = data.betterado_project.project.id
  scope      = %[7]q
  group_key  = betterado_workitemquery.query.id
  title      = %[3]q
  chart_type = %[4]q

  transform_options = {
    filter   = betterado_workitemquery.query.id
    group_by = %[5]q
    order_by = {
      direction     = %[6]q
      property_name = %[5]q
    }
    measure = {
      aggregation = "count"
    }
  }
}
`, SharedFixtureProjectName, queryName, title, chartType, groupBy, direction, reportingChartQueryScope)
}

func hclReportingChartQueryOnly(queryName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
  area       = "My Queries"
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
}
`, SharedFixtureProjectName, queryName)
}

func checkReportingChartLive(node, title, chartType, groupBy, direction string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		chart, err := reportingChartLive(rs.Primary.Attributes["project_id"], rs.Primary.ID)
		if err != nil {
			return err
		}
		if chart == nil {
			return fmt.Errorf("the service does not serve chart %s", rs.Primary.ID)
		}
		if *chart.Title != title || *chart.ChartType != chartType || *chart.Scope != reportingChartQueryScope {
			return fmt.Errorf("live chart is %q/%q/%q, want %q/%q/%q", *chart.Title, *chart.ChartType, *chart.Scope, title, chartType, reportingChartQueryScope)
		}
		if *chart.GroupKey != rs.Primary.Attributes["group_key"] {
			return fmt.Errorf("live group key is %q, want %q", *chart.GroupKey, rs.Primary.Attributes["group_key"])
		}
		to := chart.TransformOptions
		if to == nil || *to.GroupBy != groupBy || *to.OrderBy.Direction != direction || *to.Measure.Aggregation != "count" {
			return fmt.Errorf("live transform options are %+v, want group by %q, direction %q, count", to, groupBy, direction)
		}
		url := fmt.Sprintf("%s/%s/_apis/Reporting/ChartConfiguration/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), rs.Primary.Attributes["project_id"], rs.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-reporting-chart-configuration", url, chart)
		return nil
	}
}

func TestAccReportingChartConfiguration_basic(t *testing.T) {
	queryName := testutils.GenerateResourceName()
	title := "By work item type " + testutils.GenerateResourceName()
	tf := "betterado_reporting_chart_configuration.test"
	var chartID, projectID string

	remember := func(s *terraform.State) error {
		rs := s.RootModule().Resources[tf]
		chartID, projectID = rs.Primary.ID, rs.Primary.Attributes["project_id"]
		return nil
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			if chartID == "" {
				return nil
			}
			return testutils.EventuallyGone(func() error {
				chart, err := reportingChartLive(projectID, chartID)
				if err != nil {
					return err
				}
				if chart != nil {
					return fmt.Errorf("chart %s is still served after destroy", chartID)
				}
				return nil
			})
		},
		Steps: []resource.TestStep{
			{
				Config: hclReportingChart(queryName, title, "barChart", "System.WorkItemType", "descending"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(tf, "id", regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)),
					resource.TestCheckResourceAttr(tf, "scope", reportingChartQueryScope),
					resource.TestCheckResourceAttrPair(tf, "group_key", "betterado_workitemquery.query", "id"),
					resource.TestCheckResourceAttr(tf, "title", title),
					resource.TestCheckResourceAttr(tf, "chart_type", "barChart"),
					resource.TestCheckResourceAttrPair(tf, "transform_options.filter", "betterado_workitemquery.query", "id"),
					resource.TestCheckResourceAttr(tf, "transform_options.group_by", "System.WorkItemType"),
					resource.TestCheckResourceAttr(tf, "transform_options.order_by.direction", "descending"),
					resource.TestCheckResourceAttr(tf, "transform_options.order_by.property_name", "System.WorkItemType"),
					resource.TestCheckResourceAttr(tf, "transform_options.measure.aggregation", "count"),
					remember,
					checkReportingChartLive(tf, title, "barChart", "System.WorkItemType", "descending"),
				),
			},
			{
				Config:             hclReportingChart(queryName, title, "barChart", "System.WorkItemType", "descending"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclReportingChart(queryName, title+" updated", "pieChart", "System.State", "ascending"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "title", title+" updated"),
					resource.TestCheckResourceAttr(tf, "chart_type", "pieChart"),
					resource.TestCheckResourceAttr(tf, "transform_options.group_by", "System.State"),
					resource.TestCheckResourceAttr(tf, "transform_options.order_by.direction", "ascending"),
					checkReportingChartLive(tf, title+" updated", "pieChart", "System.State", "ascending"),
				),
			},
			{
				Config:             hclReportingChart(queryName, title+" updated", "pieChart", "System.State", "ascending"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources[tf]
					return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.ID, nil
				},
			},
			// Removing the chart while its query stays: the service stops serving it.
			{
				Config: hclReportingChartQueryOnly(queryName),
				Check: func(*terraform.State) error {
					return testutils.EventuallyGone(func() error {
						chart, err := reportingChartLive(projectID, chartID)
						if err != nil {
							return err
						}
						if chart != nil {
							return fmt.Errorf("chart %s is still served after its resource was removed", chartID)
						}
						return nil
					})
				},
			},
		},
	})
}

func TestAccReportingChartConfiguration_validation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_reporting_chart_configuration" "test" {
  project_id = "p"
  scope      = "s"
  group_key  = "g"
  title      = "t"
  chart_type = "pieChart"
  transform_options = {
    filter = "q"
    order_by = {
      direction     = "sideways"
      property_name = "System.State"
    }
    measure = {
      aggregation = "count"
    }
  }
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`ascending`),
			},
			{
				Config: `
resource "betterado_reporting_chart_configuration" "test" {
  project_id = "p"
  scope      = "s"
  group_key  = "g"
  title      = "t"
  chart_type = "pieChart"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`transform_options`),
			},
		},
	})
}
