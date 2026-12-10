//go:build (all || data_graph_subject) && !exclude_data_graph_subject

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const graphSubjectDataNode = "data.betterado_graph_subject.test"

// TestAccGraphSubjectDataSource_batch resolves the descriptors of a group the
// test creates and of a built-in project group in one batch, asserts every
// subject attribute against the service's own lookup, then narrows the batch.
func TestAccGraphSubjectDataSource_batch(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGraphSubjectBatch(groupName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(graphSubjectDataNode, "id"),
					resource.TestCheckResourceAttr(graphSubjectDataNode, "descriptors.#", "2"),
					resource.TestCheckResourceAttr(graphSubjectDataNode, "subjects.%", "2"),
					checkGraphSubjectNewGroup(groupName),
					checkGraphSubjectMatchesAPI(graphSubjectDataNode),
				),
			},
			{
				Config:             hclGraphSubjectBatch(groupName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// update: narrow the batch to the created group alone
				Config: hclGraphSubjectBatch(groupName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(graphSubjectDataNode, "descriptors.#", "1"),
					resource.TestCheckResourceAttr(graphSubjectDataNode, "subjects.%", "1"),
					checkGraphSubjectNewGroup(groupName),
					checkGraphSubjectMatchesAPI(graphSubjectDataNode),
				),
			},
		},
	})
}

// TestAccGraphSubjectDataSource_scope resolves a project scope descriptor, a
// subject kind other than a group, and asserts it against the service's lookup.
func TestAccGraphSubjectDataSource_scope(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGraphSubjectScope(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(graphSubjectDataNode, "subjects.%", "1"),
					resource.TestCheckResourceAttr(graphSubjectDataNode, "descriptors.#", "1"),
					checkGraphSubjectScopeKind(),
					checkGraphSubjectMatchesAPI(graphSubjectDataNode),
				),
			},
			{
				Config:             hclGraphSubjectScope(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclGraphSubjectScope() string {
	return hclGroupSharedProject() + `
data "betterado_descriptor" "project" {
  storage_key = data.betterado_project.shared.id
}

data "betterado_graph_subject" "test" {
  descriptors = [data.betterado_descriptor.project.descriptor]
}
`
}

func checkGraphSubjectScopeKind() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["data.betterado_descriptor.project"]
		if !ok {
			return fmt.Errorf("not found: data.betterado_descriptor.project")
		}
		prefix := fmt.Sprintf("subjects.%s.", res.Primary.Attributes["descriptor"])
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(graphSubjectDataNode, prefix+"subject_kind", "scope"),
			resource.TestCheckResourceAttr(graphSubjectDataNode, prefix+"display_name", SharedFixtureProjectName),
		)(s)
	}
}

// TestAccGraphSubjectDataSource_unknownDescriptor asserts a descriptor the
// service cannot resolve is an error, not an empty result.
func TestAccGraphSubjectDataSource_unknownDescriptor(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_graph_subject" "test" {
  descriptors = ["vssgp.does-not-exist"]
}`,
				ExpectError: regexp.MustCompile(`Descriptor not resolved|Read error`),
			},
		},
	})
}

func hclGraphSubjectBatch(groupName string, withBuiltin bool) string {
	descriptors := "betterado_group.test.descriptor"
	if withBuiltin {
		descriptors += ", data.betterado_group.readers.descriptor"
	}
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.shared.id
  name       = "Readers"
}

data "betterado_graph_subject" "test" {
  descriptors = [%s]
}
`, groupName, descriptors)
}

// checkGraphSubjectNewGroup asserts the created group resolves to itself.
func checkGraphSubjectNewGroup(groupName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		grp, ok := s.RootModule().Resources["betterado_group.test"]
		if !ok {
			return fmt.Errorf("not found: betterado_group.test")
		}
		prefix := fmt.Sprintf("subjects.%s.", grp.Primary.Attributes["descriptor"])
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(graphSubjectDataNode, prefix+"descriptor", grp.Primary.Attributes["descriptor"]),
			resource.TestCheckResourceAttr(graphSubjectDataNode, prefix+"display_name", groupName),
			resource.TestCheckResourceAttr(graphSubjectDataNode, prefix+"subject_kind", "group"),
			resource.TestCheckResourceAttrSet(graphSubjectDataNode, prefix+"origin"),
			resource.TestCheckResourceAttrSet(graphSubjectDataNode, prefix+"origin_id"),
		)(s)
	}
}

// checkGraphSubjectMatchesAPI compares every subject in state with what the
// service's lookup reports for the same descriptor.
func checkGraphSubjectMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("not found: %s", tfNode)
		}
		clients, err := groupLiveClient()
		if err != nil {
			return err
		}
		var keys []graph.GraphSubjectLookupKey
		for k, v := range res.Primary.Attributes {
			if strings.HasPrefix(k, "descriptors.") && k != "descriptors.#" {
				keys = append(keys, graph.GraphSubjectLookupKey{Descriptor: converter.String(v)})
			}
		}
		found, err := clients.GraphClient.LookupSubjects(context.Background(), graph.LookupSubjectsArgs{
			SubjectLookup: &graph.GraphSubjectLookup{LookupKeys: &keys},
		})
		if err != nil {
			return err
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-graph_subject",
			fmt.Sprintf("%s/_apis/graph/subjectlookup?api-version=7.1-preview.1", orgURL), found)

		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		for _, key := range keys {
			d := *key.Descriptor
			subj, present := (*found)[d]
			if !present {
				return fmt.Errorf("%s: the API did not resolve %s", tfNode, d)
			}
			want := map[string]string{
				"descriptor":        str(subj.Descriptor),
				"display_name":      str(subj.DisplayName),
				"origin":            str(subj.Origin),
				"origin_id":         str(subj.OriginId),
				"subject_kind":      str(subj.SubjectKind),
				"legacy_descriptor": str(subj.LegacyDescriptor),
			}
			for attr, v := range want {
				if got := res.Primary.Attributes["subjects."+d+"."+attr]; got != v {
					return fmt.Errorf("%s: subjects[%s].%s is %q, the API reports %q", tfNode, d, attr, got, v)
				}
			}
		}
		return nil
	}
}
