//go:build (all || resource_repository_policy_author_email_pattern || data_repository_policy_author_email_pattern) && !exclude_resource_repository_policy_author_email_pattern && !exclude_data_repository_policy_author_email_pattern

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccRepositoryPolicyAuthorEmailPatternsDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "data.betterado_repository_policy_author_email_pattern.test"
	res := "betterado_repository_policy_author_email_pattern.test"
	config := hclRepoPolicyAuthorEmail(projectID, repoName, `["*@example.com", "*@example.org"]`, false) + fmt.Sprintf(`
data "betterado_repository_policy_author_email_pattern" "test" {
  project_id = %q
  id         = betterado_repository_policy_author_email_pattern.test.id
}
`, projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyAuthorEmailDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", res, "id"),
					resource.TestCheckResourceAttrPair(node, "revision", res, "revision"),
					resource.TestCheckResourceAttrPair(node, "created_by", res, "created_by"),
					resource.TestCheckResourceAttrPair(node, "created_date", res, "created_date"),
					resource.TestCheckResourceAttrPair(node, "repository_ids.0", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(node, "repository_ids.#", "1"),
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "author_email_patterns.#", "2"),
					resource.TestCheckResourceAttr(node, "author_email_patterns.0", "*@example.com"),
					resource.TestCheckResourceAttr(node, "author_email_patterns.1", "*@example.org"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccRepositoryPolicyAuthorEmailPatternsDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_repository_policy_author_email_pattern" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}
