//go:build (all || resource_project_tags) && !exclude_resource_project_tags

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// buildTestClient creates an AggregatedClient from environment variables.
// Used by framework-based tests that cannot call testutils.GetCheckClient().
func buildTestClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// TestAccProjectTags_basic operates on the betterado-standing-demo fixture project
// so that it references the standing-demo project GUID.
func TestAccProjectTags_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	clearProjectTagsTestNames(t, projectID)

	tfNode := "betterado_project_tags.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectTagsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectTagsFixture(projectID, []string{"tag1", "tag2"}),
				Check: resource.ComposeTestCheckFunc(
					CheckProjectTagsExist(),
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "tags.0", "tag1"),
					resource.TestCheckResourceAttr(tfNode, "tags.1", "tag2"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclProjectTagsFixture(projectID, []string{"tag1", "tag2"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by project id.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Clean up: remove tags from the fixture project.
				Config: hclProjectTagsFixture(projectID, []string{}),
			},
		},
	})
}

// TestAccProjectTags_update runs on the fixture project, like every project tags
// test: a project of its own would count against the organisation's project cap.
// The tests share the fixture's tag set, so they run serially.
func TestAccProjectTags_update(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	clearProjectTagsTestNames(t, projectID)

	tfNode := "betterado_project_tags.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectTagsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectTagsBasic(projectID),
				Check: resource.ComposeTestCheckFunc(
					CheckProjectTagsExist(),
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "tags.0", "tag1"),
					resource.TestCheckResourceAttr(tfNode, "tags.1", "tag2"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclProjectTagsBasic(projectID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclProjectTagsUpdate(projectID),
				Check: resource.ComposeTestCheckFunc(
					CheckProjectTagsExist(),
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "tags.0", "tag1"),
					resource.TestCheckResourceAttr(tfNode, "tags.1", "tag3"),
				),
			},
			// Import by project id.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccProjectTags_refusesOtherTags creates the resource on a project that holds a tag the
// configuration does not name: nothing is written, and the tag is named.
func TestAccProjectTags_refusesOtherTags(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	clearProjectTagsTestNames(t, projectID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectTagsDestroyed,
		Steps: []resource.TestStep{
			{Config: hclProjectTagsBasic(projectID)},
			{
				Config: hclProjectTagsBasic(projectID) + fmt.Sprintf(`
resource "betterado_project_tags" "other" {
  project_id = %q
  tags       = ["tag1"]
  depends_on = [betterado_project_tags.test]
}
`, projectID),
				ExpectError: regexp.MustCompile(`also\s+has:\s+tag2`),
			},
		},
	})
}

func TestAccProjectTags_requiresImportError(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	clearProjectTagsTestNames(t, projectID)

	tfNode := "betterado_project_tags.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectTagsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectTagsBasic(projectID),
				Check: resource.ComposeTestCheckFunc(
					CheckProjectTagsExist(),
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
				),
			},
			{
				Config: hclProjectTagsImport(projectID),
				Check: resource.ComposeTestCheckFunc(
					CheckProjectTagsExist(),
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "tags.0", "tag1"),
					resource.TestCheckResourceAttr(tfNode, "tags.1", "tag2"),
				),
			},
		},
	})
}

// projectTagsTestNames are the tags the project tags tests set on the fixture project.
var projectTagsTestNames = []string{"tag1", "tag2", "tag3", "alpha", "beta"}

// clearProjectTagsTestNames removes the tests' own tags from the fixture project, now and when
// the test ends, so that a run that was killed or failed does not fail every later one. A tag
// of any other name is not the tests' to remove: it fails the test, which names it.
func clearProjectTagsTestNames(t *testing.T, projectID string) {
	t.Helper()
	const prefix = "Microsoft.TeamFoundation.Project.Tag."
	id, err := uuid.Parse(projectID)
	if err != nil {
		t.Fatalf("parsing the project id: %v", err)
	}
	clients, err := buildTestClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	clearTags := func() error {
		return retry.Until(context.Background(), retry.Options{
			What: "the fixture project to hold no test tag", Interval: 2 * time.Second, Stable: 2,
		}, func(ctx context.Context) (bool, error) {
			props, err := clients.CoreClient.GetProjectProperties(ctx, core.GetProjectPropertiesArgs{ProjectId: &id, Keys: &[]string{prefix + "*"}})
			if err != nil || props == nil || len(*props) == 0 {
				return err == nil, err
			}
			ops := []webapi.JsonPatchOperation{}
			for _, p := range *props {
				name := strings.TrimPrefix(*p.Name, prefix)
				if !slices.Contains(projectTagsTestNames, name) {
					return false, fmt.Errorf("the fixture project has the tag %q, which no test sets", name)
				}
				t.Logf("removing the tag %q an earlier test left on the fixture project", name)
				ops = append(ops, webapi.JsonPatchOperation{Op: &webapi.OperationValues.Remove, Path: converter.String("/" + *p.Name)})
			}
			return false, clients.CoreClient.SetProjectProperties(ctx, core.SetProjectPropertiesArgs{ProjectId: &id, PatchDocument: &ops})
		})
	}
	if err := clearTags(); err != nil {
		t.Fatalf("clearing the fixture project's test tags: %v", err)
	}
	t.Cleanup(func() {
		if err := clearTags(); err != nil {
			t.Errorf("clearing the fixture project's test tags: %v", err)
		}
	})
}

func checkProjectTagsDestroyed(s *terraform.State) error {
	clients, err := buildTestClient()
	if err != nil {
		return fmt.Errorf("checkProjectTagsDestroyed: build client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_project_tags" {
			continue
		}
		id := res.Primary.ID
		projectID, err := uuid.Parse(id)
		if err != nil {
			return err
		}

		err = testutils.EventuallyGone(func() error {
			tags, err := clients.CoreClient.GetProjectProperties(context.Background(), core.GetProjectPropertiesArgs{
				ProjectId: &projectID,
				Keys:      &[]string{"Microsoft.TeamFoundation.Project.Tag.*"},
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("Get project Tags (Project ID: %s). Error: %+v", id, err)
			}
			if tags != nil && len(*tags) != 0 {
				return fmt.Errorf("Project Tags (Project ID: %s) should not exist", id)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func CheckProjectTagsExist() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_project_tags.test"]
		if !ok {
			return fmt.Errorf("Did not find a `betterado_project_tags` in the TF state")
		}

		clients, err := buildTestClient()
		if err != nil {
			return fmt.Errorf("CheckProjectTagsExist: build client: %v", err)
		}
		id := res.Primary.ID
		projectID, err := uuid.Parse(id)
		if err != nil {
			return err
		}

		_, err = clients.CoreClient.GetProjectProperties(context.Background(), core.GetProjectPropertiesArgs{
			ProjectId: &projectID,
			Keys:      &[]string{"Microsoft.TeamFoundation.Project.Tag.*"},
		})
		if err != nil {
			return fmt.Errorf("Project Tags with Project ( Project ID=%s ) not found!. Error=%v", id, err)
		}
		return nil
	}
}

func hclProjectTagsBasic(projectID string) string {
	return hclProjectTagsFixture(projectID, []string{"tag1", "tag2"})
}

func hclProjectTagsUpdate(projectID string) string {
	return hclProjectTagsFixture(projectID, []string{"tag1", "tag3"})
}

// hclProjectTagsImport adds a second resource over the same project's tags.
func hclProjectTagsImport(projectID string) string {
	return fmt.Sprintf(`
%s

resource "betterado_project_tags" "import" {
  project_id = betterado_project_tags.test.project_id
  tags       = betterado_project_tags.test.tags
}
`, hclProjectTagsBasic(projectID))
}

// hclProjectTagsFixture sets tags on the betterado-standing-demo fixture project
// without creating a new project.
func hclProjectTagsFixture(projectID string, tags []string) string {
	tagsHCL := "["
	for i, tag := range tags {
		if i > 0 {
			tagsHCL += ", "
		}
		tagsHCL += fmt.Sprintf("%q", tag)
	}
	tagsHCL += "]"
	return fmt.Sprintf(`
resource "betterado_project_tags" "test" {
  project_id = %q
  tags       = %s
}
`, projectID, tagsHCL)
}
