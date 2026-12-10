//go:build all || resource_branch_policy_copilot_code_review || data_branch_policy_copilot_code_review || resource_branch_policy_proof_of_presence || data_branch_policy_proof_of_presence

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// scopeOnlyPolicyAcc names one scope-only branch policy under test.
type scopeOnlyPolicyAcc struct {
	// resourceType is the Terraform resource type, e.g. betterado_branch_policy_copilot_code_review.
	resourceType string
	// evidenceLabel names the captured live evidence file.
	evidenceLabel string
}

func (p scopeOnlyPolicyAcc) node() string { return p.resourceType + ".test" }

func scopeOnlyPolicyAccClients() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// destroyed fails while any policy of this resource type in the state is still
// served by the API; the service can return a deleted object for a few
// seconds, so it looks until the object is gone.
func (p scopeOnlyPolicyAcc) destroyed(s *terraform.State) error {
	clients, err := scopeOnlyPolicyAccClients()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != p.resourceType {
			continue
		}
		policyID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
				Project:         &projectID,
				ConfigurationId: &policyID,
			})
			if utils.ResponseWasNotFound(err) || (err == nil && cfg != nil && cfg.IsDeleted != nil && *cfg.IsDeleted) {
				return nil
			}
			if err != nil {
				return err
			}
			return fmt.Errorf("%s %d still exists in project %s", p.resourceType, policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// againstAPI reads the configuration back from the API and compares the
// enabled, blocking and enterprise flags, the revision, the creator and the
// scope with what the state holds and what the test expects.
func (p scopeOnlyPolicyAcc) againstAPI(wantRef string, wantEnabled, wantBlocking, wantEnterprise bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[p.node()]
		if !ok {
			return fmt.Errorf("resource %s not in state", p.node())
		}
		policyID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := scopeOnlyPolicyAccClients()
		if err != nil {
			return err
		}
		cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
			Project:         &projectID,
			ConfigurationId: &policyID,
		})
		if err != nil {
			return err
		}
		if cfg.IsEnabled == nil || *cfg.IsEnabled != wantEnabled {
			return fmt.Errorf("isEnabled: API %v, want %t", cfg.IsEnabled, wantEnabled)
		}
		if cfg.IsBlocking == nil || *cfg.IsBlocking != wantBlocking {
			return fmt.Errorf("isBlocking: API %v, want %t", cfg.IsBlocking, wantBlocking)
		}
		if cfg.IsEnterpriseManaged == nil || *cfg.IsEnterpriseManaged != wantEnterprise {
			return fmt.Errorf("isEnterpriseManaged: API %v, want %t", cfg.IsEnterpriseManaged, wantEnterprise)
		}
		if cfg.Revision == nil || strconv.Itoa(*cfg.Revision) != res.Primary.Attributes["revision"] {
			return fmt.Errorf("revision: API %v, state %s", cfg.Revision, res.Primary.Attributes["revision"])
		}
		if cfg.CreatedBy == nil || cfg.CreatedBy.DisplayName == nil || *cfg.CreatedBy.DisplayName != res.Primary.Attributes["created_by"] {
			return fmt.Errorf("createdBy: API %v, state %q", cfg.CreatedBy, res.Primary.Attributes["created_by"])
		}
		settings, ok := cfg.Settings.(map[string]interface{})
		if !ok {
			return fmt.Errorf("policy %d settings are %T, want an object", policyID, cfg.Settings)
		}
		scopes, _ := settings["scope"].([]interface{})
		if len(scopes) != 1 {
			return fmt.Errorf("policy %d has %d scope entries, want 1", policyID, len(scopes))
		}
		scope, _ := scopes[0].(map[string]interface{})
		if got, _ := scope["refName"].(string); got != wantRef {
			return fmt.Errorf("scope refName: API %q, want %q", got, wantRef)
		}
		if got, _ := scope["repositoryId"].(string); got != res.Primary.Attributes["settings.0.scope.0.repository_id"] {
			return fmt.Errorf("scope repositoryId: API %q, state %q", got, res.Primary.Attributes["settings.0.scope.0.repository_id"])
		}
		return nil
	}
}

// captureEvidence performs a live GET of the configuration and writes it to
// the live-evidence directory. Best-effort: a failure does not fail the test.
func (p scopeOnlyPolicyAcc) captureEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[p.node()]
		if !ok {
			return nil
		}
		policyID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := scopeOnlyPolicyAccClients()
		if err != nil {
			return nil
		}
		cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
			Project:         &projectID,
			ConfigurationId: &policyID,
		})
		if err != nil || cfg == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/policy/configurations/%d?api-version=7.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, policyID)
		_ = testutils.CaptureLiveEvidence(p.evidenceLabel, url, cfg)
		return nil
	}
}

// hcl renders a policy scoped to a repository this config creates. enterprise
// is an HCL literal ("true", "false") or empty to leave is_enterprise_managed unset.
func (p scopeOnlyPolicyAcc) hcl(projectID, repoName, ref string, enabled, blocking bool, enterprise string) string {
	enterpriseLine := ""
	if enterprise != "" {
		enterpriseLine = fmt.Sprintf("is_enterprise_managed = %s", enterprise)
	}
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "%[3]s" "test" {
  project_id = %[1]q
  enabled    = %[4]t
  blocking   = %[5]t
  %[6]s
  settings {
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = %[7]q
      match_type     = "Exact"
    }
  }
}
`, projectID, repoName, p.resourceType, enabled, blocking, enterpriseLine, ref)
}

// attributesSteps is the shared acceptance sequence: create with a non-default
// blocking flag, an idempotent plan, an update that changes every writable
// attribute, a second update that turns the enterprise flag back off, and an import.
func (p scopeOnlyPolicyAcc) attributesSteps(projectID, repoName string) []resource.TestStep {
	node := p.node()
	return []resource.TestStep{
		{
			Config: p.hcl(projectID, repoName, "refs/heads/main", true, false, ""),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(node, "enabled", "true"),
				resource.TestCheckResourceAttr(node, "blocking", "false"),
				resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
				resource.TestCheckResourceAttr(node, "revision", "1"),
				resource.TestCheckResourceAttrSet(node, "created_by"),
				resource.TestCheckResourceAttrSet(node, "created_date"),
				resource.TestCheckResourceAttr(node, "settings.0.scope.0.repository_ref", "refs/heads/main"),
				resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
				resource.TestCheckResourceAttrPair(node, "settings.0.scope.0.repository_id", "betterado_git_repository.test", "id"),
				p.againstAPI("refs/heads/main", true, false, false),
				p.captureEvidence(),
			),
		},
		{
			Config:             p.hcl(projectID, repoName, "refs/heads/main", true, false, ""),
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
		{
			Config: p.hcl(projectID, repoName, "refs/heads/release", false, true, "true"),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(node, "enabled", "false"),
				resource.TestCheckResourceAttr(node, "blocking", "true"),
				resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
				resource.TestCheckResourceAttr(node, "revision", "2"),
				resource.TestCheckResourceAttr(node, "settings.0.scope.0.repository_ref", "refs/heads/release"),
				p.againstAPI("refs/heads/release", false, true, true),
			),
		},
		{
			Config: p.hcl(projectID, repoName, "refs/heads/release", false, true, "false"),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
				resource.TestCheckResourceAttr(node, "revision", "3"),
				p.againstAPI("refs/heads/release", false, true, false),
			),
		},
		{
			Config:             p.hcl(projectID, repoName, "refs/heads/release", false, true, "false"),
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
		{
			ResourceName:      node,
			ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
			ImportState:       true,
			ImportStateVerify: true,
		},
	}
}

// dataSourceSteps reads the policy this config creates through the typed data
// source and compares every attribute with the resource's.
func (p scopeOnlyPolicyAcc) dataSourceSteps(projectID, repoName string) []resource.TestStep {
	node := p.node()
	dataNode := "data." + p.resourceType + ".test"
	config := p.hcl(projectID, repoName, "refs/heads/main", true, false, "") + fmt.Sprintf(`
data "%[1]s" "test" {
  project_id = %[2]q
  id         = %[1]s.test.id
}
`, p.resourceType, projectID)
	return []resource.TestStep{
		{
			Config: config,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrPair(dataNode, "id", node, "id"),
				resource.TestCheckResourceAttrPair(dataNode, "enabled", node, "enabled"),
				resource.TestCheckResourceAttrPair(dataNode, "blocking", node, "blocking"),
				resource.TestCheckResourceAttrPair(dataNode, "is_enterprise_managed", node, "is_enterprise_managed"),
				resource.TestCheckResourceAttrPair(dataNode, "revision", node, "revision"),
				resource.TestCheckResourceAttrPair(dataNode, "created_by", node, "created_by"),
				resource.TestCheckResourceAttrPair(dataNode, "created_date", node, "created_date"),
				resource.TestCheckResourceAttr(dataNode, "blocking", "false"),
				resource.TestCheckResourceAttr(dataNode, "settings.#", "1"),
				resource.TestCheckResourceAttr(dataNode, "settings.0.scope.#", "1"),
				resource.TestCheckResourceAttr(dataNode, "settings.0.scope.0.repository_ref", "refs/heads/main"),
				resource.TestCheckResourceAttr(dataNode, "settings.0.scope.0.match_type", "Exact"),
				resource.TestCheckResourceAttrPair(dataNode, "settings.0.scope.0.repository_id", "betterado_git_repository.test", "id"),
			),
		},
		{
			Config:             config,
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
	}
}

var copilotCodeReviewAcc = scopeOnlyPolicyAcc{
	resourceType:  "betterado_branch_policy_copilot_code_review",
	evidenceLabel: "acceptance-resource-branch_policy_copilot_code_review",
}

var proofOfPresenceAcc = scopeOnlyPolicyAcc{
	resourceType:  "betterado_branch_policy_proof_of_presence",
	evidenceLabel: "acceptance-resource-branch_policy_proof_of_presence",
}

// proofOfPresenceSkipUnlessEntra skips a test when the organization is not
// connected to an Entra tenant: the service refuses to create the policy
// otherwise ("Proof of presence no tenants configured").
func proofOfPresenceSkipUnlessEntra(t *testing.T) {
	t.Helper()
	if os.Getenv("AZDO_TEST_ENTRA_TENANT") == "" {
		t.Skip("betterado_branch_policy_proof_of_presence: AZDO_TEST_ENTRA_TENANT not set (the organization must be connected to an Entra tenant)")
	}
}
