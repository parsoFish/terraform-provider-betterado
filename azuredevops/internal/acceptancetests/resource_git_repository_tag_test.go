//go:build (all || resource_git_repository_tag) && !exclude_resource_git_repository_tag

package acceptancetests

import (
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

const gitTagTestResNode = "betterado_git_repository_tag.test"

func TestAccGitRepositoryTag_lightweight(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tagName := "v" + testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitTagDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepoTagLightweight(repoName, tagName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitTagTestResNode, "name", tagName),
					resource.TestCheckResourceAttrPair(gitTagTestResNode, "target_commit_id", "betterado_git_repository_branch.base", "last_commit_id"),
					resource.TestCheckResourceAttrPair(gitTagTestResNode, "object_id", "betterado_git_repository_branch.base", "last_commit_id"),
					resource.TestCheckResourceAttrPair(gitTagTestResNode, "peeled_object_id", "betterado_git_repository_branch.base", "last_commit_id"),
					resource.TestCheckNoResourceAttr(gitTagTestResNode, "annotated_tag.message"),
					resource.TestCheckNoResourceAttr(gitTagTestResNode, "tagged_date"),
					checkGitTagLive(gitTagTestResNode, ""),
				),
			},
			{
				Config:             hclGitRepoTagLightweight(repoName, tagName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitTagTestResNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: gitTagImportID,
			},
			{
				// The tag is removed, the repository stays: the delete must have removed the ref itself.
				Config: hclGitRepoTagWithoutTag(repoName),
				Check:  checkGitTagRemoved("betterado_git_repository.test", tagName),
			},
		},
	})
}

func TestAccGitRepositoryTag_annotated(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tagName := "v" + testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitTagDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepoTagAnnotated(repoName, tagName, "first release", "Release Bot", "release-bot@example.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitTagTestResNode, "name", tagName),
					resource.TestCheckResourceAttr(gitTagTestResNode, "annotated_tag.message", "first release"),
					resource.TestCheckResourceAttr(gitTagTestResNode, "annotated_tag.tagger_name", "Release Bot"),
					resource.TestCheckResourceAttr(gitTagTestResNode, "annotated_tag.tagger_email", "release-bot@example.test"),
					resource.TestCheckResourceAttrPair(gitTagTestResNode, "target_commit_id", "betterado_git_repository_branch.base", "last_commit_id"),
					resource.TestCheckResourceAttrPair(gitTagTestResNode, "peeled_object_id", "betterado_git_repository_branch.base", "last_commit_id"),
					resource.TestCheckResourceAttrSet(gitTagTestResNode, "object_id"),
					resource.TestCheckResourceAttrSet(gitTagTestResNode, "tagged_date"),
					checkGitTagNotCommit(gitTagTestResNode),
					checkGitTagLive(gitTagTestResNode, "first release"),
				),
			},
			{
				Config:             hclGitRepoTagAnnotated(repoName, tagName, "first release", "Release Bot", "release-bot@example.test"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitRepoTagAnnotated(repoName, tagName, "second release", "Release Bot", "release-bot@example.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitTagTestResNode, "annotated_tag.message", "second release"),
					checkGitTagLive(gitTagTestResNode, "second release"),
				),
			},
			{
				ResourceName:      gitTagTestResNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: gitTagImportID,
			},
		},
	})
}

func TestAccGitRepositoryTag_serviceRecordedTagger(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tagName := "v" + testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitTagDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepoTagAnnotatedMessageOnly(repoName, tagName, "no tagger given"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitTagTestResNode, "annotated_tag.message", "no tagger given"),
					resource.TestCheckResourceAttrSet(gitTagTestResNode, "annotated_tag.tagger_name"),
					resource.TestCheckResourceAttrSet(gitTagTestResNode, "tagged_date"),
				),
			},
			{
				Config:             hclGitRepoTagAnnotatedMessageOnly(repoName, tagName, "no tagger given"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepositoryTag_invalidName(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclGitRepoTagLightweight(repoName, "refs/tags/v1"),
				ExpectError: regexp.MustCompile(`without the refs/tags/ prefix`),
			},
		},
	})
}

func gitTagImportID(s *terraform.State) (string, error) {
	res, ok := s.RootModule().Resources[gitTagTestResNode]
	if !ok {
		return "", fmt.Errorf("%s not found in state", gitTagTestResNode)
	}
	return res.Primary.Attributes["repository_id"] + ":" + res.Primary.Attributes["name"], nil
}

// gitTagLiveRef reads refs/tags/<name> of a repository straight from the API; nil when there is none.
func gitTagLiveRef(repoID, name string) (*git.GitRef, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building direct client: %w", err)
	}
	refs, err := clients.GitReposClient.GetRefs(clients.Ctx, git.GetRefsArgs{
		RepositoryId: &repoID,
		Filter:       converter.String("tags/" + name),
		PeelTags:     converter.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	for i := range refs.Value {
		if refs.Value[i].Name != nil && *refs.Value[i].Name == "refs/tags/"+name {
			return &refs.Value[i], nil
		}
	}
	return nil, nil
}

// checkGitTagLive reads the tag behind a resource node from the API and asserts what the state claims. A non-empty
// message asserts the annotated tag object as well.
func checkGitTagLive(node, wantMessage string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		repoID, name := res.Primary.Attributes["repository_id"], res.Primary.Attributes["name"]
		ref, err := gitTagLiveRef(repoID, name)
		if err != nil {
			return fmt.Errorf("reading tag %s of %s: %w", name, repoID, err)
		}
		if ref == nil {
			return fmt.Errorf("tag %s does not exist in repository %s", name, repoID)
		}
		if got := *ref.ObjectId; got != res.Primary.Attributes["object_id"] {
			return fmt.Errorf("object id: API %s, state %s", got, res.Primary.Attributes["object_id"])
		}
		if wantMessage == "" {
			if ref.PeeledObjectId != nil {
				return fmt.Errorf("tag %s should be lightweight, the API peels it to %s", name, *ref.PeeledObjectId)
			}
			return nil
		}
		if ref.PeeledObjectId == nil || *ref.PeeledObjectId != res.Primary.Attributes["target_commit_id"] {
			return fmt.Errorf("tag %s should peel to %s, API says %v", name, res.Primary.Attributes["target_commit_id"], ref.PeeledObjectId)
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		repo, err := clients.GitReposClient.GetRepository(clients.Ctx, git.GetRepositoryArgs{RepositoryId: &repoID})
		if err != nil {
			return fmt.Errorf("reading repository %s: %w", repoID, err)
		}
		projectID := repo.Project.Id.String()
		tag, err := clients.GitReposClient.GetAnnotatedTag(clients.Ctx, git.GetAnnotatedTagArgs{
			Project: &projectID, RepositoryId: &repoID, ObjectId: ref.ObjectId,
		})
		if err != nil {
			return fmt.Errorf("reading annotated tag %s: %w", *ref.ObjectId, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git-repository-tag",
			fmt.Sprintf("%s/%s/_apis/git/repositories/%s/annotatedtags/%s?api-version=7.1-preview.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, repoID, *ref.ObjectId), tag)
		if tag.Message == nil || strings.TrimSpace(*tag.Message) != wantMessage {
			return fmt.Errorf("annotated tag message: API %v, want %q", tag.Message, wantMessage)
		}
		if want := res.Primary.Attributes["annotated_tag.tagger_name"]; tag.TaggedBy == nil || tag.TaggedBy.Name == nil || *tag.TaggedBy.Name != want {
			return fmt.Errorf("tagger name: API %+v, state %q", tag.TaggedBy, want)
		}
		if want := res.Primary.Attributes["annotated_tag.tagger_email"]; tag.TaggedBy == nil || tag.TaggedBy.Email == nil || *tag.TaggedBy.Email != want {
			return fmt.Errorf("tagger email: API %+v, state %q", tag.TaggedBy, want)
		}
		return nil
	}
}

// checkGitTagNotCommit asserts an annotated tag has its own object id, distinct from the commit it points at.
func checkGitTagNotCommit(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		if res.Primary.Attributes["object_id"] == res.Primary.Attributes["peeled_object_id"] {
			return fmt.Errorf("an annotated tag must not share its object id with the commit: %s", res.Primary.Attributes["object_id"])
		}
		return nil
	}
}

// checkGitTagRemoved asserts the tag ref no longer exists in the repository behind repoNode.
func checkGitTagRemoved(repoNode, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[repoNode]
		if !ok {
			return fmt.Errorf("%s not found in state", repoNode)
		}
		return testutils.EventuallyGone(func() error {
			ref, err := gitTagLiveRef(res.Primary.ID, name)
			if err != nil {
				return err
			}
			if ref != nil {
				return fmt.Errorf("tag %s should have been deleted", name)
			}
			return nil
		})
	}
}

func checkGitTagDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_repository_tag" {
			continue
		}
		repoID, name := res.Primary.Attributes["repository_id"], res.Primary.Attributes["name"]
		err := testutils.EventuallyGone(func() error {
			ref, err := gitTagLiveRef(repoID, name)
			if err != nil {
				if utils.ResponseWasNotFound(err) { // the repository went away with the configuration
					return nil
				}
				return err
			}
			if ref != nil {
				return fmt.Errorf("tag %s of repository %s should not exist", name, repoID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func hclGitRepoTagBase(repoName string) string {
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

resource "betterado_git_repository_branch" "base" {
  repository_id = betterado_git_repository.test.id
  name          = "base-%[2]s"
  ref_branch    = "master"
}
`, SharedFixtureProjectName, repoName)
}

func hclGitRepoTagWithoutTag(repoName string) string {
	return hclGitRepoTagBase(repoName)
}

func hclGitRepoTagLightweight(repoName, tagName string) string {
	return hclGitRepoTagBase(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_tag" "test" {
  repository_id    = betterado_git_repository.test.id
  name             = "%s"
  target_commit_id = betterado_git_repository_branch.base.last_commit_id
}
`, tagName)
}

func hclGitRepoTagAnnotated(repoName, tagName, message, taggerName, taggerEmail string) string {
	return hclGitRepoTagBase(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_tag" "test" {
  repository_id    = betterado_git_repository.test.id
  name             = "%s"
  target_commit_id = betterado_git_repository_branch.base.last_commit_id
  annotated_tag = {
    message      = "%s"
    tagger_name  = "%s"
    tagger_email = "%s"
  }
}
`, tagName, message, taggerName, taggerEmail)
}

func hclGitRepoTagAnnotatedMessageOnly(repoName, tagName, message string) string {
	return hclGitRepoTagBase(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_tag" "test" {
  repository_id    = betterado_git_repository.test.id
  name             = "%s"
  target_commit_id = betterado_git_repository_branch.base.last_commit_id
  annotated_tag = {
    message = "%s"
  }
}
`, tagName, message)
}
