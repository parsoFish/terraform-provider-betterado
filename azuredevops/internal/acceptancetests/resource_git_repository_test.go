package acceptancetests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestAccGitRepository_withDefaultBranch(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoNode := "betterado_git_repository.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryWithDefaultBranch(gitRepoName, "Clean"),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "is_fork"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "web_url"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "default_branch", "refs/heads/main"),
					captureGitRepositoryEvidence(tfRepoNode),
				),
			},
			// Idempotency check — no perpetual diff
			{
				Config:             hclGitRepositoryWithDefaultBranch(gitRepoName, "Clean"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepository_update(t *testing.T) {
	gitRepoNameFirst := testutils.GenerateResourceName()
	gitRepoNameSecond := testutils.GenerateResourceName()
	tfRepoNode := "betterado_git_repository.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryBasic(gitRepoNameFirst, "Uninitialized"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoNameFirst),
					checkGitRepoExists(gitRepoNameFirst),
					resource.TestCheckResourceAttrSet(tfRepoNode, "is_fork"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "remote_url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "size"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "ssh_url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "web_url"),
				),
			},
			{
				Config: hclGitRepositoryBasic(gitRepoNameSecond, "Uninitialized"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoNameSecond),
					checkGitRepoExists(gitRepoNameSecond),
					resource.TestCheckResourceAttrSet(tfRepoNode, "is_fork"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "remote_url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "size"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "ssh_url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "web_url"),
				),
			},
		},
	})
}

func TestAccGitRepository_disabled(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoNode := "betterado_git_repository.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryDisable(gitRepoName, true),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "disabled", "true"),
				),
			},
			{
				Config: hclGitRepositoryDisable(gitRepoName, false),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "disabled", "false"),
				),
			},
		},
	})
}

func TestAccGitRepository_disabledCannotUpdate(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	gitRepoNameUpdate := gitRepoName + "update"
	tfRepoNode := "betterado_git_repository.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryDisable(gitRepoName, true),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "disabled", "true"),
				),
			},
			{
				Config: hclGitRepositoryDisable(gitRepoNameUpdate, true),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoNameUpdate),
					resource.TestCheckResourceAttr(tfRepoNode, "disabled", "true"),
				),
				ExpectError: regexp.MustCompile(`(?i)disabled repository cannot be updated|Cannot update disabled repository`),
			},
			{
				Config: hclGitRepositoryDisable(gitRepoName, false),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "disabled", "false"),
				),
			},
		},
	})
}

func TestAccGitRepository_incorrectInitialization(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclGitRepositoryIncorrectInitialization(gitRepoName),
				ExpectError: regexp.MustCompile(`Insufficient initialization blocks`),
			},
		},
	})
}

func TestAccGitRepository_importGitRepository(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()

	tfRepoNode := "betterado_git_repository.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryImport(gitRepoName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfRepoNode, "is_fork"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "remote_url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "size"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "ssh_url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "url"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "web_url"),
					resource.TestCheckResourceAttr(tfRepoNode, "initialization.#", "1"),
					checkGitRepoExists(gitRepoName),
				),
			},
		},
	})
}

func TestAccGitRepository_import_by_name(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()

	tfRepoNode := "betterado_git_repository.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryBasic(gitRepoName, "Clean"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfRepoNode, "is_fork"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "remote_url"),
					resource.TestCheckResourceAttr(tfRepoNode, "initialization.#", "1"),
					checkGitRepoExists(gitRepoName),
				),
			},
			{
				ResourceName:            tfRepoNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"initialization", "size"}, // the service recomputes size after the write
				ImportStateId:           fmt.Sprintf("%s/%s", SharedFixtureProjectName, gitRepoName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					func(state *terraform.State) error {
						id, ok := state.RootModule().Resources["id"]
						if !ok {
							return fmt.Errorf("Resource `ID` not found in state")
						}
						if err := uuid.Validate(id.String()); err != nil {
							return fmt.Errorf("Resource `ID` is not in UUID format. Current value: %s", id.String())
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccGitRepository_initializationClean(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoNode := "betterado_git_repository.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryBasic(gitRepoName, "Clean"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "default_branch", "refs/heads/master"),
					resource.TestCheckResourceAttrSet(tfRepoNode, "disabled"),
				),
			},
		},
	})
}

// 2.0.2 required parent_repository_id together with the initialization block, so every working
// configuration of a repository that is not a fork carries a placeholder parent. The service
// ignores it; the repository keeps it as configured, plans nothing, and editing it replaces
// nothing (a fork is the only repository whose parent is a reason to replace it).
func TestAccGitRepository_nonForkWithPlaceholderParent(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoNode := "betterado_git_repository.test"
	placeholder := "00000000-0000-0000-0000-000000000000"
	other := "11111111-1111-4111-8111-111111111111"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryWithParent(gitRepoName, placeholder),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "is_fork", "false"),
					resource.TestCheckResourceAttr(tfRepoNode, "parent_repository_id", placeholder),
					resource.TestCheckNoResourceAttr(tfRepoNode, "parent_repository.id"),
				),
			},
			// Refresh reads no parent from the service and the plan is still empty.
			{
				Config:             hclGitRepositoryWithParent(gitRepoName, placeholder),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Editing the meaningless value is an in-place update, never a replacement.
			{
				Config: hclGitRepositoryWithParent(gitRepoName, other),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfRepoNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "parent_repository_id", other),
				),
			},
		},
	})
}

func TestAccGitRepository_uninitialized(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoNode := "betterado_git_repository.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryBasic(gitRepoName, "Uninitialized"),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "default_branch", ""),
				),
			},
		},
	})
}

func TestAccGitRepository_forkBranchNotEmpty(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	gitForkedRepoName := testutils.GenerateResourceName()
	tfRepoNode := "betterado_git_repository.test"
	tfForkedRepoNode := "betterado_git_repository.fork"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryForkBranchNotEmpty(gitRepoName, gitForkedRepoName),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "default_branch", "refs/heads/master"),
					resource.TestCheckResourceAttr(tfForkedRepoNode, "name", gitForkedRepoName),
					resource.TestCheckResourceAttr(tfForkedRepoNode, "default_branch", "refs/heads/master"),
				),
			},
		},
	})
}

func TestAccGitRepository_privateImportServiceEndpointBranchNotEmpty(t *testing.T) {
	if os.Getenv("AZDO_GENERIC_GIT_SERVICE_CONNECTION_USERNAME") == "" ||
		os.Getenv("AZDO_GENERIC_GIT_SERVICE_CONNECTION_PASSWORD") == "" {
		t.Skip("Skipping as AZDO_GENERIC_GIT_SERVICE_CONNECTION_USERNAME or AZDO_GENERIC_GIT_SERVICE_CONNECTION_PASSWORD is not specified")
	}
	gitRepoName := testutils.GenerateResourceName()
	gitImportRepoName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfRepoNode := "betterado_git_repository.test"
	tfImportRepoNode := "betterado_git_repository.import"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepositoryWithEnvVars(t, []string{
				"AZDO_GENERIC_GIT_SERVICE_CONNECTION_USERNAME",
				"AZDO_GENERIC_GIT_SERVICE_CONNECTION_PASSWORD",
			})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryImportPrivateServiceEndpoint(gitRepoName, gitImportRepoName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "default_branch", "refs/heads/master"),
					resource.TestCheckResourceAttrSet(tfImportRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfImportRepoNode, "name", gitImportRepoName),
					resource.TestCheckResourceAttr(tfImportRepoNode, "default_branch", "refs/heads/master"),
				),
			},
		},
	})
}

func TestAccGitRepository_privateUserNamePasswordImportBranchNotEmpty(t *testing.T) {
	if os.Getenv("AZDO_GENERIC_GIT_SERVICE_CONNECTION_USERNAME") == "" ||
		os.Getenv("AZDO_GENERIC_GIT_SERVICE_CONNECTION_PASSWORD") == "" {
		t.Skip("Skipping as AZDO_GENERIC_GIT_SERVICE_CONNECTION_USERNAME or AZDO_GENERIC_GIT_SERVICE_CONNECTION_PASSWORD is not specified")
	}
	gitRepoName := testutils.GenerateResourceName()
	gitImportRepoName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfRepoNode := "betterado_git_repository.test"
	tfImportRepoNode := "betterado_git_repository.import"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepositoryWithEnvVars(t, []string{
				"AZDO_GENERIC_GIT_SERVICE_CONNECTION_USERNAME",
				"AZDO_GENERIC_GIT_SERVICE_CONNECTION_PASSWORD",
			})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryImportPrivateUserNamePassword(gitRepoName, gitImportRepoName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(gitRepoName),
					resource.TestCheckResourceAttrSet(tfRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfRepoNode, "name", gitRepoName),
					resource.TestCheckResourceAttr(tfRepoNode, "default_branch", "refs/heads/master"),
					resource.TestCheckResourceAttrSet(tfImportRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfImportRepoNode, "name", gitImportRepoName),
					resource.TestCheckResourceAttr(tfImportRepoNode, "default_branch", "refs/heads/master"),
				),
			},
		},
	})
}

// captureGitRepositoryEvidence captures a live ADO API GET for forge demo evidence.
// It is called from a test Check step while the resource still exists (before destroy).
func captureGitRepositoryEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// best-effort: evidence capture must never fail a test assertion
		captureGitEvidence(s, tfNode)
		return nil
	}
}

// captureGitEvidence performs a live ADO API GET and writes forge demo evidence.
// All errors are silently swallowed — evidence capture is advisory, not a test gate.
func captureGitEvidence(s *terraform.State, tfNode string) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return
	}
	repoID := rs.Primary.ID
	projectID := rs.Primary.Attributes["project_id"]

	clients, err := getDirectClient()
	if err != nil {
		return
	}

	repo, err := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{
		RepositoryId: converter.String(repoID),
		Project:      converter.String(projectID),
	})
	if err != nil {
		return
	}

	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	liveURL := fmt.Sprintf("%s/_apis/git/repositories/%s?api-version=7.0", orgURL, repoID)
	_ = testutils.CaptureLiveEvidence("acceptance-resource-git_repository", liveURL, repo)
}

// checkGitRepoExists verifies (1) the resource is in state and (2) exists in AzDO
// with the correct name. Uses direct client — safe with muxed provider factories.
func checkGitRepoExists(expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %+v", err)
		}

		gitRepo, ok := s.RootModule().Resources["betterado_git_repository.test"]
		if !ok {
			return fmt.Errorf("Did not find a repo definition in the TF state")
		}

		repoID := gitRepo.Primary.ID
		projectID := gitRepo.Primary.Attributes["project_id"]

		repo, err := readGitRepo(clients, repoID, projectID)
		if err != nil {
			return err
		}

		if *repo.Name != expectedName {
			return fmt.Errorf("AzDO Git Repository has Name=%s, but expected Name=%s", *repo.Name, expectedName)
		}

		return nil
	}
}

// checkGitRepoDestroyed verifies every betterado_git_repository resource in the
// state no longer exists in AzDO. Uses direct client — safe with muxed provider
// factories. The service can serve a deleted repository for a few seconds, so the
// lookup is retried until it reports the repository gone.
func checkGitRepoDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %+v", err)
	}

	for _, resource := range s.RootModule().Resources {
		if resource.Type != "betterado_git_repository" {
			continue
		}

		repoID := resource.Primary.ID
		projectID := resource.Primary.Attributes["project_id"]

		err := testutils.EventuallyGone(func() error {
			_, err := readGitRepo(clients, repoID, projectID)
			if err == nil {
				return fmt.Errorf("repository with ID %s should not exist", repoID)
			}
			if errors.Is(err, errGitRepoNotFound) {
				return nil
			}
			return fmt.Errorf("looking up repository %s: %w", repoID, err)
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// errGitRepoNotFound is returned by readGitRepo when the repository is not in the project.
var errGitRepoNotFound = errors.New("repository not found")

// readGitRepo looks up an Azure Git Repository by ID, falling back to hidden-repo
// scan when the repository is disabled.
func readGitRepo(clients *client.AggregatedClient, repoID string, projectID string) (*git.GitRepository, error) {
	repo, err := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{
		RepositoryId: converter.String(repoID),
		Project:      converter.String(projectID),
	})

	// If the repository is disabled, the repository cannot be obtained through the GET API
	if utils.ResponseWasNotFound(err) {
		var allRepo *[]git.GitRepository
		allRepo, err = clients.GitReposClient.GetRepositories(context.Background(), git.GetRepositoriesArgs{
			Project: converter.String(projectID),
			// This flag is used to include disabled repos
			IncludeHidden: converter.Bool(true),
		})
		if err != nil {
			return nil, err
		}
		for _, gitRepo := range *allRepo {
			if strings.EqualFold(gitRepo.Id.String(), repoID) ||
				strings.EqualFold(*gitRepo.Name, repoID) {
				repo = &gitRepo
				break
			}
		}
		if repo == nil {
			return nil, fmt.Errorf("%w: %s", errGitRepoNotFound, repoID)
		}
	}
	if err != nil {
		return nil, err
	}

	return repo, nil
}

// hclGitRepositoryBasic returns HCL using the shared fixture project so no new
// ADO project is created (org is at the 1000-project cap).
func hclGitRepositoryBasic(repoName, initType string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = %[3]q
  }
}
`, SharedFixtureProjectName, repoName, initType)
}

// hclGitRepositoryWithParent returns the HCL of a repository that is not a fork, with the
// parent_repository_id 2.0.2 required next to the initialization block.
func hclGitRepositoryWithParent(repoName, parentID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id           = data.betterado_project.test.id
  name                 = %[2]q
  parent_repository_id = %[3]q
  initialization {
    init_type = "Clean"
  }
}
`, SharedFixtureProjectName, repoName, parentID)
}

// hclGitRepositoryWithDefaultBranch returns HCL using the shared fixture project.
func hclGitRepositoryWithDefaultBranch(repoName, initType string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id     = data.betterado_project.test.id
  name           = %[2]q
  default_branch = "refs/heads/main"
  initialization {
    init_type = %[3]q
  }
}
`, SharedFixtureProjectName, repoName, initType)
}

// hclGitRepositoryDisable returns HCL using the shared fixture project.
func hclGitRepositoryDisable(repoName string, disabled bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  disabled   = %[3]t
  initialization {
    init_type = "Clean"
  }
}
`, SharedFixtureProjectName, repoName, disabled)
}

// hclGitRepositoryIncorrectInitialization returns HCL with no initialization block
// (expects plan-time validation error "Insufficient initialization blocks").
// Uses shared project — no new project needed.
func hclGitRepositoryIncorrectInitialization(repoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}
`, SharedFixtureProjectName, repoName)
}

// hclGitRepositoryImport returns HCL that imports a remote repo.
func hclGitRepositoryImport(repoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type   = "Import"
    source_type = "Git"
    source_url  = "https://github.com/parsoFish/terraform-provider-betterado.git"
  }
}
`, SharedFixtureProjectName, repoName)
}

// hclGitRepositoryForkBranchNotEmpty creates a repo and a fork of it.
func hclGitRepositoryForkBranchNotEmpty(repoName, forkRepoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository" "fork" {
  project_id           = data.betterado_project.test.id
  parent_repository_id = betterado_git_repository.test.id
  name                 = %[3]q
  initialization {
    init_type = "Fork"
  }
}
`, SharedFixtureProjectName, repoName, forkRepoName)
}

// hclGitRepositoryImportPrivateServiceEndpoint creates a repo and imports it via a service endpoint.
func hclGitRepositoryImportPrivateServiceEndpoint(repoName, importRepoName, serviceEndpointName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_serviceendpoint_generic_git" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[3]q
  repository_url        = betterado_git_repository.test.remote_url
}

resource "betterado_git_repository" "import" {
  project_id = data.betterado_project.test.id
  name       = %[4]q
  initialization {
    init_type             = "Import"
    source_type           = "Git"
    source_url            = betterado_git_repository.test.remote_url
    service_connection_id = betterado_serviceendpoint_generic_git.test.id
  }
}
`, SharedFixtureProjectName, repoName, serviceEndpointName, importRepoName)
}

// hclGitRepositoryImportPrivateUserNamePassword imports a repo with username/password credentials.
func hclGitRepositoryImportPrivateUserNamePassword(repoName, importRepoName, _ string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository" "import" {
  project_id = data.betterado_project.test.id
  name       = %[3]q
  initialization {
    init_type   = "Import"
    source_type = "Git"
    source_url  = betterado_git_repository.test.remote_url
    username    = %[4]q
    password    = %[5]q
  }
}
`, SharedFixtureProjectName, repoName, importRepoName,
		os.Getenv("AZDO_GENERIC_GIT_SERVICE_CONNECTION_USERNAME"),
		os.Getenv("AZDO_GENERIC_GIT_SERVICE_CONNECTION_PASSWORD"))
}
