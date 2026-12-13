//go:build (all || data_group_membership) && !exclude_data_group_membership

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// TestAccGroupMembershipData_basic reads the members of a group (direction down,
// the default) in the shared fixture project.
func TestAccGroupMembershipData_basic(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tfNode := "data.betterado_group_membership.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataMemberShipBasic(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttr(tfNode, "direction", "down"),
					resource.TestCheckResourceAttr(tfNode, "members.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "container_descriptors.#", "1"),
					resource.TestCheckResourceAttrPair(tfNode, "container_descriptors.0", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttr(tfNode, "memberships.#", "2"),
				),
			},
			{
				Config:             hclDataMemberShipBasic(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccGroupMembershipData_up reads the groups a group belongs to (direction up)
// and the memberships of several subjects in one data source.
func TestAccGroupMembershipData_up(t *testing.T) {
	parentName := testutils.GenerateResourceName()
	childName := testutils.GenerateResourceName()
	upNode := "data.betterado_group_membership.up"
	batchNode := "data.betterado_group_membership.batch"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			// The groups alone first: the group resource waits until the parent lists its
			// member, but the child's own listing (direction up) catches up later, and a data
			// source reports what the service answers.
			{
				Config: hclDataMemberShipUpGroups(parentName, childName),
				Check:  checkGroupMembershipUpSettled("betterado_group.child", "betterado_group.parent"),
			},
			{
				Config: hclDataMemberShipUp(parentName, childName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(upNode, "direction", "up"),
					resource.TestCheckResourceAttrPair(upNode, "id", "betterado_group.child", "descriptor"),
					// The service also makes a new project group a member of the project's
					// built-in groups, so the parent is one of the containers, not the only one.
					checkGroupMembershipDataListHas(upNode, "container_descriptors", "betterado_group.parent", "descriptor"),
					resource.TestCheckResourceAttr(upNode, "members.#", "1"),
					resource.TestCheckResourceAttrPair(upNode, "members.0", "betterado_group.child", "descriptor"),
					checkGroupMembershipDataEdge(upNode, "betterado_group.child", "betterado_group.parent"),

					// Batch: the parent (one member, the child) and the child (no members) together.
					resource.TestCheckResourceAttr(batchNode, "direction", "down"),
					resource.TestCheckResourceAttr(batchNode, "memberships.#", "1"),
					resource.TestCheckResourceAttr(batchNode, "members.#", "1"),
					resource.TestCheckResourceAttrPair(batchNode, "members.0", "betterado_group.child", "descriptor"),
					resource.TestCheckResourceAttrPair(batchNode, "container_descriptors.0", "betterado_group.parent", "descriptor"),
					resource.TestCheckResourceAttrPair(batchNode, "memberships.0.subject_descriptor", "betterado_group.parent", "descriptor"),
				),
			},
			{
				Config:             hclDataMemberShipUp(parentName, childName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// groupMembershipUpStableReads is how many reads in a row must list the parent: replicas
// catch up one at a time.
const groupMembershipUpStableReads = 5

// checkGroupMembershipUpSettled waits until the service lists the parent among the groups
// the child belongs to.
func checkGroupMembershipUpSettled(childNode, parentNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		child, parent := s.RootModule().Resources[childNode], s.RootModule().Resources[parentNode]
		if child == nil || parent == nil {
			return fmt.Errorf("%s or %s not found in state", childNode, parentNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		subject, container := child.Primary.Attributes["descriptor"], parent.Primary.Attributes["descriptor"]
		return retry.Until(context.Background(), retry.Options{
			What:     fmt.Sprintf("%s to be listed among the groups of %s", parentNode, childNode),
			Timeout:  2 * time.Minute,
			Interval: 2 * time.Second,
			Stable:   groupMembershipUpStableReads,
		}, func(ctx context.Context) (bool, error) {
			memberships, err := clients.GraphClient.ListMemberships(ctx, graph.ListMembershipsArgs{
				SubjectDescriptor: &subject,
				Direction:         &graph.GraphTraversalDirectionValues.Up,
			})
			if err != nil || memberships == nil {
				return false, err
			}
			for _, m := range *memberships {
				if m.ContainerDescriptor != nil && *m.ContainerDescriptor == container {
					return true, nil
				}
			}
			return false, nil
		})
	}
}

// checkGroupMembershipDataListHas asserts that the list attribute listAttr of the data
// source holds the value of otherAttr of the resource otherNode.
func checkGroupMembershipDataListHas(dataNode, listAttr, otherNode, otherAttr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", dataNode)
		}
		other, ok := s.RootModule().Resources[otherNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", otherNode)
		}
		want := other.Primary.Attributes[otherAttr]
		if want == "" {
			return fmt.Errorf("%s has no %s", otherNode, otherAttr)
		}
		prefix := listAttr + "."
		for k, v := range ds.Primary.Attributes {
			if strings.HasPrefix(k, prefix) && k != listAttr+".#" && v == want {
				return nil
			}
		}
		return fmt.Errorf("%s.%s does not contain %s", dataNode, listAttr, want)
	}
}

// checkGroupMembershipDataEdge asserts that memberships holds an edge from the member
// resource's descriptor to the container resource's descriptor.
func checkGroupMembershipDataEdge(dataNode, memberNode, containerNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", dataNode)
		}
		member, ok := s.RootModule().Resources[memberNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", memberNode)
		}
		container, ok := s.RootModule().Resources[containerNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", containerNode)
		}
		count, err := strconv.Atoi(ds.Primary.Attributes["memberships.#"])
		if err != nil {
			return fmt.Errorf("%s has no memberships: %v", dataNode, err)
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("memberships.%d.", i)
			if ds.Primary.Attributes[prefix+"member_descriptor"] == member.Primary.Attributes["descriptor"] &&
				ds.Primary.Attributes[prefix+"container_descriptor"] == container.Primary.Attributes["descriptor"] &&
				ds.Primary.Attributes[prefix+"subject_descriptor"] == member.Primary.Attributes["descriptor"] {
				return nil
			}
		}
		return fmt.Errorf("%s.memberships has no edge %s -> %s", dataNode, memberNode, containerNode)
	}
}

func hclDataMemberShipBasic(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[2]q
}

data "betterado_group" "admin" {
  project_id = data.betterado_project.shared.id
  name       = "Build Administrators"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.shared.id
  name       = "Contributors"
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %[1]q

  members = [
    data.betterado_group.admin.descriptor,
    data.betterado_group.contributors.descriptor
  ]
}

data "betterado_group_membership" "test" {
  group_descriptor = betterado_group.test.descriptor
}
`, groupName, SharedFixtureProjectName)
}

func hclDataMemberShipUpGroups(parentName, childName string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[3]q
}

resource "betterado_group" "child" {
  scope        = data.betterado_project.shared.id
  display_name = %[2]q
}

resource "betterado_group" "parent" {
  scope        = data.betterado_project.shared.id
  display_name = %[1]q

  members = [betterado_group.child.descriptor]
}
`, parentName, childName, SharedFixtureProjectName)
}

func hclDataMemberShipUp(parentName, childName string) string {
	return hclDataMemberShipUpGroups(parentName, childName) + `
data "betterado_group_membership" "up" {
  group_descriptor = betterado_group.child.descriptor
  direction        = "up"

  depends_on = [betterado_group.parent]
}

data "betterado_group_membership" "batch" {
  subject_descriptors = [
    betterado_group.parent.descriptor,
    betterado_group.child.descriptor,
  ]

  depends_on = [betterado_group.parent]
}
`
}
