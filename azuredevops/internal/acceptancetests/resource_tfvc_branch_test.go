//go:build (all || resource_tfvc_branch) && !exclude_resource_tfvc_branch

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// The branch tests need a project with TFVC version control and an existing
// branch to branch from. The organisation's projects are Git, and a TFVC project
// cannot be created while the organisation is at its project cap, so the test
// runs only against a TFVC project and branch the operator names.
const (
	tfvcBranchProjectEnv = "AZDO_TEST_TFVC_PROJECT"
	tfvcBranchSourceEnv  = "AZDO_TEST_TFVC_SOURCE_BRANCH"
)

func tfvcBranchRequirePrerequisites(t *testing.T) (project, source string) {
	t.Helper()
	project, source = os.Getenv(tfvcBranchProjectEnv), os.Getenv(tfvcBranchSourceEnv)
	if project == "" || source == "" {
		t.Skipf("needs an existing TFVC project and a branch in it: %s and %s not set", tfvcBranchProjectEnv, tfvcBranchSourceEnv)
	}
	if !strings.HasPrefix(source, "$/") {
		t.Fatalf("%s must be a TFVC server path such as $/Project/Main, got %q", tfvcBranchSourceEnv, source)
	}
	return project, source
}

func tfvcBranchClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

func hclTfvcBranch(project, source, branchPath, comment string) string {
	if comment == "" {
		return fmt.Sprintf(`
resource "betterado_tfvc_branch" "test" {
  project_id  = %q
  path        = %q
  source_path = %q
}
`, project, branchPath, source)
	}
	return fmt.Sprintf(`
resource "betterado_tfvc_branch" "test" {
  project_id  = %q
  path        = %q
  source_path = %q
  comment     = %q
}
`, project, branchPath, source, comment)
}

func checkTfvcBranchLive(node, branchPath string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		clients, err := tfvcBranchClient()
		if err != nil {
			return err
		}
		project := rs.Primary.Attributes["project_id"]
		parent := true
		branch, err := clients.TfvcClient.GetBranch(context.Background(), tfvc.GetBranchArgs{Path: &branchPath, Project: &project, IncludeParent: &parent})
		if err != nil {
			return fmt.Errorf("reading branch %s: %w", branchPath, err)
		}
		if branch == nil || branch.Path == nil || *branch.Path != branchPath {
			return fmt.Errorf("the service does not serve branch %s", branchPath)
		}
		url := fmt.Sprintf("%s/%s/_apis/tfvc/branches?path=%s&includeParent=true&api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project, branchPath)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-tfvc-branch", url, branch)
		return nil
	}
}

func checkTfvcBranchDestroyed(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_tfvc_branch" {
			continue
		}
		branchPath, project := rs.Primary.Attributes["path"], rs.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			clients, err := tfvcBranchClient()
			if err != nil {
				return err
			}
			branch, err := clients.TfvcClient.GetBranch(context.Background(), tfvc.GetBranchArgs{Path: &branchPath, Project: &project})
			if err != nil {
				return nil // not served any more
			}
			if branch != nil && branch.IsDeleted != nil && *branch.IsDeleted {
				return nil
			}
			return fmt.Errorf("branch %s is still served after destroy", branchPath)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func TestAccTfvcBranch_basic(t *testing.T) {
	project, source := tfvcBranchRequirePrerequisites(t)
	branchPath := "$/" + project + "/" + testutils.GenerateResourceName()
	tf := "betterado_tfvc_branch.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTfvcBranchDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTfvcBranch(project, source, branchPath, "created by the acceptance test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", branchPath),
					resource.TestCheckResourceAttr(tf, "path", branchPath),
					resource.TestCheckResourceAttr(tf, "source_path", source),
					resource.TestCheckResourceAttr(tf, "parent_path", source),
					resource.TestMatchResourceAttr(tf, "changeset_id", regexp.MustCompile(`^[1-9]\d*$`)),
					resource.TestCheckResourceAttrSet(tf, "created_date"),
					resource.TestCheckResourceAttrSet(tf, "owner"),
					checkTfvcBranchLive(tf, branchPath),
				),
			},
			{
				Config:             hclTfvcBranch(project, source, branchPath, "created by the acceptance test"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// The comment is the only argument that updates in place.
			{
				Config: hclTfvcBranch(project, source, branchPath, "a new comment"),
				Check:  resource.TestCheckResourceAttr(tf, "comment", "a new comment"),
			},
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"comment", "project_id", "changeset_id"},
			},
		},
	})
}

func TestAccTfvcBranch_validation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclTfvcBranch("Contoso", "$/Contoso/Main", "Contoso/Release", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid TFVC server path`),
			},
			{
				Config:      hclTfvcBranch("Contoso", "Contoso/Main", "$/Contoso/Release", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid TFVC server path`),
			},
		},
	})
}
