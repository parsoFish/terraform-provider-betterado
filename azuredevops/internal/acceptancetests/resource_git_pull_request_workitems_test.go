//go:build (all || resource_git_pull_request) && !exclude_resource_git_pull_request

package acceptancetests

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGitPullRequest_workItems links work items to a pull request, replaces them, adds a second
// one and unlinks them all again.
func TestAccGitPullRequest_workItems(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	first, second := testutils.GenerateResourceName(), testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestWorkItems(repoName, first, second, "[tonumber(betterado_workitem.first.id)]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "work_item_ids.#", "1"),
					checkGitPullRequestLiveWorkItems("betterado_workitem.first"),
				),
			},
			{
				Config:             hclGitPullRequestWorkItems(repoName, first, second, "[tonumber(betterado_workitem.first.id)]"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPullRequestWorkItems(repoName, first, second, "[tonumber(betterado_workitem.second.id)]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "work_item_ids.#", "1"),
					checkGitPullRequestLiveWorkItems("betterado_workitem.second"),
				),
			},
			{
				Config: hclGitPullRequestWorkItems(repoName, first, second,
					"[tonumber(betterado_workitem.first.id), tonumber(betterado_workitem.second.id)]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "work_item_ids.#", "2"),
					checkGitPullRequestLiveWorkItems("betterado_workitem.first", "betterado_workitem.second"),
				),
			},
			{
				ResourceName:      gitPullRequestNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclGitPullRequestWorkItems(repoName, first, second, "[]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "work_item_ids.#", "0"),
					checkGitPullRequestLiveWorkItems(),
				),
			},
		},
	})
}

// checkGitPullRequestLiveWorkItems asserts the work items linked to the pull request, as the service
// reports them, are exactly the given work item resources.
func checkGitPullRequestLiveWorkItems(workItemNodes ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestNode)
		}
		id, err := strconv.Atoi(res.Primary.Attributes["pull_request_id"])
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		refs, err := clients.GitReposClient.GetPullRequestWorkItemRefs(context.Background(), git.GetPullRequestWorkItemRefsArgs{
			Project:       converter.String(res.Primary.Attributes["project_id"]),
			RepositoryId:  converter.String(res.Primary.Attributes["repository_id"]),
			PullRequestId: converter.Int(id),
		})
		if err != nil {
			return fmt.Errorf("reading the live work item references: %w", err)
		}
		got := []string{}
		for _, ref := range *refs {
			got = append(got, *ref.Id)
		}
		want := []string{}
		for _, node := range workItemNodes {
			wi, ok := s.RootModule().Resources[node]
			if !ok {
				return fmt.Errorf("%s not found in the state", node)
			}
			want = append(want, wi.Primary.ID)
		}
		sort.Strings(got)
		sort.Strings(want)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("live work items %v, want %v", got, want)
		}
		return nil
	}
}

// hclGitPullRequestWorkItems is a pull request in a project that holds two work items.
func hclGitPullRequestWorkItems(repoName, first, second, ids string) string {
	return hclGitPullRequestBase(repoName) + fmt.Sprintf(`
resource "betterado_workitem" "first" {
  project_id = data.betterado_project.test.id
  title      = %[1]q
  type       = "Task"
}

resource "betterado_workitem" "second" {
  project_id = data.betterado_project.test.id
  title      = %[2]q
  type       = "Task"
}
`, first, second) + hclGitPullRequestResource("  title = \"Work items\"\n  work_item_ids = "+ids+"\n")
}
