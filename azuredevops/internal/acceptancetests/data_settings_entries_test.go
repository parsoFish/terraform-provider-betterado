//go:build (all || data_settings_entries) && !exclude_data_settings_entries

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adosettings "github.com/microsoft/azure-devops-go-api/azuredevops/v7/settings"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const settingsEntriesEvidenceLabel = "acceptance-data-settings-entries"

// TestAccDataSettingsEntries_host reads the organisation-wide settings entries
// (the "host" user scope; never the signed-in user's own "me" scope) and compares
// them with what the API returns.
func TestAccDataSettingsEntries_host(t *testing.T) {
	node := "data.betterado_settings_entries.host"
	config := `data "betterado_settings_entries" "host" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", "host///"),
					resource.TestCheckResourceAttrSet(node, "entries.%"),
					checkSettingsEntriesMatchTheAPI(node, "", "", ""),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccDataSettingsEntries_projectScope reads the entries of the shared
// fixture project, once whole and once under a key prefix, and compares both
// with what the API returns.
func TestAccDataSettingsEntries_projectScope(t *testing.T) {
	whole := "data.betterado_settings_entries.whole"
	prefixed := "data.betterado_settings_entries.prefixed"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_settings_entries" "whole" {
  scope_name  = "project"
  scope_value = data.betterado_project.project.id
}

data "betterado_settings_entries" "prefixed" {
  scope_name  = "project"
  scope_value = data.betterado_project.project.id
  key         = "Pipelines"
}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(whole, "id"),
					resource.TestCheckResourceAttrPair(whole, "scope_value", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(whole, "entries.%"),
					resource.TestCheckResourceAttr(prefixed, "key", "Pipelines"),
					checkSettingsEntriesMatchTheAPI(whole, "project", "data.betterado_project.project", ""),
					checkSettingsEntriesMatchTheAPI(prefixed, "project", "data.betterado_project.project", "Pipelines"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// checkSettingsEntriesMatchTheAPI compares the entries in state with a direct
// read of the same scope and key prefix; scopeProjectNode names the project data
// source whose id is the scope value (empty for the organisation scope).
func checkSettingsEntriesMatchTheAPI(node, scopeName, scopeProjectNode, key string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}

		var (
			found *map[string]interface{}
			url   = os.Getenv("AZDO_ORG_SERVICE_URL") + "/_apis/settings/entries/host"
		)
		if scopeName == "" {
			found, err = clients.SettingsClient.GetEntries(context.Background(), adosettings.GetEntriesArgs{
				UserScope: converter.String("host"), Key: converter.String(key),
			})
		} else {
			project, ok := s.RootModule().Resources[scopeProjectNode]
			if !ok {
				return fmt.Errorf("%s not found in state", scopeProjectNode)
			}
			scopeValue := project.Primary.ID
			url = os.Getenv("AZDO_ORG_SERVICE_URL") + "/_apis/settings/" + scopeName + "/" + scopeValue + "/entries/host"
			found, err = clients.SettingsClient.GetEntriesForScope(context.Background(), adosettings.GetEntriesForScopeArgs{
				UserScope: converter.String("host"), ScopeName: converter.String(scopeName), ScopeValue: converter.String(scopeValue), Key: converter.String(key),
			})
		}
		if err != nil {
			return fmt.Errorf("reading the settings entries: %w", err)
		}
		if found == nil {
			return fmt.Errorf("the settings read answered nothing")
		}
		if key != "" {
			url += "/" + key
		}
		_ = testutils.CaptureLiveEvidence(settingsEntriesEvidenceLabel, url+"?api-version=7.1-preview.1", found)

		attrs := res.Primary.Attributes
		if got := attrs["entries.%"]; got != strconv.Itoa(len(*found)) {
			return fmt.Errorf("%s lists %s entries, the API returns %d", node, got, len(*found))
		}
		for entryKey, value := range *found {
			text, err := json.Marshal(value)
			if err != nil {
				return fmt.Errorf("encoding entry %s: %w", entryKey, err)
			}
			if got := attrs["entries."+entryKey]; got != string(text) {
				return fmt.Errorf("%s entry %q is %q, the API returns %q", node, entryKey, got, text)
			}
		}
		return nil
	}
}
