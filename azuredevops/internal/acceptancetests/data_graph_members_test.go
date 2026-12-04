//go:build (all || data_graph_members) && !exclude_data_graph_members

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/graphmembers"
)

const (
	graphMembersScopedNode = "data.betterado_graph_members.scoped"
	graphMembersOneNode    = "data.betterado_graph_members.one"
	graphMembersBatchNode  = "data.betterado_graph_members.batch"
	graphMembersTypedNode  = "data.betterado_graph_members.typed"
	graphMembersSvcNode    = "data.betterado_graph_members.svc"
)

// graphMembersItemAttr reads attribute attr of the member whose descriptor is
// descriptor from a members set in the flat state, wherever the set put it.
func graphMembersItemAttr(attrs map[string]string, descriptor, attr string) (string, bool) {
	for k, v := range attrs {
		if !strings.HasPrefix(k, "members.") || !strings.HasSuffix(k, ".descriptor") || v != descriptor {
			continue
		}
		val, ok := attrs[strings.TrimSuffix(k, "descriptor")+attr]
		return val, ok
	}
	return "", false
}

// graphMembersFirstDescriptor returns the first member descriptor of a node.
func graphMembersFirstDescriptor(s *terraform.State, node string) (string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return "", fmt.Errorf("%s not in state", node)
	}
	for k, v := range rs.Primary.Attributes {
		if strings.HasPrefix(k, "members.") && strings.HasSuffix(k, ".descriptor") && v != "" {
			return v, nil
		}
	}
	return "", fmt.Errorf("%s holds no member descriptor", node)
}

// graphMembersCheckReadBack compares the member read through the scoped list,
// the single read and the batch lookup with what the API serves, field by
// field, and captures the live response once.
func graphMembersCheckReadBack() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		descriptor, err := graphMembersFirstDescriptor(s, graphMembersScopedNode)
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		live, err := clients.GraphMembersClient.GetMember(clients.Ctx, &graphmembers.GetMemberArgs{MemberDescriptor: &descriptor})
		if err != nil {
			return fmt.Errorf("reading member from the API: %w", err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vssps := strings.Replace(orgURL, "://dev.azure.com/", "://vssps.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-graph-members",
			fmt.Sprintf("%s/_apis/graph/Members/%s?api-version=7.1-preview.2", vssps, descriptor), live)

		want := map[string]string{}
		put := func(k string, v *string) {
			if v != nil {
				want[k] = *v
			}
		}
		put("descriptor", live.Descriptor)
		put("display_name", live.DisplayName)
		put("origin", live.Origin)
		put("origin_id", live.OriginId)
		put("subject_kind", live.SubjectKind)
		put("domain", live.Domain)
		put("mail_address", live.MailAddress)
		put("principal_name", live.PrincipalName)
		put("legacy_descriptor", live.LegacyDescriptor)
		put("directory_alias", live.DirectoryAlias)
		put("meta_type", live.MetaType)
		if live.IsDeletedInOrigin != nil {
			want["is_deleted_in_origin"] = fmt.Sprintf("%t", *live.IsDeletedInOrigin)
		}
		for _, node := range []string{graphMembersScopedNode, graphMembersOneNode, graphMembersBatchNode} {
			attrs := s.RootModule().Resources[node].Primary.Attributes
			for k, v := range want {
				got, ok := graphMembersItemAttr(attrs, descriptor, k)
				if !ok || got != v {
					return fmt.Errorf("%s: member %s attribute %s: state %q (present %t), API %q", node, descriptor, k, got, ok, v)
				}
			}
			if live.Descriptor == nil || *live.Descriptor != descriptor {
				return fmt.Errorf("API returned a different member than asked for")
			}
		}
		return nil
	}
}

func TestAccGraphMembers_DataSource_scopeSingleAndBatch(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGraphMembersScoped(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(graphMembersScopedNode, "members.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					resource.TestCheckResourceAttr(graphMembersOneNode, "members.#", "1"),
					resource.TestCheckResourceAttr(graphMembersBatchNode, "members.#", "1"),
					resource.TestCheckResourceAttrSet(graphMembersScopedNode, "id"),
					resource.TestCheckResourceAttrPair(graphMembersOneNode, "id", graphMembersOneNode, "descriptor"),
					graphMembersCheckReadBack(),
				),
			},
			{
				Config:             hclGraphMembersScoped(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// An update step: narrow the scoped list to a subject type the scope holds
				// and add a descriptor the service cannot resolve to the batch.
				Config: hclGraphMembersScopedTyped(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(graphMembersTypedNode, "members.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					resource.TestCheckResourceAttr(graphMembersBatchNode, "members.#", "1"),
				),
			},
		},
	})
}

func TestAccGraphMembers_DataSource_subjectTypes(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGraphMembersSubjectTypes(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(graphMembersSvcNode, "members.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					resource.TestCheckResourceAttrSet(graphMembersSvcNode, "id"),
				),
			},
			{
				Config:             hclGraphMembersSubjectTypes(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclGraphMembersScopeBase() string {
	return `
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}

data "betterado_descriptor" "scope" {
  storage_key = data.betterado_project.project.id
}

data "betterado_graph_members" "scoped" {
  scope_descriptor = data.betterado_descriptor.scope.descriptor
}
`
}

func hclGraphMembersScoped() string {
	return hclGraphMembersScopeBase() + `
data "betterado_graph_members" "one" {
  descriptor = tolist(data.betterado_graph_members.scoped.members)[0].descriptor
}

data "betterado_graph_members" "batch" {
  descriptors = [tolist(data.betterado_graph_members.scoped.members)[0].descriptor]
}
`
}

func hclGraphMembersScopedTyped() string {
	return hclGraphMembersScopeBase() + `
data "betterado_graph_members" "typed" {
  scope_descriptor = data.betterado_descriptor.scope.descriptor
  subject_types    = [tolist(data.betterado_graph_members.scoped.members)[0].origin]
}

data "betterado_graph_members" "one" {
  descriptor = tolist(data.betterado_graph_members.scoped.members)[0].descriptor
}

data "betterado_graph_members" "batch" {
  descriptors = [tolist(data.betterado_graph_members.scoped.members)[0].descriptor, "svc.not-a-real-descriptor"]
}
`
}

func hclGraphMembersSubjectTypes() string {
	return `
data "betterado_graph_members" "svc" {
  subject_types = ["svc"]
}
`
}
