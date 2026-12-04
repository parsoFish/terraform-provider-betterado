package acceptancetests

import (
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestAccGitRepositoryFile_DataSource(t *testing.T) {
	tfNode := "data.betterado_git_repository_file.test"

	repoName := testutils.GenerateResourceName()
	branch := "refs/heads/master"
	file := "foo.txt"
	content := "bar"
	commitMessage := "first commit"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		CheckDestroy:              checkGitRepoFileDestroyed,
		PreventPostDestroyRefresh: true,
		Steps: []resource.TestStep{
			{
				Config: hclDataRepositoryFile(repoName, branch, file, content, commitMessage, file),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "content", content),
					resource.TestCheckResourceAttr(tfNode, "content_base64", base64.StdEncoding.EncodeToString([]byte(content))),
					resource.TestCheckResourceAttr(tfNode, "last_commit_message", commitMessage),
					checkGitRepositoryFileDataFacts(tfNode, file),
					// the data source reads what the resource wrote
					resource.TestCheckResourceAttrPair(tfNode, "commit_id", "betterado_git_repository_file.test", "commit_id"),
					resource.TestCheckResourceAttrPair(tfNode, "object_id", "betterado_git_repository_file.test", "object_id"),
					resource.TestCheckResourceAttrPair(tfNode, "last_change_commit_id", "betterado_git_repository_file.test", "last_change_commit_id"),
					resource.TestCheckResourceAttrPair(tfNode, "author_name", "betterado_git_repository_file.test", "author_name"),
					resource.TestCheckResourceAttrPair(tfNode, "committer_email", "betterado_git_repository_file.test", "committer_email"),
					resource.TestCheckResourceAttrPair(tfNode, "author_date", "betterado_git_repository_file.test", "author_date"),
					resource.TestCheckResourceAttrPair(tfNode, "content_metadata.file_name", "betterado_git_repository_file.test", "content_metadata.file_name"),
				),
			},
			{
				Config:             hclDataRepositoryFile(repoName, branch, file, content, commitMessage, file),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepositoryFile_DataSource_notExist(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branch := "refs/heads/master"
	file := "foo.txt"
	content := "bar"
	commitMessage := "first commit"
	not_exists_file := "not_exists.txt"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		PreventPostDestroyRefresh: true,
		Steps: []resource.TestStep{
			{
				Config: hclDataRepositoryFile(repoName, branch, file, content, commitMessage, not_exists_file),
				// The CLI wraps the error text at its terminal width, so tokens are separated by \s+.
				ExpectError: regexp.MustCompile(fmt.Sprintf(`(?s)Item\s+not\s+found.*repositoryID:\s+[A-Za-z0-9-]+,\s+branch:\s+%s,\s+file:\s+%s`, regexp.QuoteMeta(strings.Split(branch, "/")[2]), regexp.QuoteMeta(not_exists_file))),
			},
		},
	})
}

// TestAccGitRepositoryFile_DataSource_pinnedToACommit reads a file at the commit that
// wrote it after two later commits moved the branch head, plus a binary file.
func TestAccGitRepositoryFile_DataSource_pinnedToACommit(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	pinned := "data.betterado_git_repository_file.pinned"
	head := "data.betterado_git_repository_file.head"
	bin := "data.betterado_git_repository_file.binary"
	blob := []byte{0x89, 'P', 'N', 'G', 0x00, 0xff, 0xfe, 0x01}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		CheckDestroy:              checkGitRepoFileDestroyed,
		PreventPostDestroyRefresh: true,
		Steps: []resource.TestStep{
			{
				Config: hclDataRepositoryFilePinned(repoName, "first", blob),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pinned, "content", "first"),
					resource.TestCheckResourceAttrPair(pinned, "commit_id", "betterado_git_repository_file.text", "last_change_commit_id"),
					resource.TestCheckResourceAttrPair(pinned, "last_change_commit_id", "betterado_git_repository_file.text", "last_change_commit_id"),
					resource.TestCheckResourceAttrPair(head, "commit_id", "betterado_git_repository_file.binary", "last_change_commit_id"),
					checkGitRepositoryFileDataAttrsDiffer(pinned, head, "commit_id"),
					resource.TestCheckResourceAttr(bin, "content_base64", base64.StdEncoding.EncodeToString(blob)),
					resource.TestCheckNoResourceAttr(bin, "content"),
					resource.TestCheckResourceAttr(bin, "content_metadata.is_binary", "true"),
				),
			},
		},
	})
}

func checkGitRepositoryFileDataAttrsDiffer(a, b, attr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ra, okA := s.RootModule().Resources[a]
		rb, okB := s.RootModule().Resources[b]
		if !okA || !okB {
			return fmt.Errorf("missing %s or %s in state", a, b)
		}
		if ra.Primary.Attributes[attr] == "" || ra.Primary.Attributes[attr] == rb.Primary.Attributes[attr] {
			return fmt.Errorf("%s of %s and %s should differ, both %q", attr, a, b, ra.Primary.Attributes[attr])
		}
		return nil
	}
}

func TestAccGitRepositoryFile_DataSource_exactlyOneVersion(t *testing.T) {
	cfg := func(extra string) string {
		return fmt.Sprintf(`
data "betterado_git_repository_file" "test" {
  repository_id = "00000000-0000-0000-0000-000000000000"
  file          = "foo.txt"
%s
}
`, extra)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(""), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Combination`)},
			{Config: cfg(`branch = "refs/heads/master"
tag = "v1"`), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Combination`)},
			{Config: cfg(`branch = "refs/heads/master"
commit_id = "0123456789abcdef0123456789abcdef01234567"`), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Combination`)},
		},
	})
}

// checkGitRepositoryFileDataFacts compares the data source with the service's own answer
// for the item and records it as live evidence.
func checkGitRepositoryFileDataFacts(node, file string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("Resource node not found: %s", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkGitRepositoryFileDataFacts: build client: %v", err)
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
		_ = testutils.CaptureLiveEvidence("acceptance-data-git-repository-file",
			fmt.Sprintf("%s/_apis/git/repositories/%s/items?path=%s&includeContentMetadata=true&latestProcessedChange=true", orgURL, repoID, file), item)

		want := gitRepoFileItemWant(item)
		if item.CommitId != nil {
			want["commit_id"] = *item.CommitId
		}
		for k, v := range want {
			if got := rs.Primary.Attributes[k]; got != v {
				return fmt.Errorf("%s: state has %q, the service has %q", k, got, v)
			}
		}
		for _, k := range []string{"author_name", "author_email", "author_date", "committer_name", "committer_email", "committer_date", "content_metadata.content_type"} {
			if rs.Primary.Attributes[k] == "" {
				return fmt.Errorf("%s is not set", k)
			}
		}
		return nil
	}
}

func hclDataRepositoryFilePinned(repoName, content string, blob []byte) string {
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

resource "betterado_git_repository_file" "text" {
  repository_id = betterado_git_repository.test.id
  file          = "foo.txt"
  content       = %[3]q
}

resource "betterado_git_repository_file" "other" {
  repository_id = betterado_git_repository.test.id
  file          = "other.txt"
  content       = "other"
  depends_on    = [betterado_git_repository_file.text]
}

resource "betterado_git_repository_file" "binary" {
  repository_id  = betterado_git_repository.test.id
  file           = "blob.bin"
  content_base64 = %[4]q
  depends_on     = [betterado_git_repository_file.other]
}

data "betterado_git_repository_file" "pinned" {
  repository_id = betterado_git_repository.test.id
  commit_id     = betterado_git_repository_file.text.last_change_commit_id
  file          = "foo.txt"
}

data "betterado_git_repository_file" "head" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/master"
  file          = "blob.bin"
  depends_on    = [betterado_git_repository_file.binary]
}

data "betterado_git_repository_file" "binary" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/master"
  file          = "blob.bin"
  depends_on    = [betterado_git_repository_file.binary]
}
`, SharedFixtureProjectName, repoName, content, base64.StdEncoding.EncodeToString(blob))
}

// hclDataRepositoryFile creates a git repo and file in the shared fixture project.
// Uses SharedFixtureProjectName so no new ADO project is created (org at 1000-project cap).
func hclDataRepositoryFile(repoName, branch, rfile, content, commitMessage, dfile string) string {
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
  repository_id  = betterado_git_repository.test.id
  branch         = %[3]q
  file           = %[4]q
  content        = %[5]q
  commit_message = %[6]q
}

data "betterado_git_repository_file" "test" {
  repository_id = betterado_git_repository.test.id
  branch        = %[3]q
  file          = %[7]q
  depends_on    = [betterado_git_repository_file.test]
}

`, SharedFixtureProjectName, repoName, branch, rfile, content, commitMessage, dfile)
}
