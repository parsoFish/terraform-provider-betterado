//go:build (all || resource_settings_entry) && !exclude_resource_settings_entry

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adosettings "github.com/microsoft/azure-devops-go-api/azuredevops/v7/settings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The settings store holds entries the service and other tools own. These tests
// write only keys of their own, under a root named after the generated test
// name, and remove exactly those.

func settingsEntryAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

func settingsEntryAccKey(name string) string { return "BetteradoAcc/" + name + "/Setting" }

// settingsEntryAccRead reads the entry at key straight from the service; scopeName
// and scopeValue are empty for the organisation-wide scope.
func settingsEntryAccRead(clients *client.AggregatedClient, scopeName, scopeValue, key string) (interface{}, bool, error) {
	idx := strings.LastIndex(key, "/")
	parent, leaf := key[:idx], key[idx+1:]
	var (
		entries *map[string]interface{}
		err     error
	)
	if scopeName == "" {
		entries, err = clients.SettingsClient.GetEntries(context.Background(), adosettings.GetEntriesArgs{
			UserScope: converter.String("host"), Key: converter.String(parent),
		})
	} else {
		entries, err = clients.SettingsClient.GetEntriesForScope(context.Background(), adosettings.GetEntriesForScopeArgs{
			UserScope: converter.String("host"), ScopeName: converter.String(scopeName), ScopeValue: converter.String(scopeValue), Key: converter.String(parent),
		})
	}
	if err != nil {
		return nil, false, err
	}
	if entries == nil {
		return nil, false, nil
	}
	value, ok := (*entries)[leaf]
	return value, ok && value != nil, nil
}

// settingsEntryAccCheckLive asserts the service holds want (decoded JSON) at the entry of tfNode.
func settingsEntryAccCheckLive(tfNode string, want interface{}) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := settingsEntryAccClient()
		if err != nil {
			return err
		}
		key := rs.Primary.Attributes["key"]
		scopeName, scopeValue := rs.Primary.Attributes["scope_name"], rs.Primary.Attributes["scope_value"]
		// The service can still answer with the previous value for a moment after a write.
		return testutils.EventuallyGone(func() error {
			got, found, err := settingsEntryAccRead(clients, scopeName, scopeValue, key)
			if err != nil {
				return fmt.Errorf("reading settings entry %s: %w", key, err)
			}
			if !found {
				return fmt.Errorf("settings entry %s not found in the service", key)
			}
			if !reflect.DeepEqual(got, want) {
				return fmt.Errorf("settings entry %s holds %#v, want %#v", key, got, want)
			}
			return nil
		})
	}
}

func settingsEntryAccEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		clients, err := settingsEntryAccClient()
		if err != nil {
			return nil
		}
		key := rs.Primary.Attributes["key"]
		got, found, err := settingsEntryAccRead(clients, rs.Primary.Attributes["scope_name"], rs.Primary.Attributes["scope_value"], key)
		if err != nil || !found {
			return nil
		}
		parent := key[:strings.LastIndex(key, "/")]
		url := fmt.Sprintf("%s/_apis/settings/entries/host/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), parent)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-settings-entry", url, got)
		return nil
	}
}

func settingsEntryAccCheckDestroy(s *terraform.State) error {
	clients, err := settingsEntryAccClient()
	if err != nil {
		return fmt.Errorf("settingsEntryAccCheckDestroy: building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_settings_entry" {
			continue
		}
		key := rs.Primary.Attributes["key"]
		scopeName, scopeValue := rs.Primary.Attributes["scope_name"], rs.Primary.Attributes["scope_value"]
		if err := testutils.EventuallyGone(func() error {
			_, found, err := settingsEntryAccRead(clients, scopeName, scopeValue, key)
			if err != nil {
				return nil // the scope itself is gone
			}
			if found {
				return fmt.Errorf("settings entry %s still exists", key)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// TestAccSettingsEntry_host manages an organisation-wide entry of its own: an
// object value, an update, an import and a destroy that removes exactly it.
func TestAccSettingsEntry_host(t *testing.T) {
	name := testutils.GenerateResourceName()
	key := settingsEntryAccKey(name)
	tf := "betterado_settings_entry.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             settingsEntryAccCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclSettingsEntryHost(key, `jsonencode({ enabled = true, level = 3, tags = ["a", "b"] })`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "key", key),
					resource.TestCheckResourceAttr(tf, "value", `{"enabled":true,"level":3,"tags":["a","b"]}`),
					resource.TestCheckResourceAttr(tf, "user_scope", "host"),
					resource.TestCheckNoResourceAttr(tf, "scope_name"),
					resource.TestCheckResourceAttr(tf, "id", "host///"+key),
					settingsEntryAccCheckLive(tf, map[string]interface{}{"enabled": true, "level": float64(3), "tags": []interface{}{"a", "b"}}),
					settingsEntryAccEvidence(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclSettingsEntryHost(key, `jsonencode({ enabled = true, level = 3, tags = ["a", "b"] })`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: a different type of value at the same key.
			{
				Config: hclSettingsEntryHost(key, `jsonencode({ enabled = false, level = 4, nested = { depth = 2 } })`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "value", `{"enabled":false,"level":4,"nested":{"depth":2}}`),
					settingsEntryAccCheckLive(tf, map[string]interface{}{"enabled": false, "level": float64(4), "nested": map[string]interface{}{"depth": float64(2)}}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config:             hclSettingsEntryHost(key, `jsonencode({ enabled = false, level = 4, nested = { depth = 2 } })`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<user_scope>/<scope_name>/<scope_value>/<key>".
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccSettingsEntry_project manages an entry in the named scope of the shared
// fixture project, with a scalar value, and replaces it when the key changes.
func TestAccSettingsEntry_project(t *testing.T) {
	name := testutils.GenerateResourceName()
	other := testutils.GenerateResourceName()
	key := settingsEntryAccKey(name)
	otherKey := settingsEntryAccKey(other)
	tf := "betterado_settings_entry.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             settingsEntryAccCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclSettingsEntryProject(key, `jsonencode("enabled")`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "key", key),
					resource.TestCheckResourceAttr(tf, "value", `"enabled"`),
					resource.TestCheckResourceAttr(tf, "scope_name", "project"),
					resource.TestCheckResourceAttrPair(tf, "scope_value", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttr(tf, "user_scope", "host"),
					settingsEntryAccCheckLive(tf, "enabled"),
					settingsEntryAccEvidence(tf),
				),
			},
			{
				Config:             hclSettingsEntryProject(key, `jsonencode("enabled")`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclSettingsEntryProject(key, `jsonencode(42)`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "value", `42`),
					settingsEntryAccCheckLive(tf, float64(42)),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// A new key replaces the entry: the old one is removed, the new one written.
			{
				Config: hclSettingsEntryProject(otherKey, `jsonencode(true)`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "key", otherKey),
					settingsEntryAccCheckLive(tf, true),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionDestroyBeforeCreate)},
				},
			},
		},
	})
}

// TestAccSettingsEntry_validation checks what the schema refuses before anything is written.
func TestAccSettingsEntry_validation(t *testing.T) {
	key := settingsEntryAccKey(testutils.GenerateResourceName())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclSettingsEntryHost(key, `"not json"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`not valid JSON`),
			},
			{
				Config:      hclSettingsEntryHost(key, `"null"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)must\s+not\s+be\s+null`),
			},
			{
				Config:      hclSettingsEntryHost(key+"//Extra", `"1"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)none\s+empty`),
			},
			{
				Config:      hclSettingsEntryHost("Pipelines/General/Settings", `"{}"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)owned\s+by\s+betterado_project_pipeline_settings`),
			},
			{
				Config:      hclSettingsEntryUserScope(key, "me"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      hclSettingsEntryScopeNameOnly(key),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`scope_value`),
			},
		},
	})
}

func hclSettingsEntryHost(key, value string) string {
	return fmt.Sprintf(`
resource "betterado_settings_entry" "test" {
  key   = %[1]q
  value = %[2]s
}
`, key, value)
}

func hclSettingsEntryProject(key, value string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_settings_entry" "test" {
  key         = %[1]q
  value       = %[2]s
  scope_name  = "project"
  scope_value = data.betterado_project.fixture.id
}
`, key, value, SharedFixtureProjectName)
}

func hclSettingsEntryUserScope(key, scope string) string {
	return fmt.Sprintf(`
resource "betterado_settings_entry" "test" {
  key        = %[1]q
  value      = jsonencode(true)
  user_scope = %[2]q
}
`, key, scope)
}

func hclSettingsEntryScopeNameOnly(key string) string {
	return fmt.Sprintf(`
resource "betterado_settings_entry" "test" {
  key        = %[1]q
  value      = jsonencode(true)
  scope_name = "project"
}
`, key)
}
