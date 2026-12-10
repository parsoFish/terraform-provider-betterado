//go:build (all || data_git_repository_blob) && !exclude_data_git_repository_blob

package acceptancetests

import (
	"context"
	"crypto/sha1" //nolint:gosec // a git object ID is a SHA-1, not a security measure
	"encoding/hex"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const gitBlobNode = "data.betterado_git_repository_blob.test"

// gitBlobSHA1 is the SHA-1 git computes over a file: of a header with the size, then the content.
func gitBlobSHA1(content string) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(content), content))) //nolint:gosec // see the import
	return hex.EncodeToString(sum[:])
}

// TestAccDataSourceGitRepositoryBlob_basic reads the metadata of the blob of a committed file, looked up by
// the SHA-1 git computes over it.
func TestAccDataSourceGitRepositoryBlob_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	sha := gitBlobSHA1(gitPRStatusFixtureFileContent)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitBlob(repoName, sha),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitBlobNode, "sha1", sha),
					resource.TestCheckResourceAttr(gitBlobNode, "object_id", sha),
					resource.TestCheckResourceAttr(gitBlobNode, "size", strconv.Itoa(len(gitPRStatusFixtureFileContent))),
					resource.TestCheckResourceAttrSet(gitBlobNode, "id"),
					checkGitBlobAgainstTheService(sha),
				),
			},
			{
				Config:             hclGitBlob(repoName, sha),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitBlobAgainstTheService reads the blob straight from the API and compares it.
func checkGitBlobAgainstTheService(sha string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[gitBlobNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitBlobNode)
		}
		attrs := ds.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		blob, err := clients.GitReposClient.GetBlob(context.Background(), git.GetBlobArgs{
			Project:      converter.String(attrs["project_id"]),
			RepositoryId: converter.String(attrs["repository_id"]),
			Sha1:         converter.String(sha),
		})
		if err != nil {
			return fmt.Errorf("reading the blob: %w", err)
		}
		if blob == nil || blob.ObjectId == nil || *blob.ObjectId != attrs["object_id"] || blob.Size == nil || strconv.FormatUint(*blob.Size, 10) != attrs["size"] {
			return fmt.Errorf("the service has blob %v, the data source %s with size %s", blob, attrs["object_id"], attrs["size"])
		}
		url := gitPRStatusFixtureEvidenceURL(attrs["project_id"], attrs["repository_id"], "blobs/"+sha+"?api-version=7.1")
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_repository_blob", url, blob)
		return nil
	}
}

// hclGitBlob is the repository of the fixture with a read of the blob of its committed file.
func hclGitBlob(repoName, sha string) string {
	return gitPRStatusFixtureRepoHCL(repoName) + fmt.Sprintf(`
data "betterado_git_repository_blob" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  sha1          = %[1]q
  depends_on    = [betterado_git_repository_file.change]
}
`, sha)
}
