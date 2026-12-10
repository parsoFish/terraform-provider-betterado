//go:build (all || data_feature) && !exclude_data_feature

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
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
	// A definition served by the organization host with project and organization scopes.
	featureDefinitionAgileID = "ms.vss-work.agile"
	// A definition with an override rule.
	featureDefinitionOverrideID = "ms.vss-admin-web.organization-admin-project-scope-users-group"
	// A definition with a state-changed listener.
	featureDefinitionListenerID = "ms.vss-build.pipelines"
	// The only definition that carries a service instance type.
	featureDefinitionInstanceID = "ms.azure-artifacts.nuget-vulnerability-preview-feature-internal"
	// A definition the vsaex host serves and the organization host answers 404 for.
	featureDefinitionVsaexID = "ms.vss-aex-acquisition.core-combined-form-feature"
)

// TestAccFeatureDefinitionDataSource_basic reads a definition from the organization
// host and compares every attribute with the API.
func TestAccFeatureDefinitionDataSource_basic(t *testing.T) {
	const node = "data.betterado_feature.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureDefinition(featureDefinitionAgileID, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", featureDefinitionAgileID),
					resource.TestCheckResourceAttr(node, "feature_id", featureDefinitionAgileID),
					resource.TestCheckResourceAttrSet(node, "name"),
					resource.TestCheckResourceAttrSet(node, "description"),
					resource.TestCheckResourceAttr(node, "default_state", "true"),
					resource.TestCheckResourceAttr(node, "include_as_claim", "true"),
					resource.TestCheckResourceAttrSet(node, "order"),
					resource.TestCheckResourceAttr(node, "tags.#", "1"),
					resource.TestCheckResourceAttr(node, "tags.0", "product"),
					resource.TestCheckResourceAttr(node, "scopes.#", "2"),
					resource.TestCheckResourceAttrSet(node, "feature_properties.defaultRoute"),
					checkFeatureDefinitionScope(node, "project", "false"),
					checkFeatureDefinitionScopeOrganization(node),
					checkFeatureDefinitionMatchesAPI(node, featureDefinitionAgileID, ""),
				),
			},
			{
				Config:             hclFeatureDefinition(featureDefinitionAgileID, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeatureDefinitionDataSource_handlers reads definitions that carry override
// rules, default value rules, listeners and a service instance type.
func TestAccFeatureDefinitionDataSource_handlers(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureDefinition(featureDefinitionOverrideID, "") + hclFeatureDefinitionNamed("listener", featureDefinitionListenerID, "") +
					hclFeatureDefinitionNamed("instance", featureDefinitionInstanceID, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_feature.test", "override_rules.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_feature.test", "override_rules.0.name", "FeatureFlag"),
					resource.TestCheckResourceAttr("data.betterado_feature.test", "override_rules.0.properties.inverse", "true"),
					resource.TestCheckResourceAttr("data.betterado_feature.test", "override_rules.0.properties.when", `"disabled"`),
					resource.TestCheckResourceAttrSet("data.betterado_feature.test", "override_rules.0.properties.featureFlagName"),
					resource.TestCheckResourceAttr("data.betterado_feature.test", "default_value_rules.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_feature.test", "default_value_rules.0.name", "FeatureFlag"),
					resource.TestCheckResourceAttr("data.betterado_feature.listener", "feature_state_changed_listeners.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_feature.listener", "feature_state_changed_listeners.0.name", "BuildFeatureStateChangedListener"),
					resource.TestCheckResourceAttr("data.betterado_feature.listener", "feature_state_changed_listeners.0.properties.%", "0"),
					resource.TestCheckResourceAttr("data.betterado_feature.instance", "service_instance_type", "00000030-0000-8888-8000-000000000000"),
					checkFeatureDefinitionMatchesAPI("data.betterado_feature.test", featureDefinitionOverrideID, ""),
					checkFeatureDefinitionMatchesAPI("data.betterado_feature.listener", featureDefinitionListenerID, ""),
					checkFeatureDefinitionMatchesAPI("data.betterado_feature.instance", featureDefinitionInstanceID, ""),
				),
			},
			{
				Config: hclFeatureDefinition(featureDefinitionOverrideID, "") + hclFeatureDefinitionNamed("listener", featureDefinitionListenerID, "") +
					hclFeatureDefinitionNamed("instance", featureDefinitionInstanceID, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeatureDefinitionDataSource_serviceHost reads a definition only the vsaex
// host serves, and shows the organization host does not know it.
func TestAccFeatureDefinitionDataSource_serviceHost(t *testing.T) {
	const node = "data.betterado_feature.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureDefinition(featureDefinitionVsaexID, "vsaex"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_host", "vsaex"),
					resource.TestCheckResourceAttr(node, "id", featureDefinitionVsaexID),
					resource.TestCheckResourceAttrSet(node, "name"),
					resource.TestCheckResourceAttr(node, "default_value_rules.#", "1"),
					resource.TestCheckResourceAttr(node, "default_value_rules.0.name", "ABTest"),
					resource.TestCheckResourceAttr(node, "default_value_rules.0.properties.groupBy", `"user"`),
					resource.TestCheckResourceAttrSet(node, "default_value_rules.0.properties.percentEnabled"),
					checkFeatureDefinitionMatchesAPI(node, featureDefinitionVsaexID, "vsaex"),
				),
			},
			{
				Config:             hclFeatureDefinition(featureDefinitionVsaexID, "vsaex"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeatureDefinitionDataSource_wrongServiceHost shows the organization host
// answers 404 for a definition only the vsaex host serves.
func TestAccFeatureDefinitionDataSource_wrongServiceHost(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclFeatureDefinition(featureDefinitionVsaexID, "dev"),
				ExpectError: regexp.MustCompile(`(?s)Feature not found.*` + regexp.QuoteMeta(featureDefinitionVsaexID)),
			},
		},
	})
}

// TestAccFeatureDefinitionDataSource_invalidServiceHost shows an unknown service
// host is rejected before any request is made.
func TestAccFeatureDefinitionDataSource_invalidServiceHost(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclFeatureDefinition(featureDefinitionAgileID, "bogus"),
				ExpectError: regexp.MustCompile(`service_host value must be one of`),
			},
		},
	})
}

// TestAccFeatureDefinitionDataSource_notFound shows an unknown feature id is an
// error, not an empty result.
func TestAccFeatureDefinitionDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclFeatureDefinition("ms.vss-nonexistent.no-such-feature", ""),
				ExpectError: regexp.MustCompile(`(?s)Feature not found.*no-such-feature`),
			},
		},
	})
}

func hclFeatureDefinition(featureID, serviceHost string) string {
	return hclFeatureDefinitionNamed("test", featureID, serviceHost)
}

func hclFeatureDefinitionNamed(name, featureID, serviceHost string) string {
	host := ""
	if serviceHost != "" {
		host = fmt.Sprintf("\n  service_host = %q", serviceHost)
	}
	return fmt.Sprintf(`
data "betterado_feature" %[1]q {
  feature_id = %[2]q%[3]s
}
`, name, featureID, host)
}

// featureDefinitionAPIClient returns the feature management client of the service
// host a data source was configured with.
func featureDefinitionAPIClient(serviceHost string) (featuremanagementapi.Client, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the ADO client: %w", err)
	}
	if serviceHost == "" || serviceHost == "dev" {
		return clients.FeatureManagementClient, nil
	}
	return clients.FeatureManagementHostClient(context.Background(), serviceHost)
}

// checkFeatureDefinitionMatchesAPI compares the data source with a direct GET of the
// definition and captures that response as live evidence.
func checkFeatureDefinitionMatchesAPI(tfNode, featureID, serviceHost string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		attrs := res.Primary.Attributes

		fm, err := featureDefinitionAPIClient(serviceHost)
		if err != nil {
			return err
		}
		_, err = getDirectClient()
		if err != nil {
			return err
		}
		feature, err := fm.GetFeature(context.Background(), featuremanagementapi.GetFeatureArgs{FeatureId: converter.String(featureID)})
		if err != nil {
			return fmt.Errorf("GetFeature(%s): %w", featureID, err)
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-feature",
			fmt.Sprintf("%s/_apis/FeatureManagement/Features/%s?api-version=7.1-preview.1", orgURL, featureID), feature)

		if want := featureDefinitionDeref(feature.Name); attrs["name"] != want {
			return fmt.Errorf("name: state %q, API %q", attrs["name"], want)
		}
		if want := featureDefinitionDeref(feature.Description); attrs["description"] != want {
			return fmt.Errorf("description: state %q, API %q", attrs["description"], want)
		}
		if want := strconv.FormatBool(feature.DefaultState != nil && *feature.DefaultState); attrs["default_state"] != want {
			return fmt.Errorf("default_state: state %q, API %q", attrs["default_state"], want)
		}
		if want := strconv.FormatBool(feature.IncludeAsClaim != nil && *feature.IncludeAsClaim); attrs["include_as_claim"] != want {
			return fmt.Errorf("include_as_claim: state %q, API %q", attrs["include_as_claim"], want)
		}
		if feature.Order != nil && attrs["order"] != strconv.Itoa(*feature.Order) {
			return fmt.Errorf("order: state %q, API %d", attrs["order"], *feature.Order)
		}
		counts := map[string]int{"scopes.#": 0, "tags.#": 0, "default_value_rules.#": 0, "override_rules.#": 0, "feature_state_changed_listeners.#": 0, "feature_properties.%": 0}
		if feature.Scopes != nil {
			counts["scopes.#"] = len(*feature.Scopes)
		}
		if feature.Tags != nil {
			counts["tags.#"] = len(*feature.Tags)
		}
		if feature.DefaultValueRules != nil {
			counts["default_value_rules.#"] = len(*feature.DefaultValueRules)
		}
		if feature.OverrideRules != nil {
			counts["override_rules.#"] = len(*feature.OverrideRules)
		}
		if feature.FeatureStateChangedListeners != nil {
			counts["feature_state_changed_listeners.#"] = len(*feature.FeatureStateChangedListeners)
		}
		if feature.FeatureProperties != nil {
			counts["feature_properties.%"] = len(*feature.FeatureProperties)
		}
		for key, want := range counts {
			if attrs[key] != strconv.Itoa(want) {
				return fmt.Errorf("%s: state %q, API %d", key, attrs[key], want)
			}
		}
		return nil
	}
}

func featureDefinitionDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// checkFeatureDefinitionScope asserts one scope entry with the given setting scope
// and user_scoped flag exists, whatever its position.
func checkFeatureDefinitionScope(tfNode, settingScope, userScoped string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		for i := 0; ; i++ {
			scope, ok := attrs[fmt.Sprintf("scopes.%d.user_scoped", i)]
			if !ok {
				return fmt.Errorf("no scope %q (user_scoped=%s) in %s", settingScope, userScoped, tfNode)
			}
			if attrs[fmt.Sprintf("scopes.%d.setting_scope", i)] == settingScope && scope == userScoped {
				return nil
			}
		}
	}
}

// checkFeatureDefinitionScopeOrganization asserts a scope with a null setting scope
// (the organization) exists.
func checkFeatureDefinitionScopeOrganization(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		for i := 0; ; i++ {
			if _, ok := attrs[fmt.Sprintf("scopes.%d.user_scoped", i)]; !ok {
				return fmt.Errorf("no organization scope (null setting_scope) in %s", tfNode)
			}
			if _, set := attrs[fmt.Sprintf("scopes.%d.setting_scope", i)]; !set {
				return nil
			}
		}
	}
}
