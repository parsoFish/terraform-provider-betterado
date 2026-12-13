package acceptancetests

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func TestAccGitRepoFile_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	gitRepoName := testutils.GenerateResourceName()
	tfRepoFileNode := "betterado_git_repository_file.test"

	branch := "refs/heads/master"
	file := "foo.txt"
	contentFirst := "bar"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFileBasic(gitRepoName, branch, file, contentFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "file", file),
					resource.TestCheckResourceAttr(tfRepoFileNode, "content", contentFirst),
					resource.TestCheckResourceAttr(tfRepoFileNode, "branch", branch),
					resource.TestCheckResourceAttrSet(tfRepoFileNode, "commit_message"),
					checkGitRepoFileContent(contentFirst),
					checkGitRepoFileComputed(tfRepoFileNode, file),
				),
			},
			{
				Config:             hclGitRepositoryFileBasic(gitRepoName, branch, file, contentFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfRepoFileNode,
				ImportStateIdFunc:       repositoryFileIdFunc(tfRepoFileNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"overwrite_on_create"},
			},
		},
	})
}

func TestAccGitRepoFile_complete(t *testing.T) {
	testutils.LockSharedObjects(t)
	gitRepoName := testutils.GenerateResourceName()
	tfRepoFileNode := "betterado_git_repository_file.test"

	branch := "refs/heads/master"
	file := "foo.txt"
	contentFirst := "bar"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFileComplete(gitRepoName, branch, file, contentFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "file", file),
					resource.TestCheckResourceAttr(tfRepoFileNode, "content", contentFirst),
					resource.TestCheckResourceAttr(tfRepoFileNode, "branch", branch),
					resource.TestCheckResourceAttrSet(tfRepoFileNode, "commit_message"),
					checkGitRepoFileContent(contentFirst),
					checkGitRepoFileComputed(tfRepoFileNode, file),
				),
			},
			{
				Config:             hclGitRepositoryFileComplete(gitRepoName, branch, file, contentFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfRepoFileNode,
				ImportStateIdFunc:       repositoryFileIdFunc(tfRepoFileNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"overwrite_on_create"},
			},
		},
	})
}

func TestAccGitRepoFile_authorEmailPolicy(t *testing.T) {
	testutils.LockSharedObjects(t)
	gitRepoName := testutils.GenerateResourceName()
	tfRepoFileNode := "betterado_git_repository_file.test"

	branch := "refs/heads/master"
	file := "foo.txt"
	contentFirst := "bar"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFileAuthorEmailPolicy(gitRepoName, branch, file, contentFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "file", file),
					resource.TestCheckResourceAttr(tfRepoFileNode, "content", contentFirst),
					resource.TestCheckResourceAttr(tfRepoFileNode, "branch", branch),
					resource.TestCheckResourceAttrSet(tfRepoFileNode, "commit_message"),
					checkGitRepoFileContent(contentFirst),
					checkGitRepoFileComputed(tfRepoFileNode, file),
				),
			},
			{
				Config:             hclGitRepositoryFileAuthorEmailPolicy(gitRepoName, branch, file, contentFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfRepoFileNode,
				ImportStateIdFunc:       repositoryFileIdFunc(tfRepoFileNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"overwrite_on_create"},
			},
		},
	})
}

func TestAccGitRepoFile_update(t *testing.T) {
	testutils.LockSharedObjects(t)
	gitRepoName := testutils.GenerateResourceName()
	tfRepoFileNode := "betterado_git_repository_file.test"

	branch := "refs/heads/master"
	file := "foo.txt"
	contentFirst := "bar"
	contentSecond := "baz"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFileBasic(gitRepoName, branch, file, contentFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "file", file),
					resource.TestCheckResourceAttr(tfRepoFileNode, "content", contentFirst),
					resource.TestCheckResourceAttr(tfRepoFileNode, "branch", branch),
					resource.TestCheckResourceAttrSet(tfRepoFileNode, "commit_message"),
					checkGitRepoFileContent(contentFirst),
					checkGitRepoFileComputed(tfRepoFileNode, file),
				),
			},
			{
				Config:             hclGitRepositoryFileBasic(gitRepoName, branch, file, contentFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfRepoFileNode,
				ImportStateIdFunc:       repositoryFileIdFunc(tfRepoFileNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"overwrite_on_create"},
			},
			{
				Config: hclGitRepositoryFileBasic(gitRepoName, branch, file, contentSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "file", file),
					resource.TestCheckResourceAttr(tfRepoFileNode, "content", contentSecond),
					resource.TestCheckResourceAttr(tfRepoFileNode, "branch", branch),
					resource.TestCheckResourceAttr(tfRepoFileNode, "commit_message", "Update "+file),
					checkGitRepoFileContent(contentSecond),
					checkGitRepoFileComputed(tfRepoFileNode, file),
				),
			},
			{
				ResourceName:            tfRepoFileNode,
				ImportStateIdFunc:       repositoryFileIdFunc(tfRepoFileNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"overwrite_on_create"},
			},
			{
				Config: hclGitRepositoryFileWithoutFile(gitRepoName),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoFileNotExists(file),
				),
			},
		},
	})
}

func TestAccGitRepoFile_incorrectBranch(t *testing.T) {
	testutils.LockSharedObjects(t)
	gitRepoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclGitRepositoryFileBasic(gitRepoName, "refs/heads/foobar", "foo", "bar"),
				ExpectError: regexp.MustCompile(`Branch not found`),
			},
		},
	})
}

func TestAccGitRepoFile_contentBase64(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoFileNode := "betterado_git_repository_file.test"

	branch := "refs/heads/master"
	file := "assets/blob.bin"
	// A PNG-like header with NUL and 0xff bytes: neither valid UTF-8 nor text.
	first := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0xff, 0xfe}
	second := []byte{0x89, 'P', 'N', 'G', 0x00, 0x01, 0x02, 0xff, 0xfe, 0xfd}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFileBase64(gitRepoName, branch, file, first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "content_base64", base64.StdEncoding.EncodeToString(first)),
					resource.TestCheckNoResourceAttr(tfRepoFileNode, "content"),
					resource.TestCheckResourceAttr(tfRepoFileNode, "content_metadata.is_binary", "true"),
					checkGitRepoFileBytes(first),
					checkGitRepoFileComputed(tfRepoFileNode, file),
				),
			},
			{
				Config:             hclGitRepositoryFileBase64(gitRepoName, branch, file, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfRepoFileNode,
				ImportStateIdFunc:       repositoryFileIdFunc(tfRepoFileNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"overwrite_on_create"},
			},
			{
				Config: hclGitRepositoryFileBase64(gitRepoName, branch, file, second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "content_base64", base64.StdEncoding.EncodeToString(second)),
					resource.TestCheckResourceAttr(tfRepoFileNode, "commit_message", "Update "+file),
					checkGitRepoFileBytes(second),
				),
			},
		},
	})
}

func TestAccGitRepoFile_contentTemplate(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoFileNode := "betterado_git_repository_file.test"

	branch := "refs/heads/master"
	file := ".gitignore"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFileTemplate(gitRepoName, branch, file, "Terraform.gitignore", "gitignore"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRepoFileNode, "content_template.name", "Terraform.gitignore"),
					resource.TestCheckResourceAttr(tfRepoFileNode, "content_template.type", "gitignore"),
					resource.TestCheckNoResourceAttr(tfRepoFileNode, "content"),
					checkGitRepoFileNonEmpty(),
					checkGitRepoFileComputed(tfRepoFileNode, file),
				),
			},
			{
				Config:             hclGitRepositoryFileTemplate(gitRepoName, branch, file, "Terraform.gitignore", "gitignore"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The template is not held in the service, and the content is read back as text on import.
				ResourceName:            tfRepoFileNode,
				ImportStateIdFunc:       repositoryFileIdFunc(tfRepoFileNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"overwrite_on_create", "content", "content_template"},
			},
		},
	})
}

// TestAccGitRepoFile_removedOutsideTerraform deletes the file behind Terraform's
// back: the next plan sees it gone, and destroying the rest still succeeds.
func TestAccGitRepoFile_removedOutsideTerraform(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()
	tfRepoFileNode := "betterado_git_repository_file.test"

	branch := "refs/heads/master"
	file := "foo.txt"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFileBasic(gitRepoName, branch, file, "bar"),
				Check:  resource.TestCheckResourceAttr(tfRepoFileNode, "content", "bar"),
			},
			{
				PreConfig:          func() { deleteGitRepoFileOutsideTerraform(t, gitRepoName, branch, file) },
				Config:             hclGitRepositoryFileBasic(gitRepoName, branch, file, "bar"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: hclGitRepositoryFileWithoutFile(gitRepoName),
				Check:  checkGitRepoFileNotExists(file),
			},
		},
	})
}

func TestAccGitRepoFile_invalidArguments(t *testing.T) {
	gitRepoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclGitRepositoryFileBasic(gitRepoName, "master", "foo.txt", "bar"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)full\s+branch\s+ref`),
			},
			{
				Config:      hclGitRepositoryFileBasic(gitRepoName, "refs/heads/master", "", "bar"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)must\s+not\s+be\s+empty`),
			},
			{
				Config:      hclGitRepositoryFileBothContents(gitRepoName),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Combination`),
			},
			{
				Config:      hclGitRepositoryFileNoContent(gitRepoName),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Combination`),
			},
			{
				Config:      hclGitRepositoryFileBadBase64(gitRepoName),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid\s+base64\s+content`),
			},
		},
	})
}

func repositoryFileIdFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("Resource node not found: %s", resourceName)
		}
		return fmt.Sprintf("%s/%s", rs.Primary.Attributes["repository_id"], rs.Primary.Attributes["file"]), nil
	}
}

func checkGitRepoFileNotExists(fileName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkGitRepoFileNotExists: build client: %v", err)
		}

		repo, ok := s.RootModule().Resources["betterado_git_repository.test"]
		if !ok {
			return fmt.Errorf("Did not find a repo definition in the TF state")
		}

		ctx := context.Background()
		_, err = clients.GitReposClient.GetItem(ctx, git.GetItemArgs{
			RepositoryId: &repo.Primary.ID,
			Path:         &fileName,
		})
		if err != nil && !strings.Contains(err.Error(), "could not be found in the repository") {
			return err
		}

		return nil
	}
}

func checkGitRepoFileContent(expectedContent string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkGitRepoFileContent: build client: %v", err)
		}

		gitFile, ok := s.RootModule().Resources["betterado_git_repository_file.test"]
		if !ok {
			return fmt.Errorf("Did not find a repo definition in the TF state")
		}

		fileID := gitFile.Primary.ID
		comps := strings.Split(fileID, "/")
		repoID := comps[0]
		file := comps[1]

		ctx := context.Background()
		r, err := clients.GitReposClient.GetItemContent(ctx, git.GetItemContentArgs{
			RepositoryId: &repoID,
			Path:         &file,
		})
		if err != nil {
			return err
		}

		buf := new(bytes.Buffer)
		if _, err = buf.ReadFrom(r); err != nil {
			return err
		}

		if buf.String() != expectedContent {
			return fmt.Errorf("Unexpected git file content: %v", buf.String())
		}

		return nil
	}
}

// hclGitRepositoryFileBasic creates a git repository file in the shared fixture project.
func hclGitRepositoryFileBasic(repoName, branch, file, content string) string {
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

resource "betterado_git_repository_file" "test" {
  repository_id = betterado_git_repository.test.id
  branch        = %[3]q
  file          = %[4]q
  content       = %[5]q
}
`, SharedFixtureProjectName, repoName, branch, file, content)
}

func hclGitRepositoryFileComplete(repoName, branch, file, content string) string {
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

resource "betterado_git_repository_file" "test" {
  repository_id   = betterado_git_repository.test.id
  branch          = %[3]q
  file            = %[4]q
  content         = %[5]q
  author_name     = "author"
  author_email    = "auhtor@test.com"
  committer_name  = "comitter"
  committer_email = "committer@test.com"
}
`, SharedFixtureProjectName, repoName, branch, file, content)
}

func hclGitRepositoryFileAuthorEmailPolicy(repoName, branch, file, content string) string {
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

resource "betterado_repository_policy_author_email_pattern" "test" {
  project_id            = data.betterado_project.test.id
  enabled               = true
  blocking              = true
  author_email_patterns = ["auhtor@test.com"]
  repository_ids        = [betterado_git_repository.test.id]
}

resource "betterado_git_repository_file" "test" {
  repository_id   = betterado_git_repository.test.id
  branch          = %[3]q
  file            = %[4]q
  content         = %[5]q
  author_name     = "author"
  author_email    = "auhtor@test.com"
  committer_name  = "comitter"
  committer_email = "committer@test.com"
  depends_on      = [betterado_repository_policy_author_email_pattern.test]
}
`, SharedFixtureProjectName, repoName, branch, file, content)
}

func hclGitRepositoryFileWithoutFile(repoName string) string {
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
}`, SharedFixtureProjectName, repoName)
}

// checkGitRepoFileDestroyed asserts the repository holding the file is gone: the
// file lives and dies with it, so the lookup is by repository.
func checkGitRepoFileDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkGitRepoFileDestroyed: build client: %v", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_git_repository" {
			continue
		}
		repoID := rs.Primary.ID
		err := testutils.EventuallyGone(func() error {
			_, err := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{RepositoryId: &repoID})
			if err == nil {
				return fmt.Errorf("repository %s still exists", repoID)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}
