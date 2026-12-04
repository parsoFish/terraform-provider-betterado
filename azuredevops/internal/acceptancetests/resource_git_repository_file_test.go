package acceptancetests

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestAccGitRepoFile_basic(t *testing.T) {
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

// checkGitRepoFileComputed asserts every computed attribute of the file resource
// against the service, and records the item the service returned as live evidence.
func checkGitRepoFileComputed(node, file string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("Resource node not found: %s", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkGitRepoFileComputed: build client: %v", err)
		}
		repoID := rs.Primary.Attributes["repository_id"]
		branch := strings.TrimPrefix(rs.Primary.Attributes["branch"], "refs/heads/")
		item, err := clients.GitReposClient.GetItem(context.Background(), git.GetItemArgs{
			RepositoryId:           &repoID,
			Path:                   &file,
			IncludeContentMetadata: converter.Bool(true),
			LatestProcessedChange:  converter.Bool(true),
			VersionDescriptor:      &git.GitVersionDescriptor{Version: &branch, VersionType: &git.GitVersionTypeValues.Branch},
		})
		if err != nil {
			return err
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git-repository-file",
			fmt.Sprintf("%s/_apis/git/repositories/%s/items?path=%s&includeContentMetadata=true&latestProcessedChange=true", orgURL, repoID, file), item)

		want := gitRepoFileItemWant(item)
		for k, v := range want {
			if got := rs.Primary.Attributes[k]; got != v {
				return fmt.Errorf("%s: state has %q, the service has %q", k, got, v)
			}
		}
		for _, k := range []string{"commit_id", "last_change_commit_id", "author_date", "committer_date", "author_image_url", "committer_image_url", "content_metadata.content_type"} {
			if rs.Primary.Attributes[k] == "" {
				return fmt.Errorf("%s is not set", k)
			}
		}
		if rs.Primary.Attributes["git_object_type"] != "blob" || rs.Primary.Attributes["is_folder"] != "false" || rs.Primary.Attributes["is_symlink"] != "false" {
			return fmt.Errorf("unexpected item facts: %v", rs.Primary.Attributes)
		}
		return nil
	}
}

func checkGitRepoFileBytes(expected []byte) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := readGitRepoFileBytes(s)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, expected) {
			return fmt.Errorf("unexpected git file bytes: % x", got)
		}
		return nil
	}
}

func checkGitRepoFileNonEmpty() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := readGitRepoFileBytes(s)
		if err != nil {
			return err
		}
		if len(got) == 0 {
			return fmt.Errorf("the template produced an empty file")
		}
		return nil
	}
}

func readGitRepoFileBytes(s *terraform.State) ([]byte, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %v", err)
	}
	gitFile, ok := s.RootModule().Resources["betterado_git_repository_file.test"]
	if !ok {
		return nil, fmt.Errorf("Did not find a repo file definition in the TF state")
	}
	repoID, file := gitFile.Primary.Attributes["repository_id"], gitFile.Primary.Attributes["file"]
	r, err := clients.GitReposClient.GetItemContent(context.Background(), git.GetItemContentArgs{RepositoryId: &repoID, Path: &file})
	if err != nil {
		return nil, err
	}
	defer r.Close()
	buf := new(bytes.Buffer)
	if _, err = buf.ReadFrom(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// deleteGitRepoFileOutsideTerraform pushes a commit that removes the file, the
// way a person would, to prove Terraform copes with the file vanishing.
func deleteGitRepoFileOutsideTerraform(t *testing.T, repoName, branch, file string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	ctx := context.Background()
	repo, err := clients.GitReposClient.GetRepository(ctx, git.GetRepositoryArgs{
		RepositoryId: &repoName,
		Project:      converter.String(SharedFixtureProjectName),
	})
	if err != nil {
		t.Fatalf("get repository %s: %v", repoName, err)
	}
	short := strings.TrimPrefix(branch, "refs/heads/")
	commits, err := clients.GitReposClient.GetCommits(ctx, git.GetCommitsArgs{
		RepositoryId: converter.String(repo.Id.String()),
		Top:          converter.Int(1),
		SearchCriteria: &git.GitQueryCommitsCriteria{
			ItemVersion: &git.GitVersionDescriptor{Version: &short},
		},
	})
	if err != nil || commits == nil || len(*commits) == 0 {
		t.Fatalf("get head of %s: %v", branch, err)
	}
	_, err = clients.GitReposClient.CreatePush(ctx, git.CreatePushArgs{
		RepositoryId: converter.String(repo.Id.String()),
		Push: &git.GitPush{
			RefUpdates: &[]git.GitRefUpdate{{Name: &branch, OldObjectId: (*commits)[0].CommitId}},
			Commits: &[]git.GitCommitRef{{
				Comment: converter.String("remove " + file + " outside terraform"),
				Changes: &[]interface{}{git.GitChange{
					ChangeType: &git.VersionControlChangeTypeValues.Delete,
					Item:       git.GitItem{Path: &file},
				}},
			}},
		},
	})
	if err != nil {
		t.Fatalf("remove %s from %s: %v", file, repoName, err)
	}
}

func hclGitRepositoryFileHeader(repoName string) string {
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
`, SharedFixtureProjectName, repoName)
}

func hclGitRepositoryFileBase64(repoName, branch, file string, content []byte) string {
	return hclGitRepositoryFileHeader(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_file" "test" {
  repository_id  = betterado_git_repository.test.id
  branch         = %[1]q
  file           = %[2]q
  content_base64 = %[3]q
}
`, branch, file, base64.StdEncoding.EncodeToString(content))
}

func hclGitRepositoryFileTemplate(repoName, branch, file, templateName, templateType string) string {
	return hclGitRepositoryFileHeader(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_file" "test" {
  repository_id = betterado_git_repository.test.id
  branch        = %[1]q
  file          = %[2]q
  content_template = {
    name = %[3]q
    type = %[4]q
  }
}
`, branch, file, templateName, templateType)
}

func hclGitRepositoryFileBothContents(repoName string) string {
	return hclGitRepositoryFileHeader(repoName) + `
resource "betterado_git_repository_file" "test" {
  repository_id  = betterado_git_repository.test.id
  file           = "foo.txt"
  content        = "bar"
  content_base64 = "YmFy"
}
`
}

func hclGitRepositoryFileNoContent(repoName string) string {
	return hclGitRepositoryFileHeader(repoName) + `
resource "betterado_git_repository_file" "test" {
  repository_id = betterado_git_repository.test.id
  file          = "foo.txt"
}
`
}

func hclGitRepositoryFileBadBase64(repoName string) string {
	return hclGitRepositoryFileHeader(repoName) + `
resource "betterado_git_repository_file" "test" {
  repository_id  = betterado_git_repository.test.id
  file           = "foo.txt"
  content_base64 = "not base64!"
}
`
}

// gitRepoFileItemWant maps what the service returned for an item to the state
// attribute values the resource must hold. Absent fields are left out, so a field
// the service does not return is not asserted.
func gitRepoFileItemWant(item *git.GitItem) map[string]string {
	want := map[string]string{}
	if item.ObjectId != nil {
		want["object_id"] = *item.ObjectId
	}
	if item.GitObjectType != nil {
		want["git_object_type"] = string(*item.GitObjectType)
	}
	if item.IsFolder != nil {
		want["is_folder"] = fmt.Sprintf("%t", *item.IsFolder)
	}
	if item.IsSymLink != nil {
		want["is_symlink"] = fmt.Sprintf("%t", *item.IsSymLink)
	}
	if m := item.ContentMetadata; m != nil {
		if m.IsBinary != nil {
			want["content_metadata.is_binary"] = fmt.Sprintf("%t", *m.IsBinary)
		}
		if m.FileName != nil {
			want["content_metadata.file_name"] = *m.FileName
		}
	}
	if item.LatestProcessedChange != nil && item.LatestProcessedChange.CommitId != nil {
		want["last_change_commit_id"] = *item.LatestProcessedChange.CommitId
	}
	return want
}
