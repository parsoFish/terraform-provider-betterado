//go:build (all || data_group) && !exclude_data_group

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const groupDataNode = "data.betterado_group.test"

// Validates that a configuration containing a project group lookup reads every
// attribute of the group, compared with what the API reports.
// Because this is a data source, there are no resources to inspect in AzDO.
func TestAccGroupDataSource_Read_HappyPath(t *testing.T) {
	group := "Build Administrators"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGroupDataBasic(group),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupDataNode, "name", group),
					resource.TestCheckResourceAttrSet(groupDataNode, "project_id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "descriptor"),
					resource.TestCheckResourceAttrSet(groupDataNode, "origin"),
					resource.TestCheckResourceAttrSet(groupDataNode, "origin_id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "group_id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "description"),
					resource.TestCheckResourceAttrSet(groupDataNode, "domain"),
					resource.TestCheckResourceAttrSet(groupDataNode, "principal_name"),
					resource.TestCheckResourceAttr(groupDataNode, "subject_kind", "group"),
					resource.TestCheckResourceAttr(groupDataNode, "is_deleted", "false"),
					checkGroupDataMatchesAPI(groupDataNode),
				),
			},
			{
				Config:             hclGroupDataBasic(group),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGroupDataSource_Read_ProjectCollectionAdministrators(t *testing.T) {
	group := "Project Collection Administrators"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGroupDataAllGroups(group),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(groupDataNode, "name"),
					resource.TestCheckResourceAttrSet(groupDataNode, "id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "descriptor"),
					resource.TestCheckResourceAttrSet(groupDataNode, "origin"),
					resource.TestCheckResourceAttrSet(groupDataNode, "origin_id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "group_id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "domain"),
					resource.TestCheckResourceAttrSet(groupDataNode, "principal_name"),
				),
			},
		},
	})
}

// TestAccGroupDataSource_lookupKeys finds the same group by name, descriptor,
// group_id and origin_id and expects the same group each time.
func TestAccGroupDataSource_lookupKeys(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGroupDataLookupKeys(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_group.by_descriptor", "id", "data.betterado_group.by_name", "id"),
					resource.TestCheckResourceAttrPair("data.betterado_group.by_descriptor", "name", "data.betterado_group.by_name", "name"),
					resource.TestCheckResourceAttrPair("data.betterado_group.by_group_id", "id", "data.betterado_group.by_name", "id"),
					resource.TestCheckResourceAttrPair("data.betterado_group.by_group_id", "name", "data.betterado_group.by_name", "name"),
					resource.TestCheckResourceAttrPair("data.betterado_group.by_origin_id", "id", "data.betterado_group.by_name", "id"),
					resource.TestCheckResourceAttrPair("data.betterado_group.by_origin_id", "group_id", "data.betterado_group.by_name", "group_id"),
					resource.TestCheckResourceAttr("data.betterado_group.by_descriptor", "name", "Readers"),
					checkGroupDataMatchesAPI("data.betterado_group.by_descriptor"),
					checkGroupDataMatchesAPI("data.betterado_group.by_group_id"),
					checkGroupDataMatchesAPI("data.betterado_group.by_origin_id"),
				),
			},
			{
				Config:             hclGroupDataLookupKeys(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccGroupDataSource_externalGroup finds an Entra (AAD) backed group by name
// at organisation scope, where it is listed under the tenant id as its domain.
// It needs an organisation connected to Entra with at least one Entra group
// already materialised in it, so it only runs when AZDO_TEST_AAD_GROUP_NAME names one.
func TestAccGroupDataSource_externalGroup(t *testing.T) {
	groupName := os.Getenv("AZDO_TEST_AAD_GROUP_NAME")
	if groupName == "" {
		t.Skip("AZDO_TEST_AAD_GROUP_NAME not set: needs an Entra-backed organisation with an Entra group materialised in it")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGroupDataAllGroups(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(groupDataNode, "origin", "aad"),
					resource.TestCheckResourceAttrSet(groupDataNode, "origin_id"),
					resource.TestCheckResourceAttrSet(groupDataNode, "descriptor"),
					checkGroupDataMatchesAPI(groupDataNode),
				),
			},
		},
	})
}

// TestAccGroupDataSource_ReadersResolvesWithProjectID checks a project-scoped
// lookup finds the project's group and not a collection-level group of the same
// name, even when the collection group has been made visible in the project.
func TestAccGroupDataSource_ReadersResolvesWithProjectID(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGroupDataCollectionGroupConfig(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("betterado_group.collection", "descriptor"),
					resource.TestCheckResourceAttrSet("data.betterado_group.project_group", "descriptor"),
					testAccCheckCollectionGroupNotInProjectGroup(
						"data.betterado_group.project_group",
						"betterado_group.collection",
					),
				),
			},
		},
	})
}

// checkGroupDataMatchesAPI compares the attributes of a group data source with
// the group the API reports for the same descriptor.
func checkGroupDataMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("not found: %s", tfNode)
		}
		clients, err := groupLiveClient()
		if err != nil {
			return err
		}
		descriptor := res.Primary.Attributes["descriptor"]
		grp, err := clients.GraphClient.GetGroup(context.Background(), graph.GetGroupArgs{
			GroupDescriptor: converter.String(descriptor),
		})
		if err != nil {
			return err
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-group",
			fmt.Sprintf("%s/_apis/graph/groups/%s?api-version=7.1-preview.1", orgURL, descriptor), grp)

		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		want := map[string]string{
			"name":           str(grp.DisplayName),
			"origin":         str(grp.Origin),
			"origin_id":      str(grp.OriginId),
			"description":    str(grp.Description),
			"mail":           str(grp.MailAddress),
			"domain":         str(grp.Domain),
			"principal_name": str(grp.PrincipalName),
			"subject_kind":   str(grp.SubjectKind),
		}
		for attr, v := range want {
			if got := res.Primary.Attributes[attr]; got != v {
				return fmt.Errorf("%s: %s is %q, the API reports %q", tfNode, attr, got, v)
			}
		}
		return nil
	}
}

func hclGroupDataBasic(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
data "betterado_group" "test" {
  project_id = data.betterado_project.shared.id
  name       = %q
}`, groupName)
}

func hclGroupDataAllGroups(groupName string) string {
	return fmt.Sprintf(`
data "betterado_group" "test" {
  name = %q
}`, groupName)
}

func hclGroupDataLookupKeys() string {
	return hclGroupSharedProject() + `
data "betterado_group" "by_name" {
  project_id = data.betterado_project.shared.id
  name       = "Readers"
}

data "betterado_group" "by_descriptor" {
  descriptor = data.betterado_group.by_name.descriptor
}

data "betterado_group" "by_group_id" {
  group_id = data.betterado_group.by_name.group_id
}

data "betterado_group" "by_origin_id" {
  project_id = data.betterado_project.shared.id
  origin_id  = data.betterado_group.by_name.origin_id
}`
}

// hclGroupDataCollectionGroupConfig creates a collection-level group named
// groupName and a project group of the same name, makes the collection group a
// member of the project group (so the project can see it) and looks the name up
// in the project.
func hclGroupDataCollectionGroupConfig(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "collection" {
  display_name = %[1]q
}

resource "betterado_group" "project_container" {
  scope        = data.betterado_project.shared.id
  display_name = "%[1]s-container"
}

resource "betterado_group" "project_same_name" {
  scope        = data.betterado_project.shared.id
  display_name = %[1]q
}

resource "betterado_group_membership" "make_collection_visible" {
  mode  = "add"
  group = betterado_group.project_container.descriptor
  members = [
    betterado_group.collection.descriptor
  ]
}

data "betterado_group" "project_group" {
  name       = %[1]q
  project_id = data.betterado_project.shared.id
  depends_on = [betterado_group_membership.make_collection_visible, betterado_group.project_same_name]
}
`, groupName)
}

func testAccCheckCollectionGroupNotInProjectGroup(projectGroupNode string, collectionGroupNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pg, ok := s.RootModule().Resources[projectGroupNode]
		if !ok {
			return fmt.Errorf("not found: %s", projectGroupNode)
		}

		cg, ok := s.RootModule().Resources[collectionGroupNode]
		if !ok {
			return fmt.Errorf("not found: %s", collectionGroupNode)
		}

		collectionDesc := cg.Primary.Attributes["descriptor"]
		if collectionDesc == "" {
			return fmt.Errorf("collection descriptor missing")
		}

		projectDesc := pg.Primary.Attributes["descriptor"]
		if projectDesc == "" {
			return fmt.Errorf("project descriptor missing")
		}

		if collectionDesc == projectDesc {
			return fmt.Errorf(
				"collection-level group %q present in project-scoped group list",
				collectionDesc,
			)
		}

		return nil
	}
}
