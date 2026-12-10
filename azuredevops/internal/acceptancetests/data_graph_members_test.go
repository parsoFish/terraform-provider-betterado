//go:build (all || data_graph_members) && !exclude_data_graph_members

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/graphmembers"
)

const (
	graphMembersScopedNode = "data.betterado_graph_members.scoped"
	graphMembersOneNode    = "data.betterado_graph_members.one"
	graphMembersTypedNode  = "data.betterado_graph_members.typed"
	graphMembersMsaNode    = "data.betterado_graph_members.msa"
	graphMembersAadNode    = "data.betterado_graph_members.aad"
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
// and the single read with what the API serves, field by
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
		live, err := clients.GraphMembersClient.GetMember(context.Background(), &graphmembers.GetMemberArgs{MemberDescriptor: &descriptor})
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
		for _, node := range []string{graphMembersScopedNode, graphMembersOneNode} {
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

func TestAccGraphMembers_DataSource_scopeAndSingle(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGraphMembersScoped(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(graphMembersScopedNode, "members.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
					resource.TestCheckResourceAttr(graphMembersOneNode, "members.#", "1"),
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
				// An update step: narrow the scoped list to the subject type the scope holds.
				Config: hclGraphMembersScopedTyped(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(graphMembersTypedNode, "members.#", regexp.MustCompile(`^[1-9][0-9]*$`)),
				),
			},
		},
	})
}

// TestAccGraphMembers_DataSource_unscopedList reads the organization-wide list
// narrowed to one subject type. An unfiltered read returns thousands of service
// identities and takes minutes in state handling, so the test filters.
func TestAccGraphMembers_DataSource_unscopedList(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGraphMembersUnscoped(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(graphMembersMsaNode, "id"),
					resource.TestCheckResourceAttrSet(graphMembersMsaNode, "members.#"),
				),
			},
			{
				Config:             hclGraphMembersUnscoped(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccGraphMembers_DataSource_aadMember reads an Entra-backed member and
// asserts the AAD-only fields (directory_alias, meta_type, is_deleted_in_origin)
// against the API. It needs an AAD-backed organization and the descriptor of an
// existing member of it.
func TestAccGraphMembers_DataSource_aadMember(t *testing.T) {
	descriptor := os.Getenv("AZDO_TEST_AAD_MEMBER_DESCRIPTOR")
	if descriptor == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_MEMBER_DESCRIPTOR not set")
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_TEST_AAD_MEMBER_DESCRIPTOR"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_graph_members" "aad" {
  descriptor = %q
}
`, descriptor),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(graphMembersAadNode, "members.#", "1"),
					graphMembersCheckAadFields(graphMembersAadNode, descriptor),
				),
			},
			{
				Config: fmt.Sprintf(`
data "betterado_graph_members" "aad" {
  descriptor = %q
}
`, descriptor),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// graphMembersCheckAadFields compares the AAD-only fields of a state member
// with the API.
func graphMembersCheckAadFields(node, descriptor string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		live, err := clients.GraphMembersClient.GetMember(context.Background(), &graphmembers.GetMemberArgs{MemberDescriptor: &descriptor})
		if err != nil {
			return fmt.Errorf("reading member from the API: %w", err)
		}
		attrs := s.RootModule().Resources[node].Primary.Attributes
		check := func(attr string, want *string) error {
			got, ok := graphMembersItemAttr(attrs, descriptor, attr)
			if want == nil {
				if ok && got != "" {
					return fmt.Errorf("%s: state %q, API has none", attr, got)
				}
				return nil
			}
			if !ok || got != *want {
				return fmt.Errorf("%s: state %q (present %t), API %q", attr, got, ok, *want)
			}
			return nil
		}
		if err := check("directory_alias", live.DirectoryAlias); err != nil {
			return err
		}
		if err := check("meta_type", live.MetaType); err != nil {
			return err
		}
		var deleted *string
		if live.IsDeletedInOrigin != nil {
			v := fmt.Sprintf("%t", *live.IsDeletedInOrigin)
			deleted = &v
		}
		return check("is_deleted_in_origin", deleted)
	}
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
`
}

func hclGraphMembersUnscoped() string {
	return `
data "betterado_graph_members" "msa" {
  subject_types = ["msa"]
}
`
}
