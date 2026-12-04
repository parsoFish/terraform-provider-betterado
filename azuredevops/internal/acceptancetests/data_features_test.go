//go:build (all || data_features) && !exclude_data_features

package acceptancetests

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	featuresListNode = "data.betterado_features.test"
	// A feature the organization host defines with project and organization scopes.
	featuresListAgileID = "ms.vss-work.agile"
	// The contribution the managed features target.
	featuresListTargetContribution = "ms.vss-web.managed-features"
)

func hclFeaturesList(target string) string {
	if target == "" {
		return `data "betterado_features" "test" {}`
	}
	return fmt.Sprintf(`
data "betterado_features" "test" {
  target_contribution_id = %q
}
`, target)
}

// featuresListAPI reads the feature definitions straight from the API.
func featuresListAPI(target string) ([]featuremanagementapi.ContributedFeature, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	args := featuremanagementapi.GetFeaturesArgs{}
	if target != "" {
		args.TargetContributionId = converter.String(target)
	}
	features, err := clients.FeatureManagementClient.GetFeatures(clients.Ctx, args)
	if err != nil {
		return nil, fmt.Errorf("GetFeatures(%q): %w", target, err)
	}
	if features == nil {
		return nil, nil
	}
	return *features, nil
}

// featuresListStateIDs returns the feature ids in the state, in state order.
func featuresListStateIDs(attrs map[string]string) []string {
	count, _ := strconv.Atoi(attrs["features.#"])
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		ids = append(ids, attrs[fmt.Sprintf("features.%d.feature_id", i)])
	}
	return ids
}

// checkFeaturesListMatchesAPI compares the listed features with the API: the
// same ids in id order, and every flat attribute of each element.
func checkFeaturesListMatchesAPI(target string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[strings.TrimPrefix(featuresListNode, "data.")]
		if !ok {
			return fmt.Errorf("data source %s not found in state", featuresListNode)
		}
		attrs := res.Primary.Attributes

		api, err := featuresListAPI(target)
		if err != nil {
			return err
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-features",
			fmt.Sprintf("%s/_apis/FeatureManagement/Features?api-version=7.1-preview.1", orgURL), api)

		sort.SliceStable(api, func(i, j int) bool { return *api[i].Id < *api[j].Id })
		if got := attrs["features.#"]; got != strconv.Itoa(len(api)) {
			return fmt.Errorf("features.#: state %s, API %d", got, len(api))
		}
		if len(api) == 0 {
			return fmt.Errorf("the API listed no features for target %q: the test proves nothing", target)
		}
		for i, want := range api {
			prefix := fmt.Sprintf("features.%d.", i)
			if got := attrs[prefix+"feature_id"]; got != *want.Id {
				return fmt.Errorf("%sfeature_id: state %q, API %q", prefix, got, *want.Id)
			}
			if want.Name != nil && attrs[prefix+"name"] != *want.Name {
				return fmt.Errorf("%sname: state %q, API %q", prefix, attrs[prefix+"name"], *want.Name)
			}
			if want.Description != nil && attrs[prefix+"description"] != *want.Description {
				return fmt.Errorf("%sdescription: state %q, API %q", prefix, attrs[prefix+"description"], *want.Description)
			}
			if w := strconv.FormatBool(want.DefaultState != nil && *want.DefaultState); attrs[prefix+"default_state"] != w {
				return fmt.Errorf("%sdefault_state: state %q, API %q", prefix, attrs[prefix+"default_state"], w)
			}
			if w := strconv.FormatBool(want.IncludeAsClaim != nil && *want.IncludeAsClaim); attrs[prefix+"include_as_claim"] != w {
				return fmt.Errorf("%sinclude_as_claim: state %q, API %q", prefix, attrs[prefix+"include_as_claim"], w)
			}
			if want.Order != nil && attrs[prefix+"order"] != strconv.Itoa(*want.Order) {
				return fmt.Errorf("%sorder: state %q, API %d", prefix, attrs[prefix+"order"], *want.Order)
			}
			counts := map[string]int{"scopes.#": 0, "tags.#": 0, "default_value_rules.#": 0, "override_rules.#": 0, "feature_state_changed_listeners.#": 0, "feature_properties.%": 0}
			if want.Scopes != nil {
				counts["scopes.#"] = len(*want.Scopes)
			}
			if want.Tags != nil {
				counts["tags.#"] = len(*want.Tags)
			}
			if want.DefaultValueRules != nil {
				counts["default_value_rules.#"] = len(*want.DefaultValueRules)
			}
			if want.OverrideRules != nil {
				counts["override_rules.#"] = len(*want.OverrideRules)
			}
			if want.FeatureStateChangedListeners != nil {
				counts["feature_state_changed_listeners.#"] = len(*want.FeatureStateChangedListeners)
			}
			if want.FeatureProperties != nil {
				counts["feature_properties.%"] = len(*want.FeatureProperties)
			}
			for key, n := range counts {
				if attrs[prefix+key] != strconv.Itoa(n) {
					return fmt.Errorf("%s%s: state %q, API %d", prefix, key, attrs[prefix+key], n)
				}
			}
		}
		return nil
	}
}

// checkFeaturesListHasFeature asserts that one definition is listed, found by id.
func checkFeaturesListHasFeature(featureID string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[strings.TrimPrefix(featuresListNode, "data.")]
		if !ok {
			return fmt.Errorf("data source %s not found in state", featuresListNode)
		}
		attrs := res.Primary.Attributes
		for i, id := range featuresListStateIDs(attrs) {
			if id != featureID {
				continue
			}
			for key, value := range want {
				if got := attrs[fmt.Sprintf("features.%d.%s", i, key)]; got != value {
					return fmt.Errorf("%s: %s is %q, want %q", featureID, key, got, value)
				}
			}
			return nil
		}
		return fmt.Errorf("feature %s is not listed", featureID)
	}
}

// TestAccFeaturesDataSource_basic lists every feature definition and compares it with the API.
func TestAccFeaturesDataSource_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeaturesList(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featuresListNode, "id", "all"),
					resource.TestCheckNoResourceAttr(featuresListNode, "target_contribution_id"),
					checkFeaturesListHasFeature(featuresListAgileID, map[string]string{
						"default_state":    "true",
						"include_as_claim": "true",
						"tags.#":           "1",
						"tags.0":           "product",
						"scopes.#":         "2",
					}),
					checkFeaturesListMatchesAPI(""),
				),
			},
			{
				Config:             hclFeaturesList(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeaturesDataSource_targetContribution lists only the features that
// target one contribution, a strict subset of all definitions.
func TestAccFeaturesDataSource_targetContribution(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeaturesList(featuresListTargetContribution),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featuresListNode, "id", featuresListTargetContribution),
					resource.TestCheckResourceAttr(featuresListNode, "target_contribution_id", featuresListTargetContribution),
					checkFeaturesListMatchesAPI(featuresListTargetContribution),
					checkFeaturesListSubsetOfAll(),
				),
			},
			{
				Config:             hclFeaturesList(featuresListTargetContribution),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkFeaturesListSubsetOfAll asserts the filtered list is smaller than the unfiltered one.
func checkFeaturesListSubsetOfAll() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res := s.RootModule().Resources[strings.TrimPrefix(featuresListNode, "data.")]
		if res == nil {
			return fmt.Errorf("data source %s not found in state", featuresListNode)
		}
		all, err := featuresListAPI("")
		if err != nil {
			return err
		}
		filtered, _ := strconv.Atoi(res.Primary.Attributes["features.#"])
		if filtered == 0 || filtered >= len(all) {
			return fmt.Errorf("the filter should narrow %d features to a non-empty subset, got %d", len(all), filtered)
		}
		return nil
	}
}
