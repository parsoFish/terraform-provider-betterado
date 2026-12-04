//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// buildDefinitionImportIgnore lists the attributes an import cannot reproduce because the service
// does not echo them for YAML pipelines (the configured value is only kept in state).
var buildDefinitionImportIgnore = []string{"drop_location", "agent_specification"}

// TestAccBuildDefinition_Framework_basic exercises the framework resource end to end on a minimal
// definition: create, read-back (including the yml_path and repository name the API reports),
// idempotency, import and destroy.
func TestAccBuildDefinition_Framework_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.fw_test"
	path := `\AccTestBD-` + name

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionFrameworkBasic(name, fixture.ProjectID, fixture.RepoID, path),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "project_id", fixture.ProjectID),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
					resource.TestCheckResourceAttr(tfNode, "path", path),
					resource.TestCheckResourceAttr(tfNode, "variable.#", "1"),
					// build-307: yml_path is recovered from the map-typed process.
					resource.TestCheckResourceAttr(tfNode, "repository.0.yml_path", "azure-pipelines.yml"),
					// build-041: the repository name the service reports is visible.
					resource.TestCheckResourceAttr(tfNode, "repository.0.name", fixture.RepoName),
					captureBuildDefinitionEvidence(tfNode),
				),
			},
			{
				Config:             hclBuildDefinitionFrameworkBasic(name, fixture.ProjectID, fixture.RepoID, path),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// build-093: import round-trips the whole definition.
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: buildDefinitionImportIgnore,
			},
		},
	})
}

func hclBuildDefinitionFrameworkBasic(name, projectID, repoID, path string) string {
	return fmt.Sprintf(`
resource "betterado_build_definition" "fw_test" {
  project_id = %[2]q
  name       = %[1]q
  path       = %[4]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }

  variable {
    name  = "AccTestVar"
    value = "hello"
  }
}
`, name, projectID, repoID, path)
}

// TestAccBuildDefinition_Framework_complete sets every optional field to a non-default value,
// asserts the read-back, changes them in place (revision handling), and imports the result.
func TestAccBuildDefinition_Framework_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.complete"
	upstream := "betterado_build_definition.upstream"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionComplete(name, fixture, buildDefinitionCompleteCreate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "acceptance description"),
					resource.TestCheckResourceAttr(tfNode, "build_number_format", "$(Date:yyyyMMdd)-acc$(Rev:.r)"),
					resource.TestCheckResourceAttr(tfNode, "badge_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "job_timeout_in_minutes", "45"),
					resource.TestCheckResourceAttr(tfNode, "job_cancel_timeout_in_minutes", "10"),
					resource.TestCheckResourceAttr(tfNode, "comment", "acceptance revision comment"),
					resource.TestCheckResourceAttr(tfNode, "demands.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "demands.0", "npm"),
					resource.TestCheckResourceAttr(tfNode, "drop_location", `\\share\drop`),
					resource.TestCheckResourceAttr(tfNode, "agent_specification", "ubuntu-latest"),
					resource.TestCheckResourceAttr(tfNode, "variable.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "ci_trigger.0.override.0.max_concurrent_builds_per_branch", "2"),
					resource.TestCheckResourceAttr(tfNode, "ci_trigger.0.override.0.branch_filter.0.include.0", "refs/heads/main"),
					resource.TestCheckResourceAttr(tfNode, "ci_trigger.0.override.0.branch_filter.0.exclude.0", "refs/heads/old"),
					resource.TestCheckResourceAttr(tfNode, "build_completion_trigger.#", "1"),
					resource.TestCheckResourceAttrPair(tfNode, "build_completion_trigger.0.definition_id", upstream, "id"),
					resource.TestCheckResourceAttr(tfNode, "build_completion_trigger.0.requires_successful_build", "false"),
					resource.TestCheckResourceAttr(tfNode, "build_completion_trigger.0.branch_filter.0.include.0", "refs/heads/main"),
					// Computed fields the service reports.
					resource.TestCheckResourceAttrSet(tfNode, "agent_pool_id"),
					resource.TestCheckResourceAttr(tfNode, "agent_pool_is_hosted", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "authored_by.id"),
					resource.TestCheckResourceAttrSet(tfNode, "authored_by.display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "created_date"),
					resource.TestCheckResourceAttr(tfNode, "drafts.#", "0"),
					// build-098: latest_build is computed; a definition that was never run has none.
					resource.TestCheckNoResourceAttr(tfNode, "latest_build.id"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						if def.Description == nil || *def.Description != "acceptance description" {
							return fmt.Errorf("service description = %v", def.Description)
						}
						if def.JobTimeoutInMinutes == nil || *def.JobTimeoutInMinutes != 45 {
							return fmt.Errorf("service jobTimeoutInMinutes = %v", def.JobTimeoutInMinutes)
						}
						if def.Queue == nil || def.Queue.Pool == nil || def.Queue.Pool.Id == nil {
							return fmt.Errorf("service did not report the agent pool")
						}
						return nil
					}),
					captureBuildDefinitionEvidence(tfNode),
				),
			},
			{
				Config:             hclBuildDefinitionComplete(name, fixture, buildDefinitionCompleteCreate),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// build-094: in-place update of scalar fields, demands, variables and triggers.
			{
				Config: hclBuildDefinitionComplete(name, fixture, buildDefinitionCompleteUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "updated description"),
					resource.TestCheckResourceAttr(tfNode, "build_number_format", "$(Date:yyyyMMdd)-upd$(Rev:.r)"),
					resource.TestCheckResourceAttr(tfNode, "badge_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "job_timeout_in_minutes", "60"),
					resource.TestCheckResourceAttr(tfNode, "job_cancel_timeout_in_minutes", "15"),
					resource.TestCheckResourceAttr(tfNode, "demands.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "variable.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "ci_trigger.0.use_yaml", "true"),
					resource.TestCheckResourceAttr(tfNode, "build_completion_trigger.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "queue_status", "paused"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						if def.Revision == nil || *def.Revision < 2 {
							return fmt.Errorf("service revision = %v, want >= 2 after an update", def.Revision)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclBuildDefinitionComplete(name, fixture, buildDefinitionCompleteUpdate),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: append([]string{"variable"}, buildDefinitionImportIgnore...),
			},
		},
	})
}

type buildDefinitionCompletePhase int

const (
	buildDefinitionCompleteCreate buildDefinitionCompletePhase = iota
	buildDefinitionCompleteUpdate
)

func hclBuildDefinitionComplete(name string, f buildDefinitionFixture, phase buildDefinitionCompletePhase) string {
	repo := fmt.Sprintf(`
  repository {
    repo_type   = "TfsGit"
    repo_id     = %q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }`, f.RepoID)

	upstream := fmt.Sprintf(`
resource "betterado_build_definition" "upstream" {
  project_id = %[1]q
  name       = "%[2]s-upstream"
%[3]s
}
`, f.ProjectID, name, repo)

	if phase == buildDefinitionCompleteCreate {
		return upstream + fmt.Sprintf(`
resource "betterado_build_definition" "complete" {
  project_id                    = %[1]q
  name                          = %[2]q
  description                   = "acceptance description"
  build_number_format           = "$(Date:yyyyMMdd)-acc$(Rev:.r)"
  badge_enabled                 = true
  job_timeout_in_minutes        = 45
  job_cancel_timeout_in_minutes = 10
  comment                       = "acceptance revision comment"
  demands                       = ["npm"]
  drop_location                 = "\\\\share\\drop"
  agent_specification           = "ubuntu-latest"
%[3]s

  variable {
    name  = "PLAIN"
    value = "hello"
  }
  variable {
    name         = "SECRET"
    is_secret    = true
    secret_value = "s3cret"
  }

  ci_trigger {
    override {
      batch                            = true
      max_concurrent_builds_per_branch = 2
      branch_filter {
        include = ["refs/heads/main"]
        exclude = ["refs/heads/old"]
      }
      path_filter {
        include = ["src"]
      }
    }
  }

  build_completion_trigger {
    definition_id             = betterado_build_definition.upstream.id
    requires_successful_build = false
    branch_filter {
      include = ["refs/heads/main"]
    }
  }
}
`, f.ProjectID, name+"-complete", repo)
	}

	return upstream + fmt.Sprintf(`
resource "betterado_build_definition" "complete" {
  project_id                    = %[1]q
  name                          = %[2]q
  description                   = "updated description"
  build_number_format           = "$(Date:yyyyMMdd)-upd$(Rev:.r)"
  badge_enabled                 = false
  job_timeout_in_minutes        = 60
  job_cancel_timeout_in_minutes = 15
  comment                       = "updated revision comment"
  demands                       = ["npm", "Agent.OS -equals Linux"]
  queue_status                  = "paused"
%[3]s

  variable {
    name  = "PLAIN"
    value = "changed"
  }

  ci_trigger {
    use_yaml = true
  }
}
`, f.ProjectID, name+"-complete", repo)
}

// TestAccBuildDefinition_Framework_pullRequestTrigger covers the pull request trigger, which the
// service accepts only for repositories hosted outside Azure Repos. It needs a real GitHub token and
// repository and skips without them.
func TestAccBuildDefinition_Framework_pullRequestTrigger(t *testing.T) {
	pat := os.Getenv("AZDO_TEST_GITHUB_PAT")
	repoName := os.Getenv("AZDO_TEST_GITHUB_REPO")
	if pat == "" || repoName == "" {
		t.Skip("AZDO_TEST_GITHUB_PAT / AZDO_TEST_GITHUB_REPO not set (a real GitHub token and an owner/repo it can read)")
	}
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.pr"

	hcl := func(comment, branch string, fullAccess bool) string {
		return fmt.Sprintf(`
resource "betterado_serviceendpoint_github" "gh" {
  project_id            = %[1]q
  service_endpoint_name = %[2]q
  personal_access_token = %[3]q
}

resource "betterado_build_definition" "pr" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type             = "GitHub"
    repo_id               = %[4]q
    branch_name           = "main"
    yml_path              = "azure-pipelines.yml"
    service_connection_id = betterado_serviceendpoint_github.gh.id
  }

  pull_request_trigger {
    use_yaml         = true
    initial_branch   = %[6]q
    comment_required = %[5]q
    forks {
      enabled                 = true
      share_secrets           = false
      allow_full_access_token = %[7]t
    }
  }
}
`, fixture.ProjectID, name, pat, repoName, comment, branch, fullAccess)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hcl("NonTeamMembers", "main", false),
				Check: resource.ComposeTestCheckFunc(
					// build-037: comment_required reaches the API under the right keys.
					resource.TestCheckResourceAttr(tfNode, "pull_request_trigger.0.comment_required", "NonTeamMembers"),
					// build-038: initial_branch is written as the +branch filter.
					resource.TestCheckResourceAttr(tfNode, "pull_request_trigger.0.initial_branch", "main"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						if def.Triggers == nil {
							return fmt.Errorf("service returned no triggers")
						}
						for _, raw := range *def.Triggers {
							ms, _ := raw.(map[string]interface{})
							if ms["triggerType"] == "pullRequest" &&
								ms["isCommentRequiredForPullRequest"] == true &&
								ms["requireCommentsForNonTeamMembersOnly"] == true {
								return nil
							}
						}
						return fmt.Errorf("service pull request trigger lacks the comment settings: %v", *def.Triggers)
					}),
				),
			},
			{Config: hcl("NonTeamMembers", "main", false), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hcl("All", "develop", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "pull_request_trigger.0.comment_required", "All"),
					resource.TestCheckResourceAttr(tfNode, "pull_request_trigger.0.initial_branch", "develop"),
				),
			},
			// build-035, build-036: the third comment mode and the full-access fork token.
			{
				Config: hcl("NonTeamMembersAndNonContributors", "develop", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "pull_request_trigger.0.comment_required", "NonTeamMembersAndNonContributors"),
					resource.TestCheckResourceAttr(tfNode, "pull_request_trigger.0.forks.0.enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "pull_request_trigger.0.forks.0.allow_full_access_token", "true"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						for _, raw := range *def.Triggers {
							ms, _ := raw.(map[string]interface{})
							forks, _ := ms["forks"].(map[string]interface{})
							if ms["triggerType"] == "pullRequest" && ms["requireCommentsForNonTeamMemberAndNonContributors"] == true &&
								forks["allowFullAccessToken"] == true {
								return nil
							}
						}
						return fmt.Errorf("service pull request trigger lacks the non-contributor comment mode or the full-access token: %v", *def.Triggers)
					}),
				),
			},
			{Config: hcl("NonTeamMembersAndNonContributors", "develop", true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: buildDefinitionImportIgnore,
			},
		},
	})
}

// TestAccBuildDefinition_Framework_gatedCheckIn covers the gated check-in trigger, which exists only
// for Team Foundation Version Control repositories. It needs a TFVC project and skips without one.
func TestAccBuildDefinition_Framework_gatedCheckIn(t *testing.T) {
	projectID := os.Getenv("AZDO_TEST_TFVC_PROJECT_ID")
	repoID := os.Getenv("AZDO_TEST_TFVC_REPO_ID")
	if projectID == "" || repoID == "" {
		t.Skip("AZDO_TEST_TFVC_PROJECT_ID / AZDO_TEST_TFVC_REPO_ID not set (a TFVC project that still allows classic pipelines)")
	}
	name := testutils.GenerateResourceName()
	tfNode := "betterado_build_definition.gated"

	hcl := func(runCI bool, filter string) string {
		return fmt.Sprintf(`
resource "betterado_build_definition" "gated" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type   = "TfsVersionControl"
    repo_id     = %[3]q
    branch_name = %[3]q
    yml_path    = "azure-pipelines.yml"
  }

  gated_check_in_trigger {
    run_continuous_integration = %[4]t
    use_workspace_mappings     = true
    path_filter {
      include = [%[5]q]
    }
  }
}
`, projectID, name, repoID, runCI, filter)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(projectID),
		Steps: []resource.TestStep{
			{
				Config: hcl(true, "$/src"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "gated_check_in_trigger.0.run_continuous_integration", "true"),
					resource.TestCheckResourceAttr(tfNode, "gated_check_in_trigger.0.use_workspace_mappings", "true"),
					resource.TestCheckResourceAttr(tfNode, "gated_check_in_trigger.0.path_filter.0.include.0", "$/src"),
				),
			},
			{Config: hcl(true, "$/src"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hcl(false, "$/docs"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "gated_check_in_trigger.0.run_continuous_integration", "false"),
					resource.TestCheckResourceAttr(tfNode, "gated_check_in_trigger.0.path_filter.0.include.0", "$/docs"),
				),
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: buildDefinitionImportIgnore,
			},
		},
	})
}
