//go:build (all || resource_feature_flag) && !exclude_resource_feature_flag

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// featureFlagTestFeatureID is a project-scoped feature of the shared fixture project.
	featureFlagTestFeatureID = "ms.vss-work.agile"
	// featureFlagOrgTestFeatureID is an organization-wide, cosmetic feature (an
	// extra theme in the theme picker) that is "undefined" unless someone set it.
	featureFlagOrgTestFeatureID = "ms.vss-web.additional-preview-themes-feature"
	featureFlagTFNode           = "betterado_feature_flag.test"
)

// TestAccFeatureFlag_basic exercises betterado_feature_flag at project scope:
//   - Step 1: enable ms.vss-work.agile on betterado-standing-demo with a change reason, read back
//   - Step 2: idempotency re-plan
//   - Step 3: disable it and change the reason, read back
//   - Step 4: idempotency re-plan
//   - Step 5: import by "<feature_id>/<scope_name>/<scope_value>"
//
// CheckDestroy reads the feature state back through the API and verifies destroy put back the
// state the feature had before the resource adopted it.
func TestAccFeatureFlag_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	prior := featureFlagAccProjectPrior(t, featureFlagTestFeatureID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeatureFlagDestroyed(prior),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureFlagBasic("enabled", "acceptance enable", "acc-on"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureFlagTFNode, "state", "enabled"),
					resource.TestCheckResourceAttr(featureFlagTFNode, "feature_id", featureFlagTestFeatureID),
					resource.TestCheckResourceAttr(featureFlagTFNode, "scope_name", "project"),
					resource.TestCheckResourceAttrSet(featureFlagTFNode, "scope_value"),
					resource.TestCheckResourceAttr(featureFlagTFNode, "change_reason", "acceptance enable"),
					resource.TestCheckResourceAttr(featureFlagTFNode, "change_reason_code", "acc-on"),
					resource.TestCheckResourceAttrSet(featureFlagTFNode, "overridden"),
					checkFeatureFlagIDAndReadBack(featureFlagTFNode, "enabled"),
					captureFeatureFlagEvidence(featureFlagTFNode),
				),
			},
			{
				Config:             hclFeatureFlagBasic("enabled", "acceptance enable", "acc-on"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeatureFlagBasic("disabled", "acceptance disable", "acc-off"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureFlagTFNode, "state", "disabled"),
					resource.TestCheckResourceAttr(featureFlagTFNode, "change_reason", "acceptance disable"),
					resource.TestCheckResourceAttr(featureFlagTFNode, "change_reason_code", "acc-off"),
					checkFeatureFlagIDAndReadBack(featureFlagTFNode, "disabled"),
				),
			},
			{
				Config:             hclFeatureFlagBasic("disabled", "acceptance disable", "acc-off"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      featureFlagTFNode,
				ImportState:       true,
				ImportStateVerify: true,
				// The change reason is a write-only query argument: the API never returns it.
				ImportStateVerifyIgnore: []string{"change_reason", "change_reason_code"},
			},
		},
	})
}

// TestAccFeatureFlag_organizationScope manages a feature at the organization
// (host) scope, with scope_name and scope_value omitted. The organization-wide
// state is recorded before the test and put back by destroy, which the check reads back through
// the API (a safety net also restores it when the test ends).
func TestAccFeatureFlag_organizationScope(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	prior := featureFlagAccOrganizationPrior(t, featureFlagOrgTestFeatureID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeatureFlagOrganizationDestroyed(prior),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureFlagOrganization("enabled"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureFlagTFNode, "state", "enabled"),
					resource.TestCheckResourceAttr(featureFlagTFNode, "feature_id", featureFlagOrgTestFeatureID),
					resource.TestCheckNoResourceAttr(featureFlagTFNode, "scope_name"),
					resource.TestCheckNoResourceAttr(featureFlagTFNode, "scope_value"),
					resource.TestCheckResourceAttr(featureFlagTFNode, "id", featureFlagOrgTestFeatureID),
					checkFeatureFlagOrganizationReadBack(featureFlagTFNode, "enabled"),
					captureFeatureFlagOrganizationEvidence(),
				),
			},
			{
				Config:             hclFeatureFlagOrganization("enabled"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeatureFlagOrganization("disabled"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureFlagTFNode, "state", "disabled"),
					checkFeatureFlagOrganizationReadBack(featureFlagTFNode, "disabled"),
				),
			},
			{
				ResourceName:      featureFlagTFNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccFeatureFlag_invalidScope checks the plan-time scope validation. No
// request reaches the service.
func TestAccFeatureFlag_invalidScope(t *testing.T) {
	projectID := "00000000-0000-0000-0000-000000000001"
	config := func(scope string) string {
		return fmt.Sprintf(`
resource "betterado_feature_flag" "test" {
  feature_id = %q
  state      = "enabled"
%s
}
`, featureFlagTestFeatureID, scope)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config(fmt.Sprintf("scope_name = \"host\"\nscope_value = %q", projectID)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Value|Invalid scope_name`),
			},
			{
				Config:      config(`scope_name = "project"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing scope_value`),
			},
			{
				Config:      config(fmt.Sprintf("scope_value = %q", projectID)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing scope_name`),
			},
			{
				Config:      config("scope_name = \"project\"\nscope_value = \"not-a-project-id\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid scope_value`),
			},
		},
	})
}

func hclFeatureFlagBasic(state, reason, reasonCode string) string {
	return fmt.Sprintf(`
data "betterado_project" "demo" {
  name = %[2]q
}

resource "betterado_feature_flag" "test" {
  feature_id         = %[3]q
  scope_name         = "project"
  scope_value        = data.betterado_project.demo.id
  state              = %[1]q
  change_reason      = %[4]q
  change_reason_code = %[5]q
}
`, state, SharedFixtureProjectName, featureFlagTestFeatureID, reason, reasonCode)
}

func hclFeatureFlagOrganization(state string) string {
	return fmt.Sprintf(`
resource "betterado_feature_flag" "test" {
  feature_id = %[2]q
  state      = %[1]q
}
`, state, featureFlagOrgTestFeatureID)
}

// featureFlagOrganizationState reads the organization-wide state of the cosmetic test feature.
func featureFlagOrganizationState(t *testing.T) string {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building ADO client: %v", err)
	}
	state, err := clients.FeatureManagementClient.GetFeatureState(context.Background(), featuremanagementapi.GetFeatureStateArgs{
		FeatureId: converter.String(featureFlagOrgTestFeatureID),
		UserScope: converter.String("host"),
	})
	if err != nil {
		t.Fatalf("reading the organization-wide state of %s: %v", featureFlagOrgTestFeatureID, err)
	}
	if state == nil || state.State == nil {
		t.Fatalf("the service returned no state for %s", featureFlagOrgTestFeatureID)
	}
	return string(*state.State)
}

// checkFeatureFlagIDAndReadBack asserts the composite id and compares the
// state and reason in Terraform state with the service's own answer.
func checkFeatureFlagIDAndReadBack(tfNode, wantState string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not in state", tfNode)
		}
		attrs := res.Primary.Attributes
		wantID := strings.Join([]string{attrs["feature_id"], attrs["scope_name"], attrs["scope_value"]}, "/")
		if attrs["id"] != wantID {
			return fmt.Errorf("id = %q, want %q", attrs["id"], wantID)
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %v", err)
		}
		state, err := clients.FeatureManagementClient.GetFeatureStateForScope(context.Background(), featuremanagementapi.GetFeatureStateForScopeArgs{
			FeatureId:  converter.String(attrs["feature_id"]),
			UserScope:  converter.String("host"),
			ScopeName:  converter.String(attrs["scope_name"]),
			ScopeValue: converter.String(attrs["scope_value"]),
		})
		if err != nil {
			return fmt.Errorf("reading feature state back: %v", err)
		}
		return featureFlagCompareReadBack(attrs, state, wantState)
	}
}

func checkFeatureFlagOrganizationReadBack(tfNode, wantState string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %v", err)
		}
		state, err := clients.FeatureManagementClient.GetFeatureState(context.Background(), featuremanagementapi.GetFeatureStateArgs{
			FeatureId: converter.String(res.Primary.Attributes["feature_id"]),
			UserScope: converter.String("host"),
		})
		if err != nil {
			return fmt.Errorf("reading organization feature state back: %v", err)
		}
		return featureFlagCompareReadBack(res.Primary.Attributes, state, wantState)
	}
}

func featureFlagCompareReadBack(attrs map[string]string, state *featuremanagementapi.ContributedFeatureState, wantState string) error {
	if state == nil || state.State == nil {
		return fmt.Errorf("the service returned no state")
	}
	if got := string(*state.State); got != wantState || attrs["state"] != wantState {
		return fmt.Errorf("service state = %q, Terraform state = %q, want %q", got, attrs["state"], wantState)
	}
	wantReason := ""
	if state.Reason != nil {
		wantReason = *state.Reason
	}
	if attrs["reason"] != wantReason {
		return fmt.Errorf("reason in Terraform state = %q, service reports %q", attrs["reason"], wantReason)
	}
	return nil
}

// featureFlagAccProjectPrior reads the state a feature has at project scope on the shared fixture
// project before the test, and restores it when the test ends (a safety net: destroy must
// already have put it back).
func featureFlagAccProjectPrior(t *testing.T, featureID string) string {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building ADO client: %v", err)
	}
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: converter.String(SharedFixtureProjectName)})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("resolving the shared fixture project %s: %v", SharedFixtureProjectName, err)
	}
	projectID := project.Id.String()
	read := func() (string, error) {
		state, err := clients.FeatureManagementClient.GetFeatureStateForScope(context.Background(), featuremanagementapi.GetFeatureStateForScopeArgs{
			FeatureId:  converter.String(featureID),
			UserScope:  converter.String("host"),
			ScopeName:  converter.String("project"),
			ScopeValue: converter.String(projectID),
		})
		if err != nil {
			return "", err
		}
		if state == nil || state.State == nil {
			return "", fmt.Errorf("the service returned no state for %s", featureID)
		}
		return string(*state.State), nil
	}
	prior, err := read()
	if err != nil {
		t.Fatalf("reading the project-scope state of %s: %v", featureID, err)
	}
	t.Cleanup(func() {
		if now, err := read(); err == nil && now == prior {
			return
		}
		state := featuremanagementapi.ContributedFeatureEnabledValue(prior)
		_, err := clients.FeatureManagementClient.SetFeatureStateForScope(context.Background(), featuremanagementapi.SetFeatureStateForScopeArgs{
			Feature: &featuremanagementapi.ContributedFeatureState{
				FeatureId: converter.String(featureID),
				State:     &state,
				Scope:     &featuremanagementapi.ContributedFeatureSettingScope{SettingScope: converter.String("project"), UserScoped: converter.Bool(false)},
			},
			FeatureId:  converter.String(featureID),
			UserScope:  converter.String("host"),
			ScopeName:  converter.String("project"),
			ScopeValue: converter.String(projectID),
		})
		if err != nil {
			t.Errorf("restoring the project-scope state of %s to %q: %v", featureID, prior, err)
		}
	})
	return prior
}

// featureFlagAccOrganizationPrior is featureFlagAccProjectPrior for the organization-wide state.
func featureFlagAccOrganizationPrior(t *testing.T, featureID string) string {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building ADO client: %v", err)
	}
	prior := featureFlagOrganizationState(t)
	t.Cleanup(func() {
		if now := featureFlagOrganizationStateOrEmpty(clients, featureID); now == prior {
			return
		}
		state := featuremanagementapi.ContributedFeatureEnabledValue(prior)
		_, err := clients.FeatureManagementClient.SetFeatureState(context.Background(), featuremanagementapi.SetFeatureStateArgs{
			Feature: &featuremanagementapi.ContributedFeatureState{
				FeatureId: converter.String(featureID),
				State:     &state,
				Scope:     &featuremanagementapi.ContributedFeatureSettingScope{UserScoped: converter.Bool(false)},
			},
			FeatureId: converter.String(featureID),
			UserScope: converter.String("host"),
		})
		if err != nil {
			t.Errorf("restoring the organization-wide state of %s to %q: %v", featureID, prior, err)
		}
	})
	return prior
}

func featureFlagOrganizationStateOrEmpty(clients *client.AggregatedClient, featureID string) string {
	state, err := clients.FeatureManagementClient.GetFeatureState(context.Background(), featuremanagementapi.GetFeatureStateArgs{
		FeatureId: converter.String(featureID),
		UserScope: converter.String("host"),
	})
	if err != nil || state == nil || state.State == nil {
		return ""
	}
	return string(*state.State)
}

// checkFeatureFlagDestroyed verifies that after destroy the project-scope feature is back to the
// state it had before the resource adopted it. The service can serve the old state for a few
// seconds after the restore, so the check retries.
func checkFeatureFlagDestroyed(prior string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkFeatureFlagDestroyed: failed to build ADO client: %v", err)
		}

		for addr, res := range s.RootModule().Resources {
			if res.Type != "betterado_feature_flag" || strings.HasPrefix(addr, "data.") {
				continue
			}
			attrs := res.Primary.Attributes
			err := testutils.EventuallyGone(func() error {
				state, err := clients.FeatureManagementClient.GetFeatureStateForScope(context.Background(), featuremanagementapi.GetFeatureStateForScopeArgs{
					FeatureId:  converter.String(attrs["feature_id"]),
					UserScope:  converter.String("host"),
					ScopeName:  converter.String(attrs["scope_name"]),
					ScopeValue: converter.String(attrs["scope_value"]),
				})
				return featureFlagExpectState(attrs["id"], prior, state, err)
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}

func checkFeatureFlagOrganizationDestroyed(prior string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkFeatureFlagOrganizationDestroyed: failed to build ADO client: %v", err)
		}

		for addr, res := range s.RootModule().Resources {
			if res.Type != "betterado_feature_flag" || strings.HasPrefix(addr, "data.") {
				continue
			}
			featureID := res.Primary.Attributes["feature_id"]
			err := testutils.EventuallyGone(func() error {
				state, err := clients.FeatureManagementClient.GetFeatureState(context.Background(), featuremanagementapi.GetFeatureStateArgs{
					FeatureId: converter.String(featureID),
					UserScope: converter.String("host"),
				})
				return featureFlagExpectState(featureID, prior, state, err)
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}

func featureFlagExpectState(id, want string, state *featuremanagementapi.ContributedFeatureState, err error) error {
	if err != nil {
		return fmt.Errorf("reading feature flag %q after destroy: %v", id, err)
	}
	if state == nil || state.State == nil {
		return fmt.Errorf("feature flag %q: the service returned no state after destroy", id)
	}
	if got := string(*state.State); got != want {
		return fmt.Errorf("feature flag %q is %q after destroy, it was %q before the resource adopted it", id, got, want)
	}
	return nil
}

// captureFeatureFlagEvidence performs a live API GET of the feature state and
// writes the evidence file. Best-effort: a capture failure never fails the test.
func captureFeatureFlagEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		attrs := res.Primary.Attributes

		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort
		}
		state, err := clients.FeatureManagementClient.GetFeatureStateForScope(context.Background(), featuremanagementapi.GetFeatureStateForScopeArgs{
			FeatureId:  converter.String(attrs["feature_id"]),
			UserScope:  converter.String("host"),
			ScopeName:  converter.String(attrs["scope_name"]),
			ScopeValue: converter.String(attrs["scope_value"]),
		})
		if err != nil || state == nil {
			return nil
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf(
			"%s/_apis/FeatureManagement/FeatureStates/host/%s/%s/%s?api-version=7.1-preview.1",
			orgURL, attrs["scope_name"], attrs["scope_value"], attrs["feature_id"],
		)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-feature-flag", url, state)
		return nil
	}
}

// captureFeatureFlagOrganizationEvidence records the organization-scope GET.
func captureFeatureFlagOrganizationEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[featureFlagTFNode]
		if !ok {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort
		}
		featureID := res.Primary.Attributes["feature_id"]
		state, err := clients.FeatureManagementClient.GetFeatureState(context.Background(), featuremanagementapi.GetFeatureStateArgs{
			FeatureId: converter.String(featureID),
			UserScope: converter.String("host"),
		})
		if err != nil || state == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/FeatureManagement/FeatureStates/host/%s?api-version=7.1-preview.1", orgURL, featureID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-feature-flag-organization", url, state)
		return nil
	}
}
