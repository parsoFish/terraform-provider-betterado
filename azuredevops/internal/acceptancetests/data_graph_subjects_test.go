//go:build (all || data_graph_subjects) && !exclude_data_graph_subjects

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccGraphSubjectsDataSource_search searches the built-in organisation
// groups by prefix with every input filter, then changes the query. It only
// reads.
func TestAccGraphSubjectsDataSource_search(t *testing.T) {
	groups := "data.betterado_graph_subjects.groups"
	scoped := "data.betterado_graph_subjects.scoped"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGraphSubjectsSearch("Project Collection", "Contributors"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groups, "query", "Project Collection"),
					resource.TestCheckResourceAttr(groups, "subject_kind.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(groups, "subjects.*", map[string]string{
						"display_name": "Project Collection Administrators",
						"subject_kind": "group",
					}),
					resource.TestCheckResourceAttrPair(scoped, "scope_descriptor", "data.betterado_descriptor.project", "descriptor"),
					resource.TestCheckTypeSetElemNestedAttrs(scoped, "subjects.*", map[string]string{
						"display_name": "Contributors",
						"subject_kind": "group",
					}),
					checkGraphSubjectsReadBack(groups),
					checkGraphSubjectsOnlyKind(groups, "group"),
				),
			},
			{
				Config:             hclGraphSubjectsSearch("Project Collection", "Contributors"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// An update step: another query.
			{
				Config: hclGraphSubjectsSearch("Project Collection Admin", "Readers"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groups, "query", "Project Collection Admin"),
					resource.TestCheckTypeSetElemNestedAttrs(groups, "subjects.*", map[string]string{
						"display_name": "Project Collection Administrators",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(scoped, "subjects.*", map[string]string{
						"display_name": "Readers",
					}),
					checkGraphSubjectsReadBack(groups),
				),
			},
		},
	})
}

// TestAccGraphSubjectsDataSource_userKind holds the subject_kind filter: a
// query restricted to users returns no group.
func TestAccGraphSubjectsDataSource_userKind(t *testing.T) {
	node := "data.betterado_graph_subjects.users"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_graph_subjects" "users" {
  query        = "Project Collection"
  subject_kind = ["User"]
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "subjects.#"),
					checkGraphSubjectsOnlyKind(node, "user"),
				),
			},
		},
	})
}

func hclGraphSubjectsSearch(orgQuery, projectQuery string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
data "betterado_descriptor" "project" {
  storage_key = data.betterado_project.shared.id
}

data "betterado_graph_subjects" "groups" {
  query        = %q
  subject_kind = ["Group"]
}

data "betterado_graph_subjects" "scoped" {
  query            = %q
  scope_descriptor = data.betterado_descriptor.project.descriptor
  subject_kind     = ["Group"]
}
`, orgQuery, projectQuery)
}

// checkGraphSubjectsReadBack repeats the search against the service and compares
// the number of subjects with the data source.
func checkGraphSubjectsReadBack(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		query := res.Primary.Attributes["query"]
		kinds := []string{"Group"}
		got, err := clients.GraphClient.QuerySubjects(context.Background(), graph.QuerySubjectsArgs{
			SubjectQuery: &graph.GraphSubjectQuery{Query: &query, SubjectKind: &kinds},
		})
		if err != nil || got == nil {
			return fmt.Errorf("searching subjects for %q: %v", query, err)
		}
		inState, err := strconv.Atoi(res.Primary.Attributes["subjects.#"])
		if err != nil {
			return fmt.Errorf("subjects.# of %s: %w", tfNode, err)
		}
		if inState != len(*got) {
			return fmt.Errorf("%s holds %d subjects, the service returns %d", tfNode, inState, len(*got))
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/graph/subjectquery?api-version=7.1-preview.1"
		_ = testutils.CaptureLiveEvidence("acceptance-data-graph-subjects", url, got)
		return nil
	}
}

// checkGraphSubjectsOnlyKind asserts every subject in the data source is of one kind.
func checkGraphSubjectsOnlyKind(tfNode, kind string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		for key, value := range res.Primary.Attributes {
			if strings.HasPrefix(key, "subjects.") && strings.HasSuffix(key, ".subject_kind") && !strings.EqualFold(value, kind) {
				return fmt.Errorf("%s: %s is %q, want only %q", tfNode, key, value, kind)
			}
		}
		return nil
	}
}
