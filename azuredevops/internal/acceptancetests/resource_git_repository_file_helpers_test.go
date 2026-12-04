package acceptancetests

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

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
