//go:build (all || resource_group) && !exclude_resource_group

package acceptancetests

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const groupNode = "betterado_group.test"

// ── tests ─────────────────────────────────────────────────────────────────────

func TestAccGroupResource_basic(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupBasic(groupName),
				Check: resource.ComposeTestCheckFunc(
					checkGroupLive(groupNode, func(g *graph.GraphGroup) error {
						return expectStr("displayName", groupName, g.DisplayName)
					}),
					resource.TestCheckResourceAttr(groupNode, "display_name", groupName),
					resource.TestCheckResourceAttrSet(groupNode, "scope"),
					resource.TestCheckResourceAttrSet(groupNode, "group_id"),
					resource.TestCheckResourceAttrSet(groupNode, "descriptor"),
					resource.TestCheckResourceAttr(groupNode, "is_deleted", "false"),
					resource.TestCheckNoResourceAttr(groupNode, "member_of.#"),
					captureGroupEvidence(groupNode),
				),
			},
			{
				Config:             hclGroupBasic(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccGroupResource_update(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	groupNameUpdate := groupName + "update"
	var firstDescriptor string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupDescribed(groupName, "first description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "display_name", groupName),
					resource.TestCheckResourceAttr(groupNode, "description", "first description"),
					recordAttr(groupNode, "descriptor", &firstDescriptor),
				),
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Rename and change the description in place: the group keeps its descriptor.
			{
				Config: hclGroupDescribed(groupNameUpdate, "second description"),
				Check: resource.ComposeTestCheckFunc(
					checkGroupLive(groupNode, func(g *graph.GraphGroup) error {
						if err := expectStr("displayName", groupNameUpdate, g.DisplayName); err != nil {
							return err
						}
						return expectStr("description", "second description", g.Description)
					}),
					resource.TestCheckResourceAttr(groupNode, "display_name", groupNameUpdate),
					resource.TestCheckResourceAttr(groupNode, "description", "second description"),
					attrEquals(groupNode, "descriptor", &firstDescriptor),
				),
			},
			{
				Config:             hclGroupDescribed(groupNameUpdate, "second description"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Remove the description from configuration: it is cleared on the server.
			{
				Config: hclGroupBasic(groupNameUpdate),
				Check: resource.ComposeTestCheckFunc(
					checkGroupLive(groupNode, func(g *graph.GraphGroup) error {
						if g.Description != nil && *g.Description != "" {
							return fmt.Errorf("description is %q, expected it to be cleared", *g.Description)
						}
						return nil
					}),
					resource.TestCheckNoResourceAttr(groupNode, "description"),
					attrEquals(groupNode, "descriptor", &firstDescriptor),
				),
			},
			{
				Config:             hclGroupBasic(groupNameUpdate),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccGroupResource_updateMembers(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupMembers(groupName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "display_name", groupName),
					resource.TestCheckResourceAttr(groupNode, "members.#", "1"),
				),
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclGroupMembers(groupName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "display_name", groupName),
					resource.TestCheckResourceAttr(groupNode, "members.#", "2"),
				),
			},
			{
				Config:             hclGroupMembers(groupName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccGroupResource_complete(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupComplete(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "display_name", groupName),
					resource.TestCheckResourceAttr(groupNode, "description", "managed by Terraform"),
					resource.TestCheckResourceAttr(groupNode, "members.#", "2"),
					resource.TestCheckResourceAttrSet(groupNode, "scope"),
					resource.TestCheckResourceAttrSet(groupNode, "group_id"),
				),
			},
			{
				Config:             hclGroupComplete(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccGroupResource_memberOf joins parent groups at creation, then adds and
// removes parents on update, asserting each state against the API.
func TestAccGroupResource_memberOf(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupMemberOf(groupName, "[betterado_group.parent1.descriptor]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "member_of.#", "1"),
					checkGroupParents(groupNode, []string{"betterado_group.parent1"}, []string{"betterado_group.parent2"}),
				),
			},
			{
				Config:             hclGroupMemberOf(groupName, "[betterado_group.parent1.descriptor]"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGroupMemberOf(groupName, "[betterado_group.parent1.descriptor, betterado_group.parent2.descriptor]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "member_of.#", "2"),
					checkGroupParents(groupNode, []string{"betterado_group.parent1", "betterado_group.parent2"}, nil),
				),
			},
			{
				Config: hclGroupMemberOf(groupName, "[betterado_group.parent2.descriptor]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "member_of.#", "1"),
					checkGroupParents(groupNode, []string{"betterado_group.parent2"}, []string{"betterado_group.parent1"}),
				),
			},
			{
				Config:             hclGroupMemberOf(groupName, "[betterado_group.parent2.descriptor]"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            groupNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"member_of"},
			},
		},
	})
}

// TestAccGroupResource_groupID creates the group with a caller-chosen storage
// key and checks the key is the one the service reports.
func TestAccGroupResource_groupID(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	storageKey := uuid.NewString()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupStorageKey(groupName, storageKey),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "group_id", storageKey),
					checkGroupStorageKey(groupNode, storageKey),
				),
			},
			{
				Config:             hclGroupStorageKey(groupName, storageKey),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccGroupResource_descriptor creates the group with a caller-chosen
// descriptor and checks the service keeps it.
func TestAccGroupResource_descriptor(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	descriptor := newGroupDescriptor()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupDescriptor(groupName, descriptor),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "descriptor", descriptor),
					resource.TestCheckResourceAttr(groupNode, "id", descriptor),
					checkGroupLive(groupNode, func(g *graph.GraphGroup) error {
						return expectStr("descriptor", descriptor, g.Descriptor)
					}),
				),
			},
			{
				Config:             hclGroupDescriptor(groupName, descriptor),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// newGroupDescriptor builds a unique, well-formed group descriptor: "vssgp."
// followed by the base64url of a group SID.
func newGroupDescriptor() string {
	u := uuid.New()
	sid := fmt.Sprintf("S-1-9-1551374245-%d-%d-%d-%d-1-1-1-1",
		binary.BigEndian.Uint32(u[0:4]), binary.BigEndian.Uint32(u[4:8]),
		binary.BigEndian.Uint32(u[8:12]), binary.BigEndian.Uint32(u[12:16]))
	return "vssgp." + base64.RawURLEncoding.EncodeToString([]byte(sid))
}

// TestAccGroupResource_Framework exercises betterado_group through the
// framework provider: create, idempotency, update, import.
func TestAccGroupResource_Framework(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupFramework(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupNode, "display_name", groupName),
					resource.TestCheckResourceAttr(groupNode, "description", "managed by Terraform"),
					resource.TestCheckResourceAttrSet(groupNode, "scope"),
					resource.TestCheckResourceAttrSet(groupNode, "descriptor"),
					resource.TestCheckResourceAttrSet(groupNode, "group_id"),
					resource.TestCheckResourceAttrSet(groupNode, "origin"),
					resource.TestCheckResourceAttrSet(groupNode, "principal_name"),
					resource.TestCheckResourceAttrSet(groupNode, "domain"),
					resource.TestCheckResourceAttrSet(groupNode, "subject_kind"),
					resource.TestCheckResourceAttrSet(groupNode, "url"),
					resource.TestCheckResourceAttr(groupNode, "is_deleted", "false"),
				),
			},
			{
				Config:             hclGroupFramework(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGroupFramework(groupName + "x"),
				Check:  resource.TestCheckResourceAttr(groupNode, "display_name", groupName+"x"),
			},
			{
				ResourceName:      groupNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// ── check helpers ─────────────────────────────────────────────────────────────

func getLiveGroup(s *terraform.State, tfNode string) (*graph.GraphGroup, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := groupLiveClient()
	if err != nil {
		return nil, fmt.Errorf("building the API client: %w", err)
	}
	return clients.GraphClient.GetGroup(context.Background(), graph.GetGroupArgs{
		GroupDescriptor: converter.String(res.Primary.Attributes["descriptor"]),
	})
}

func checkGroupLive(tfNode string, assert func(*graph.GraphGroup) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		g, err := getLiveGroup(s, tfNode)
		if err != nil {
			return err
		}
		return assert(g)
	}
}

func expectStr(what, want string, got *string) error {
	if got == nil || *got != want {
		return fmt.Errorf("%s is %v, expected %q", what, got, want)
	}
	return nil
}

// checkGroupParents asserts against the API that tfNode is a direct member of
// every group in present and of none in absent. Other parents are ignored: the
// service adds memberships of its own (Project Valid Users).
func checkGroupParents(tfNode string, present, absent []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := groupLiveClient()
		if err != nil {
			return err
		}
		descriptor := res.Primary.Attributes["descriptor"]
		memberships, err := clients.GraphClient.ListMemberships(context.Background(), graph.ListMembershipsArgs{
			SubjectDescriptor: &descriptor,
			Direction:         &graph.GraphTraversalDirectionValues.Up,
			Depth:             converter.Int(1),
		})
		if err != nil {
			return err
		}
		got := map[string]bool{}
		if memberships != nil {
			for _, m := range *memberships {
				if m.ContainerDescriptor != nil {
					got[*m.ContainerDescriptor] = true
				}
			}
		}
		descriptorOf := func(node string) (string, error) {
			p, ok := s.RootModule().Resources[node]
			if !ok {
				return "", fmt.Errorf("resource %s not found in state", node)
			}
			return p.Primary.Attributes["descriptor"], nil
		}
		for _, node := range present {
			d, err := descriptorOf(node)
			if err != nil {
				return err
			}
			if !got[d] {
				return fmt.Errorf("the API does not list %s as a parent of %s", node, tfNode)
			}
		}
		for _, node := range absent {
			d, err := descriptorOf(node)
			if err != nil {
				return err
			}
			if got[d] {
				return fmt.Errorf("the API still lists %s as a parent of %s", node, tfNode)
			}
		}
		return nil
	}
}

func checkGroupStorageKey(tfNode, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := groupLiveClient()
		if err != nil {
			return err
		}
		key, err := clients.GraphClient.GetStorageKey(context.Background(), graph.GetStorageKeyArgs{
			SubjectDescriptor: converter.String(res.Primary.Attributes["descriptor"]),
		})
		if err != nil {
			return err
		}
		if key == nil || key.Value == nil || !strings.EqualFold(key.Value.String(), want) {
			return fmt.Errorf("the service reports storage key %v, expected %s", key, want)
		}
		return nil
	}
}

func recordAttr(tfNode, attr string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		*into = res.Primary.Attributes[attr]
		return nil
	}
}

func attrEquals(tfNode, attr string, want *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		if got := res.Primary.Attributes[attr]; got != *want || got == "" {
			return fmt.Errorf("%s changed from %q to %q: the group was replaced instead of updated", attr, *want, got)
		}
		return nil
	}
}

// captureGroupEvidence records the live API response for the group.
func captureGroupEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		g, err := getLiveGroup(s, tfNode)
		if err != nil {
			return err
		}
		descriptor := s.RootModule().Resources[tfNode].Primary.Attributes["descriptor"]
		url := fmt.Sprintf("%s/_apis/graph/groups/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), descriptor)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-group", url, g)
		return nil
	}
}

// ── configurations ────────────────────────────────────────────────────────────

func hclGroupBasic(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}`, groupName)
}

func hclGroupDescribed(groupName, description string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
  description  = %q
}`, groupName, description)
}

func hclGroupFramework(groupName string) string {
	return hclGroupDescribed(groupName, "managed by Terraform")
}

func hclGroupStorageKey(groupName, storageKey string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
  group_id     = %q
}`, groupName, storageKey)
}

func hclGroupDescriptor(groupName, descriptor string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
  descriptor   = %q
}`, groupName, descriptor)
}

func hclGroupMembers(groupName string, both bool) string {
	members := "data.betterado_group.readers.descriptor,"
	if both {
		members += "\n    data.betterado_group.contributors.descriptor,"
	}
	return hclGroupSharedProject() + fmt.Sprintf(`
data "betterado_group" "readers" {
  project_id = data.betterado_project.shared.id
  name       = "Readers"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.shared.id
  name       = "Contributors"
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
  members = [
    %s
  ]
}`, groupName, members)
}

func hclGroupComplete(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
data "betterado_group" "readers" {
  project_id = data.betterado_project.shared.id
  name       = "Readers"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.shared.id
  name       = "Contributors"
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
  description  = "managed by Terraform"
  members = [
    data.betterado_group.readers.descriptor,
    data.betterado_group.contributors.descriptor,
  ]
}`, groupName)
}

func hclGroupMemberOf(groupName, memberOf string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "parent1" {
  scope        = data.betterado_project.shared.id
  display_name = "%[1]s-p1"
}

resource "betterado_group" "parent2" {
  scope        = data.betterado_project.shared.id
  display_name = "%[1]s-p2"
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %[1]q
  member_of    = %[2]s
}`, groupName, memberOf)
}
