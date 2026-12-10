//go:build (all || resource_wiki_attachment) && !exclude_resource_wiki_attachment

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func getWikiAttachmentDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// wikiAttachmentBytes returns the stored bytes of the attachment named by the
// resource at tfNode, read through the git items API of the wiki's repository.
func wikiAttachmentBytes(clients *client.AggregatedClient, wikiNode, attNode string, s *terraform.State) ([]byte, error) {
	wikiRes, ok := s.RootModule().Resources[wikiNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", wikiNode)
	}
	attRes, ok := s.RootModule().Resources[attNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", attNode)
	}
	return readAttachmentFile(clients, wikiRes.Primary.Attributes["repository_id"], attRes.Primary.Attributes["path"], attRes.Primary.Attributes["version"])
}

func readAttachmentFile(clients *client.AggregatedClient, repoID, path, branch string) ([]byte, error) {
	stream, err := clients.GitReposClient.GetItemContent(context.Background(), git.GetItemContentArgs{
		RepositoryId: converter.String(repoID),
		Path:         converter.String(path),
		VersionDescriptor: &git.GitVersionDescriptor{
			Version:     converter.String(branch),
			VersionType: &git.GitVersionTypeValues.Branch,
		},
		Download: converter.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	return io.ReadAll(stream)
}

// checkWikiAttachmentStored asserts, by reading the wiki repository directly,
// that the attachment holds the expected bytes.
func checkWikiAttachmentStored(wikiNode, attNode string, want []byte) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getWikiAttachmentDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		got, err := wikiAttachmentBytes(clients, wikiNode, attNode, s)
		if err != nil {
			return fmt.Errorf("reading the attachment back from the wiki repository: %w", err)
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("stored attachment is %q, want %q", got, want)
		}

		// Capture the live GET once per resource type (best-effort).
		attRes := s.RootModule().Resources[attNode]
		wikiRes := s.RootModule().Resources[wikiNode]
		repoID := wikiRes.Primary.Attributes["repository_id"]
		item, itemErr := clients.GitReposClient.GetItem(context.Background(), git.GetItemArgs{
			RepositoryId: converter.String(repoID),
			Path:         converter.String(attRes.Primary.Attributes["path"]),
			VersionDescriptor: &git.GitVersionDescriptor{
				Version:     converter.String(attRes.Primary.Attributes["version"]),
				VersionType: &git.GitVersionTypeValues.Branch,
			},
		})
		if itemErr == nil {
			url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/items?path=%s&api-version=7.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attRes.Primary.Attributes["project_id"], repoID, attRes.Primary.Attributes["path"])
			_ = testutils.CaptureLiveEvidence("acceptance-resource-wiki-attachment", url, item)
		}
		return nil
	}
}

// checkWikiAttachmentFileGone asserts the attachment file no longer exists in
// the wiki's repository: the Delete of the resource removed it.
func checkWikiAttachmentFileGone(repoID, path, branch string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getWikiAttachmentDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		_, err = readAttachmentFile(clients, repoID, path, branch)
		if err == nil {
			return fmt.Errorf("attachment %s still exists in repository %s after the resource was removed", path, repoID)
		}
		if !utils.ResponseWasNotFound(err) {
			return fmt.Errorf("unexpected error looking for the removed attachment: %w", err)
		}
		return nil
	}
}

// checkWikiAttachmentDestroyed queries the API after the whole configuration
// is destroyed: the wiki must be gone (or disabled), and when it is still
// there the attachment must not be.
func checkWikiAttachmentDestroyed(s *terraform.State) error {
	clients, err := getWikiAttachmentDirectClient()
	if err != nil {
		return fmt.Errorf("building ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_wiki_attachment" {
			continue
		}
		wiki, err := clients.WikiClient.GetWiki(context.Background(), azwiki.GetWikiArgs{
			WikiIdentifier: converter.String(res.Primary.Attributes["wiki_id"]),
			Project:        converter.String(res.Primary.Attributes["project_id"]),
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				continue
			}
			return fmt.Errorf("looking up the wiki of the attachment: %w", err)
		}
		if wiki.RepositoryId == nil || (wiki.IsDisabled != nil && *wiki.IsDisabled) {
			continue
		}
		if _, err := readAttachmentFile(clients, wiki.RepositoryId.String(), res.Primary.Attributes["path"], res.Primary.Attributes["version"]); err == nil {
			return fmt.Errorf("attachment %s still exists after destroy", res.Primary.Attributes["path"])
		} else if !utils.ResponseWasNotFound(err) {
			return fmt.Errorf("unexpected error looking for the destroyed attachment: %w", err)
		}
	}
	return nil
}

func TestAccWikiAttachment_basic(t *testing.T) {
	branchName := testutils.GenerateResourceName()
	wikiName := testutils.GenerateResourceName()
	attName := testutils.GenerateResourceName() + ".png"
	tf := "betterado_wiki_attachment.test"

	// The stored path is recorded while the attachment exists so the last step
	// can look for exactly that file after the resource is removed.
	var storedPath string
	recordPath := func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tf]
		if !ok {
			return fmt.Errorf("%s not found in state", tf)
		}
		storedPath = res.Primary.Attributes["path"]
		return nil
	}

	first := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x00, 0xff, 0xfe}
	second := []byte("second revision of the attachment\n")
	firstB64 := base64.StdEncoding.EncodeToString(first)
	secondB64 := base64.StdEncoding.EncodeToString(second)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWikiAttachmentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWikiAttachment(wikiName, branchName, attName, firstB64),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "project_id", "betterado_wiki.test", "project_id"),
					resource.TestCheckResourceAttrPair(tf, "wiki_id", "betterado_wiki.test", "id"),
					resource.TestCheckResourceAttr(tf, "name", attName),
					resource.TestCheckResourceAttr(tf, "content", firstB64),
					resource.TestCheckResourceAttr(tf, "version", branchName),
					resource.TestCheckResourceAttrSet(tf, "path"),
					resource.TestCheckResourceAttrSet(tf, "etag"),
					checkWikiAttachmentStored("betterado_wiki.test", tf, first),
					recordPath,
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclWikiAttachment(wikiName, branchName, attName, firstB64),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Changing the content replaces the attachment.
			{
				Config: hclWikiAttachment(wikiName, branchName, attName, secondB64),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "content", secondB64),
					checkWikiAttachmentStored("betterado_wiki.test", tf, second),
				),
			},
			{
				Config:             hclWikiAttachment(wikiName, branchName, attName, secondB64),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tf]
					if !ok {
						return "", fmt.Errorf("%s not found in state", tf)
					}
					a := res.Primary.Attributes
					return a["project_id"] + "/" + a["wiki_id"] + "/" + a["name"], nil
				},
			},
			// Removing the resource removes the file from the wiki repository.
			{
				Config: hclWikiBranchCodeWiki(wikiName, branchName),
				Check: func(s *terraform.State) error {
					wikiRes, ok := s.RootModule().Resources["betterado_wiki.test"]
					if !ok {
						return fmt.Errorf("betterado_wiki.test not found in state")
					}
					if !strings.HasSuffix(storedPath, "/.attachments/"+attName) {
						return fmt.Errorf("recorded attachment path %q does not name %s", storedPath, attName)
					}
					return checkWikiAttachmentFileGone(wikiRes.Primary.Attributes["repository_id"], storedPath, branchName)(s)
				},
			},
		},
	})
}

func hclWikiAttachment(wikiName, branchName, attName, contentB64 string) string {
	return hclWikiBranchCodeWiki(wikiName, branchName) + fmt.Sprintf(`
resource "betterado_wiki_attachment" "test" {
  project_id = data.betterado_project.fixture.id
  wiki_id    = betterado_wiki.test.id
  name       = %[1]q
  content    = %[2]q
  version    = betterado_git_repository_branch.test.name
}
`, attName, contentB64)
}
