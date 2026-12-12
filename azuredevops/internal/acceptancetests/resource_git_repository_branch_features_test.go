//go:build (all || resource_git_repository_branch) && !exclude_resource_git_repository_branch

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/tfhelper"
)

const gitBranchAccNode = "betterado_git_repository_branch.test"

// gitBranchAccRepoHCL is a repository in the shared fixture project.
func gitBranchAccRepoHCL(repoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = "%[1]s"
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}
`, SharedFixtureProjectName, repoName)
}

// gitBranchAccLockHCL is a branch of master with the given lock.
func gitBranchAccLockHCL(repoName, branchName string, locked bool) string {
	return gitBranchAccRepoHCL(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = "%[1]s"
  ref_branch    = "master"
  is_locked     = %[2]t
}
`, branchName, locked)
}

// gitBranchAccRepoOf returns the project id and the repository id of the repository in the state.
func gitBranchAccRepoOf(s *terraform.State) (string, string, error) {
	res, ok := s.RootModule().Resources["betterado_git_repository.test"]
	if !ok {
		return "", "", fmt.Errorf("betterado_git_repository.test is not in the state")
	}
	return res.Primary.Attributes["project_id"], res.Primary.ID, nil
}

// gitBranchAccRef reads the ref of a branch from the service.
func gitBranchAccRef(repoID, branchName string) (*git.GitRef, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building direct client: %w", err)
	}
	refs, err := clients.GitReposClient.GetRefs(context.Background(), git.GetRefsArgs{
		RepositoryId:    &repoID,
		Filter:          converter.String("heads/" + branchName),
		IncludeStatuses: converter.Bool(true),
		Top:             converter.Int(1),
	})
	if err != nil {
		return nil, err
	}
	for i := range refs.Value {
		if refs.Value[i].Name != nil && *refs.Value[i].Name == "refs/heads/"+branchName {
			return &refs.Value[i], nil
		}
	}
	return nil, fmt.Errorf("branch %s of repository %s is not listed", branchName, repoID)
}

// checkGitBranchAccLocked asserts, by read-back, that the service serves the branch with
// the given lock, and that locked_by names the locking identity.
func checkGitBranchAccLocked(node string, locked bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s is not in the state", node)
		}
		repoID, name, err := tfhelper.ParseGitRepoBranchID(res.Primary.ID)
		if err != nil {
			return err
		}
		ref, err := gitBranchAccRef(repoID, name)
		if err != nil {
			return err
		}
		if got := ref.IsLocked != nil && *ref.IsLocked; got != locked {
			return fmt.Errorf("the service serves isLocked=%t, want %t", got, locked)
		}
		lockedBy := ""
		if ref.IsLockedBy != nil && ref.IsLockedBy.DisplayName != nil {
			lockedBy = *ref.IsLockedBy.DisplayName
		}
		if got := res.Primary.Attributes["locked_by"]; got != lockedBy {
			return fmt.Errorf("locked_by = %q, the service serves %q", got, lockedBy)
		}
		if locked && lockedBy == "" {
			return fmt.Errorf("the service serves a locked branch without a locking identity")
		}
		return nil
	}
}

func TestAccGitRepositoryBranch_lock(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				// created locked
				Config: gitBranchAccLockHCL(repoName, branchName, true),
				Check: resource.ComposeTestCheckFunc(
					checkGitBranchAccLocked(gitBranchAccNode, true),
					resource.TestCheckResourceAttr(gitBranchAccNode, "is_locked", "true"),
					resource.TestCheckResourceAttrSet(gitBranchAccNode, "locked_by"),
				),
			},
			{
				Config:             gitBranchAccLockHCL(repoName, branchName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// updated in place: unlock
				Config: gitBranchAccLockHCL(repoName, branchName, false),
				Check: resource.ComposeTestCheckFunc(
					checkGitBranchAccLocked(gitBranchAccNode, false),
					resource.TestCheckResourceAttr(gitBranchAccNode, "is_locked", "false"),
					resource.TestCheckResourceAttr(gitBranchAccNode, "locked_by", ""),
				),
			},
			{
				// updated in place: lock again
				Config: gitBranchAccLockHCL(repoName, branchName, true),
				Check: resource.ComposeTestCheckFunc(
					checkGitBranchAccLocked(gitBranchAccNode, true),
					resource.TestCheckResourceAttr(gitBranchAccNode, "is_locked", "true"),
				),
			},
			{
				Config:             gitBranchAccLockHCL(repoName, branchName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            gitBranchAccNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       hclRepositoryBranchID,
				ImportStateVerifyIgnore: []string{"ref_branch"},
			},
			// The test ends with the branch locked: the destroy has to unlock it before it can
			// delete it, and checkGitRepoDestroyed then asserts the repository is gone.
		},
	})
}

func TestAccGitRepositoryBranch_fromTag(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	seedName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	tagName := "tag-" + testutils.GenerateResourceName()

	seedHCL := gitBranchAccRepoHCL(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_branch" "seed" {
  repository_id = betterado_git_repository.test.id
  name          = "%s"
  ref_branch    = "master"
}
`, seedName)
	fromTagHCL := seedHCL + fmt.Sprintf(`
resource "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = "%s"
  ref_tag       = "%s"
}
`, branchName, tagName)

	var projectID, repoID, seedCommit string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: seedHCL,
				Check: func(s *terraform.State) error {
					var err error
					if projectID, repoID, err = gitBranchAccRepoOf(s); err != nil {
						return err
					}
					seedCommit = s.RootModule().Resources["betterado_git_repository_branch.seed"].Primary.Attributes["last_commit_id"]
					return nil
				},
			},
			{
				// The harness tags the tip of the seed branch with an annotated tag (an object of
				// its own, so the branch has to be created from the peeled commit).
				PreConfig: func() {
					clients, err := getDirectClient()
					if err != nil {
						t.Fatalf("building direct client: %v", err)
					}
					commitType := git.GitObjectTypeValues.Commit
					if _, err := clients.GitReposClient.CreateAnnotatedTag(context.Background(), git.CreateAnnotatedTagArgs{
						TagObject: &git.GitAnnotatedTag{
							Name:         &tagName,
							Message:      converter.String("acceptance tag"),
							TaggedObject: &git.GitObject{ObjectId: &seedCommit, ObjectType: &commitType},
						},
						Project:      &projectID,
						RepositoryId: &repoID,
					}); err != nil {
						t.Fatalf("creating the annotated tag %s: %v", tagName, err)
					}
				},
				Config: fromTagHCL,
				Check: resource.ComposeTestCheckFunc(
					checkRepositoryBranchExist(branchName),
					resource.TestCheckResourceAttr(gitBranchAccNode, "name", branchName),
					resource.TestCheckResourceAttr(gitBranchAccNode, "ref_tag", tagName),
					resource.TestCheckResourceAttrPair(gitBranchAccNode, "last_commit_id", "betterado_git_repository_branch.seed", "last_commit_id"),
					checkRepositoryBranchComputed(gitBranchAccNode),
				),
			},
			{
				Config:             fromTagHCL,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            gitBranchAccNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       hclRepositoryBranchID,
				ImportStateVerifyIgnore: []string{"ref_tag"},
			},
		},
	})
}

func TestAccGitRepositoryBranch_statuses(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	statusName := "betterado-acc-" + testutils.GenerateResourceName()
	hcl := gitBranchAccLockHCL(repoName, branchName, false)

	var projectID, repoID, tip string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hcl,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitBranchAccNode, "statuses.#", "0"),
					func(s *terraform.State) error {
						var err error
						if projectID, repoID, err = gitBranchAccRepoOf(s); err != nil {
							return err
						}
						tip = s.RootModule().Resources[gitBranchAccNode].Primary.Attributes["last_commit_id"]
						return nil
					},
				),
			},
			{
				// The harness posts a status against the tip commit; the next refresh reads it.
				PreConfig: func() {
					clients, err := getDirectClient()
					if err != nil {
						t.Fatalf("building direct client: %v", err)
					}
					state := git.GitStatusStateValues.Succeeded
					if _, err := clients.GitReposClient.CreateCommitStatus(context.Background(), git.CreateCommitStatusArgs{
						GitCommitStatusToCreate: &git.GitStatus{
							Context:     &git.GitStatusContext{Name: &statusName, Genre: converter.String("betterado-acceptance")},
							State:       &state,
							Description: converter.String("posted by the acceptance test"),
							TargetUrl:   converter.String("https://example.invalid/acceptance"),
						},
						CommitId:     &tip,
						RepositoryId: &repoID,
						Project:      &projectID,
					}); err != nil {
						t.Fatalf("posting the status: %v", err)
					}
				},
				Config: hcl,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitBranchAccNode, "statuses.#", "1"),
					resource.TestCheckResourceAttr(gitBranchAccNode, "statuses.0.context_name", statusName),
					resource.TestCheckResourceAttr(gitBranchAccNode, "statuses.0.context_genre", "betterado-acceptance"),
					resource.TestCheckResourceAttr(gitBranchAccNode, "statuses.0.state", "succeeded"),
					resource.TestCheckResourceAttr(gitBranchAccNode, "statuses.0.description", "posted by the acceptance test"),
					resource.TestCheckResourceAttr(gitBranchAccNode, "statuses.0.target_url", "https://example.invalid/acceptance"),
					resource.TestCheckResourceAttrSet(gitBranchAccNode, "statuses.0.created_by"),
					resource.TestCheckResourceAttrSet(gitBranchAccNode, "statuses.0.creation_date"),
					func(s *terraform.State) error {
						ref, err := gitBranchAccRef(repoID, branchName)
						if err != nil {
							return err
						}
						if ref.Statuses == nil || len(*ref.Statuses) != 1 {
							return fmt.Errorf("the service serves %v statuses, want 1", ref.Statuses)
						}
						return nil
					},
				),
			},
			{
				Config:             hcl,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            gitBranchAccNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       hclRepositoryBranchID,
				ImportStateVerifyIgnore: []string{"ref_branch"},
			},
		},
	})
}

// TestAccGitRepositoryBranch_adoptsRefsAfterImport covers the defect: a branch brought in
// by an import block has no ref_* stored, so configuring one is an in-place update, which
// used to fail with "Update not supported". It now records the ref.
func TestAccGitRepositoryBranch_adoptsRefsAfterImport(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	seedName := testutils.GenerateResourceName()
	adoptName := testutils.GenerateResourceName()

	seedHCL := gitBranchAccRepoHCL(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_branch" "seed" {
  repository_id = betterado_git_repository.test.id
  name          = "%s"
  ref_branch    = "master"
}
`, seedName)
	adoptHCL := seedHCL + fmt.Sprintf(`
import {
  to = betterado_git_repository_branch.test
  id = "${betterado_git_repository.test.id}:%[1]s"
}

resource "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = "%[1]s"
  ref_branch    = "master"
}
`, adoptName)

	var repoID, seedCommit string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: seedHCL,
				Check: func(s *terraform.State) error {
					var err error
					if _, repoID, err = gitBranchAccRepoOf(s); err != nil {
						return err
					}
					seedCommit = s.RootModule().Resources["betterado_git_repository_branch.seed"].Primary.Attributes["last_commit_id"]
					return nil
				},
			},
			{
				// The branch is created outside Terraform, then imported by the config.
				PreConfig: func() {
					clients, err := getDirectClient()
					if err != nil {
						t.Fatalf("building direct client: %v", err)
					}
					results, err := clients.GitReposClient.UpdateRefs(context.Background(), git.UpdateRefsArgs{
						RefUpdates: &[]git.GitRefUpdate{{
							Name:        converter.String("refs/heads/" + adoptName),
							NewObjectId: &seedCommit,
							OldObjectId: converter.String("0000000000000000000000000000000000000000"),
						}},
						RepositoryId: &repoID,
					})
					if err != nil || len(*results) != 1 || !*(*results)[0].Success {
						t.Fatalf("creating the branch to import: %v %+v", err, results)
					}
				},
				Config: adoptHCL,
				Check: resource.ComposeTestCheckFunc(
					checkRepositoryBranchExist(adoptName),
					resource.TestCheckResourceAttr(gitBranchAccNode, "name", adoptName),
					resource.TestCheckResourceAttr(gitBranchAccNode, "ref_branch", "master"),
					resource.TestCheckResourceAttr(gitBranchAccNode, "is_locked", "false"),
					resource.TestCheckResourceAttrPair(gitBranchAccNode, "last_commit_id", "betterado_git_repository_branch.seed", "last_commit_id"),
				),
			},
			{
				Config:             adoptHCL,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepositoryBranch_planTimeValidation(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	repo := gitBranchAccRepoHCL(repoName)
	branch := func(body string) string {
		return repo + fmt.Sprintf(`
resource "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = "%s"
%s
}
`, branchName, body)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      branch(`  ref_branch = "master"` + "\n" + `  ref_tag    = "v1"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)cannot\s+be\s+specified\s+when`),
			},
			{
				Config:      branch(`  ref_commit_id = "not-a-commit"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)40\s+character\s+hexadecimal`),
			},
			{
				Config: repo + fmt.Sprintf(`
resource "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = "refs/heads/%s"
  ref_branch    = "master"
}
`, branchName),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)short\s+format\s+without\s+refs/heads/`),
			},
		},
	})
}
