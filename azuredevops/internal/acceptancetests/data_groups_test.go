//go:build (all || data_groups) && !exclude_data_groups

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

// Validates that a configuration containing a project group lookup is able to read the resource correctly.
// Because this is a data source, there are no resources to inspect in AzDO
func TestAccGroupsDataSource_Read_Project(t *testing.T) {
	tfNode := "data.betterado_groups.groups"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGroupsDataSourceBasic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "groups.#"),
				),
			},
		},
	})
}

func TestAccGroupsDataSource_Read_NoProject(t *testing.T) {
	tfNode := "data.betterado_groups.groups"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGroupsDataSourceAllGroups(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "groups.#"),
				),
			},
		},
	})
}

func TestAccGroupsDataSource_ProjectID_FiltersOutCollectionGroups(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupsDataProjectScopedConfig(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("betterado_group.collection_readers", "descriptor"),
					resource.TestCheckResourceAttrSet("data.betterado_groups.project_groups", "groups.#"),
					testAccCheckCollectionGroupNotInProjectGroups(
						"data.betterado_groups.project_groups",
						"betterado_group.collection_readers",
					),
				),
			},
		},
	})
}

// graph-027/028/029/033: the per-item description, subject_kind and is_deleted
// round-trip from the service, and subject_types restricts the listing. The
// data source creates nothing, so there is nothing to import or destroy.
func TestAccGroupsDataSource_SubjectTypesAndItemAttributes(t *testing.T) {
	tfNode := "data.betterado_groups.typed"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGroupsDataSourceTyped(`["vssgp"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "subject_types.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "groups.*", map[string]string{
						"display_name": "Project Valid Users",
						"description":  "Members of this group have access to the team project.",
						"subject_kind": "group",
						"is_deleted":   "false",
					}),
					testAccCheckGroupsDataSourceMatchesAPI(tfNode, "vssgp."),
				),
			},
			{
				Config:             hclGroupsDataSourceTyped(`["vssgp"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The organisation holds no Entra-backed group, so the filter empties the listing.
				Config: hclGroupsDataSourceTyped(`["aadgp"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "subject_types.#", "1"),
					testAccCheckGroupsDataSourceOnlyDescriptorPrefix(tfNode, "aadgp."),
				),
			},
		},
	})
}

func hclGroupsDataSourceTyped(subjectTypes string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
data "betterado_groups" "typed" {
  project_id    = data.betterado_project.shared.id
  subject_types = %s
}
`, subjectTypes)
}

var groupsDataSourceItemRe = regexp.MustCompile(`^groups\.[^.]+\.descriptor$`)

// testAccCheckGroupsDataSourceOnlyDescriptorPrefix fails when the listing holds a group
// whose descriptor does not start with prefix.
func testAccCheckGroupsDataSourceOnlyDescriptorPrefix(tfNode, prefix string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("not found: %s", tfNode)
		}
		for k, v := range res.Primary.Attributes {
			if groupsDataSourceItemRe.MatchString(k) && !strings.HasPrefix(v, prefix) {
				return fmt.Errorf("%s = %q does not start with the filtered subject type %q", k, v, prefix)
			}
		}
		return nil
	}
}

// groupsDataSourceBuiltInNames are the default groups of a project. Other tests create
// and delete groups in the shared project while this one runs, so only groups nobody
// deletes are compared with the API: a group deleted between the listing and the
// lookup would differ in is_deleted without the data source being wrong.
var groupsDataSourceBuiltInNames = map[string]bool{
	"Project Administrators":         true,
	"Project Valid Users":            true,
	"Contributors":                   true,
	"Readers":                        true,
	"Build Administrators":           true,
	"Endpoint Administrators":        true,
	"Endpoint Creators":              true,
	"Project Collection Valid Users": true,
}

// testAccCheckGroupsDataSourceMatchesAPI compares the description, subject_kind and
// is_deleted of every listed built-in group with what the service returns for the same
// descriptor.
func testAccCheckGroupsDataSourceMatchesAPI(tfNode, prefix string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if err := testAccCheckGroupsDataSourceOnlyDescriptorPrefix(tfNode, prefix)(s); err != nil {
			return err
		}
		res := s.RootModule().Resources[tfNode]
		clients, err := groupLiveClient()
		if err != nil {
			return err
		}
		checked := 0
		for k, descriptor := range res.Primary.Attributes {
			if !groupsDataSourceItemRe.MatchString(k) {
				continue
			}
			base := strings.TrimSuffix(k, "descriptor")
			if !groupsDataSourceBuiltInNames[res.Primary.Attributes[base+"display_name"]] {
				continue
			}
			grp, err := clients.GraphClient.GetGroup(context.Background(), graph.GetGroupArgs{
				GroupDescriptor: converter.String(descriptor),
			})
			if err != nil {
				return fmt.Errorf("looking up group %s: %v", descriptor, err)
			}
			if checked == 0 {
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				_ = testutils.CaptureLiveEvidence("acceptance-data-groups",
					fmt.Sprintf("%s/_apis/graph/groups/%s?api-version=7.1-preview.1", orgURL, descriptor), grp)
			}
			want := map[string]string{
				"description":  groupsDataSourceStr(grp.Description),
				"subject_kind": groupsDataSourceStr(grp.SubjectKind),
				"is_deleted":   fmt.Sprintf("%t", grp.IsDeleted != nil && *grp.IsDeleted),
			}
			for attr, w := range want {
				if got := res.Primary.Attributes[base+attr]; got != w {
					return fmt.Errorf("group %s: %s = %q, API says %q", descriptor, attr, got, w)
				}
			}
			checked++
		}
		if checked == 0 {
			return fmt.Errorf("%s lists no built-in group to compare with the API", tfNode)
		}
		return nil
	}
}

func groupsDataSourceStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func hclGroupsDataSourceBasic() string {
	return hclGroupSharedProject() + `
data "betterado_groups" "groups" {
  project_id = data.betterado_project.shared.id
}
`
}

func hclGroupsDataSourceAllGroups() string {
	return `data "betterado_groups" "groups" {}`
}

func hclGroupsDataProjectScopedConfig(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "collection_readers" {
  display_name = %[1]q
}

resource "betterado_group" "project_container" {
  scope        = data.betterado_project.shared.id
  display_name = "%[1]s-container"
}

resource "betterado_group_membership" "make_collection_visible" {
  mode  = "add"
  group = betterado_group.project_container.descriptor
  members = [
    betterado_group.collection_readers.descriptor
  ]
}

data "betterado_groups" "project_groups" {
  project_id = data.betterado_project.shared.id
  depends_on = [betterado_group_membership.make_collection_visible]
}
`, groupName)
}

func testAccCheckCollectionGroupNotInProjectGroups(projectGroupsNode string, collectionGroupNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pg, ok := s.RootModule().Resources[projectGroupsNode]
		if !ok {
			return fmt.Errorf("not found: %s", projectGroupsNode)
		}

		cg, ok := s.RootModule().Resources[collectionGroupNode]
		if !ok {
			return fmt.Errorf("not found: %s", collectionGroupNode)
		}

		collectionDesc := cg.Primary.Attributes["descriptor"]
		if collectionDesc == "" {
			return fmt.Errorf("collection descriptor missing")
		}

		for _, v := range pg.Primary.Attributes {
			if v == collectionDesc {
				return fmt.Errorf(
					"collection-level group %q present in project-scoped group list",
					collectionDesc,
				)
			}
		}

		return nil
	}
}
