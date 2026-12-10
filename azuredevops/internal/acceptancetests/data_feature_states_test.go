//go:build (all || data_feature_states) && !exclude_data_feature_states

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const featureStatesAccNode = "data.betterado_feature_states.test"

// featureStatesAccFeatureIDs are the project features every project carries.
var featureStatesAccFeatureIDs = []string{
	"ms.vss-work.agile",
	"ms.vss-code.version-control",
	"ms.vss-build.pipelines",
}

// TestAccFeatureStatesDataSource_basic queries three project features through
// the plain query route with scope_values, then compares every attribute of
// every returned entry with an independent API query.
func TestAccFeatureStatesDataSource_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureStatesAccBasic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureStatesAccNode, "feature_ids.#", "3"),
					resource.TestCheckResourceAttr(featureStatesAccNode, "feature_states.%", "3"),
					resource.TestCheckResourceAttrSet(featureStatesAccNode, "scope_values.project"),
					featureStatesAccCheckEntries(featureStatesAccNode, "", ""),
				),
			},
			{
				Config:             hclFeatureStatesAccBasic(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeatureStatesDataSource_namedScope queries through the named-scope
// route (user scope host) and checks it agrees with the API.
func TestAccFeatureStatesDataSource_namedScope(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureStatesAccNamedScope(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureStatesAccNode, "scope_name", "project"),
					resource.TestCheckResourceAttrSet(featureStatesAccNode, "scope_value"),
					resource.TestCheckResourceAttr(featureStatesAccNode, "feature_states.%", "3"),
					featureStatesAccCheckEntries(featureStatesAccNode, "project", "scope_value"),
				),
			},
			{
				Config:             hclFeatureStatesAccNamedScope(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeatureStatesDataSource_defaultScope queries through the
// default-scope route for the host user scope (no project).
func TestAccFeatureStatesDataSource_defaultScope(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureStatesAccDefaultScope(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureStatesAccNode, "user_scope", "host"),
					resource.TestCheckResourceAttr(featureStatesAccNode, "feature_states.%", "3"),
					resource.TestCheckResourceAttr(featureStatesAccNode, "feature_states.ms.vss-work.agile.feature_id", "ms.vss-work.agile"),
				),
			},
			{
				Config:             hclFeatureStatesAccDefaultScope(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func featureStatesAccIDsHCL() string {
	quoted := make([]string, 0, len(featureStatesAccFeatureIDs))
	for _, id := range featureStatesAccFeatureIDs {
		quoted = append(quoted, fmt.Sprintf("%q", id))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func hclFeatureStatesAccBasic() string {
	return fmt.Sprintf(`
data "betterado_project" "demo" {
  name = %[1]q
}

data "betterado_feature_states" "test" {
  feature_ids = %[2]s
  scope_values = {
    project = data.betterado_project.demo.id
  }
}
`, SharedFixtureProjectName, featureStatesAccIDsHCL())
}

func hclFeatureStatesAccNamedScope() string {
	return fmt.Sprintf(`
data "betterado_project" "demo" {
  name = %[1]q
}

data "betterado_feature_states" "test" {
  feature_ids = %[2]s
  scope_name  = "project"
  scope_value = data.betterado_project.demo.id
}
`, SharedFixtureProjectName, featureStatesAccIDsHCL())
}

func hclFeatureStatesAccDefaultScope() string {
	return fmt.Sprintf(`
data "betterado_feature_states" "test" {
  feature_ids = %[1]s
  user_scope  = "host"
}
`, featureStatesAccIDsHCL())
}

// featureStatesAccCheckEntries queries the API directly with the same inputs
// and asserts every attribute of every feature_states entry equals it. When
// scopeName is set the named-scope route is used with the value found in the
// given attribute of the data source, otherwise the plain route with the
// project scope_value.
func featureStatesAccCheckEntries(tfNode, scopeName, scopeValueAttr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource not found: %s", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}

		ids := featureStatesAccFeatureIDs
		query := &featuremanagementapi.ContributedFeatureStateQuery{FeatureIds: &ids}
		var result *featuremanagementapi.ContributedFeatureStateQuery
		var url string
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		if scopeName != "" {
			scopeValue := res.Primary.Attributes[scopeValueAttr]
			result, err = clients.FeatureManagementClient.QueryFeatureStatesForNamedScope(context.Background(),
				featuremanagementapi.QueryFeatureStatesForNamedScopeArgs{
					Query: query, UserScope: converter.String("host"),
					ScopeName: converter.String(scopeName), ScopeValue: converter.String(scopeValue),
				})
			url = fmt.Sprintf("%s/_apis/FeatureManagement/FeatureStatesQuery/host/%s/%s?api-version=7.1-preview.1", orgURL, scopeName, scopeValue)
		} else {
			projectID := res.Primary.Attributes["scope_values.project"]
			query.ScopeValues = &map[string]string{"project": projectID}
			result, err = clients.FeatureManagementClient.QueryFeatureStates(context.Background(),
				featuremanagementapi.QueryFeatureStatesArgs{Query: query})
			url = fmt.Sprintf("%s/_apis/FeatureManagement/FeatureStatesQuery?api-version=7.1-preview.1", orgURL)
		}
		if err != nil {
			return fmt.Errorf("direct feature states query failed: %v", err)
		}
		if result == nil || result.FeatureStates == nil {
			return fmt.Errorf("direct feature states query returned no states")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feature-states", url, result)

		for _, id := range featureStatesAccFeatureIDs {
			want, ok := (*result.FeatureStates)[id]
			if !ok {
				return fmt.Errorf("API returned no state for %q", id)
			}
			prefix := "feature_states." + id + "."
			expect := map[string]string{
				"feature_id":          id,
				"state":               "",
				"overridden":          fmt.Sprintf("%t", want.Overridden != nil && *want.Overridden),
				"reason":              converter.ToString(want.Reason, ""),
				"scope_setting_scope": "",
				"scope_user_scoped":   fmt.Sprintf("%t", want.Scope != nil && want.Scope.UserScoped != nil && *want.Scope.UserScoped),
			}
			if want.State != nil {
				expect["state"] = string(*want.State)
			}
			if want.Scope != nil && want.Scope.SettingScope != nil {
				expect["scope_setting_scope"] = *want.Scope.SettingScope
			}
			if expect["state"] == "" {
				return fmt.Errorf("API returned an empty state for %q", id)
			}
			for attr, w := range expect {
				if got := res.Primary.Attributes[prefix+attr]; got != w {
					return fmt.Errorf("%s%s: got %q, API says %q", prefix, attr, got, w)
				}
			}
		}
		return nil
	}
}
