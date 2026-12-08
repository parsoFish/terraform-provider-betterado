package acceptancetests

import (
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// ─── AC1/WI-6: array-syntax fixture ──────────────────────────────────────────

// hclReleaseDefinitionBasicArraySyntax creates a minimal release definition using
// HCL attribute-assignment (array) syntax for stages and artifact. This is the
// primary fixture for TestAccReleaseDefinition_basic / AC1 / WI-6.
//
// Requirements met:
//   - stages = [{ ... }]  (array syntax, not block syntax)
//   - artifact = [{ ... }]  (array syntax with definition_reference)
//   - stage name "Production" (non-default)
//   - deploy_phase rank = 1
//   - pre/post approvals (VS402877) + retention_policy (VS402982)
func hclReleaseDefinitionBasicArraySyntax(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID, fixture.BuildDefinitionID)
}

// ─── AC2/WI-6: partial-stages fixture ────────────────────────────────────────

// hclReleaseDefinitionPartialStages creates a release definition with minimal
// deploy_phase (no workflow_task, no approval/gate blocks beyond the mandatory
// pre/post approvals + retention_policy) to verify idempotency when optional
// fields are omitted (AC2/WI-6).
func hclReleaseDefinitionPartialStages(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID, fixture.BuildDefinitionID)
}

// ─── AC3/WI-6: partial-variables fixture ─────────────────────────────────────

// hclReleaseDefinitionPartialVariables creates a release definition with a
// definition-level variable that omits is_secret and allow_override, verifying
// idempotency when optional variable attributes are absent (AC3/WI-6).
// Uses the framework map syntax (variables = { key = { value = "..." } }).
func hclReleaseDefinitionPartialVariables(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  variables = {
    "myVar" = {
      value = "hello"
    }
  }

  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID, fixture.BuildDefinitionID)
}

// ─── AC2/WI-6: partial-stages evidence capture ───────────────────────────────

// capturePartialStagesEvidence writes live-evidence for AC2/WI-6 (partial-stages
// idempotency). Best-effort — never fails the test.
func capturePartialStagesEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		def, err := getReleaseDefinitionFromResource(res)
		if err != nil || def == nil || def.Id == nil {
			return nil //nolint:nilerr
		}
		projectID := res.Primary.Attributes["project_id"]
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrmURL := strings.Replace(orgURL, "https://dev.azure.com", "https://vsrm.dev.azure.com", 1)
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d?api-version=7.1", vsrmURL, projectID, *def.Id)
		_ = testutils.CaptureLiveEvidence("release-def-partial-stages", url, def)
		return nil
	}
}

// ─── AC3/WI-6: partial-variables evidence capture ────────────────────────────

// capturePartialVariablesEvidence writes live-evidence for AC3/WI-6 (partial-
// variables idempotency). Best-effort — never fails the test.
func capturePartialVariablesEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		def, err := getReleaseDefinitionFromResource(res)
		if err != nil || def == nil || def.Id == nil {
			return nil //nolint:nilerr
		}
		projectID := res.Primary.Attributes["project_id"]
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrmURL := strings.Replace(orgURL, "https://dev.azure.com", "https://vsrm.dev.azure.com", 1)
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d?api-version=7.1", vsrmURL, projectID, *def.Id)
		_ = testutils.CaptureLiveEvidence("release-def-partial-variables", url, def)
		return nil
	}
}

// ─── AC4/WI-6: artifact-filter evidence capture ──────────────────────────────

// captureArtifactFilterEvidence writes live-evidence for AC4/WI-6, capturing the
// live API response that proves ADO-added definition_reference keys
// (artifactSourceDefinitionUrl, defaultVersionType, etc.) are not present in the
// Terraform state after read-back. Best-effort — never fails the test.
func captureArtifactFilterEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		def, err := getReleaseDefinitionFromResource(res)
		if err != nil || def == nil || def.Id == nil {
			return nil //nolint:nilerr
		}
		projectID := res.Primary.Attributes["project_id"]
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrmURL := strings.Replace(orgURL, "https://dev.azure.com", "https://vsrm.dev.azure.com", 1)
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d?api-version=7.1", vsrmURL, projectID, *def.Id)
		_ = testutils.CaptureLiveEvidence("release-def-artifact-filter", url, def)
		return nil
	}
}
