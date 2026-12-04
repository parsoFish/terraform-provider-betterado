//go:build (all || resource_workitem) && !exclude_resource_workitem

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccWorkItem_computedFields asserts every server-computed attribute after create,
// after an update (the volatile ones move) and on import.
func TestAccWorkItem_computedFields(t *testing.T) {
	title := testutils.GenerateResourceName()
	titleUpdated := testutils.GenerateResourceName()
	comment := "comment " + testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"
	var revBefore, changedBefore, watermarkBefore string

	computed := []string{
		"reason", "created_by", "created_date", "changed_by", "changed_date", "rev", "state_change_date",
		"revised_date", "authorized_as", "authorized_date", "watermark", "team_project", "area_id",
		"iteration_id", "comment_count", "fields.%",
	}
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(tfNode, "fields.System.Title", title),
		resource.TestCheckResourceAttr(tfNode, "comment_count", "0"),
		resource.TestCheckResourceAttrPair(tfNode, "team_project", "data.betterado_project.test", "name"),
		resource.TestMatchResourceAttr(tfNode, "relations.#", regexp.MustCompile(`^\d+$`)),
		workItemExtCheckBoardFields(tfNode),
		captureWorkItemEvidence(tfNode),
	}
	for _, a := range computed {
		checks = append(checks, resource.TestCheckResourceAttrSet(tfNode, a))
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemBasicShared(title),
				Check: resource.ComposeTestCheckFunc(append(
					checks,
					workItemExtRemember(tfNode, "rev", &revBefore),
					workItemExtRemember(tfNode, "changed_date", &changedBefore),
					workItemExtRemember(tfNode, "watermark", &watermarkBefore),
				)...),
			},
			{
				Config:             workItemBasicShared(title),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: workItemBasicShared(titleUpdated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "title", titleUpdated),
					resource.TestCheckResourceAttr(tfNode, "fields.System.Title", titleUpdated),
					workItemExtChanged(tfNode, "rev", &revBefore),
					workItemExtChanged(tfNode, "changed_date", &changedBefore),
					workItemExtChanged(tfNode, "watermark", &watermarkBefore),
				),
			},
			// A comment is added through System.History: comment_count follows the
			// service and comment_version_ref names the comment version.
			{
				Config: workItemExtCommentConfig(titleUpdated, comment),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "comment_count", "1"),
					resource.TestCheckResourceAttrSet(tfNode, "comment_version_ref.comment_id"),
					resource.TestCheckResourceAttrSet(tfNode, "comment_version_ref.version"),
					resource.TestCheckResourceAttrSet(tfNode, "comment_version_ref.url"),
					workItemExtCheckComment(tfNode, 1),
				),
			},
			{
				Config:             workItemExtCommentConfig(titleUpdated, comment),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: []string{"additional_fields_json"},
			},
		},
	})
}

func workItemExtAssignedToConfig(title, assignedTo string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title       = %[1]q
  project_id  = data.betterado_project.test.id
  type        = "User Story"
  assigned_to = %[2]q
}
`, title, assignedTo))
}

// TestAccWorkItem_assignedTo assigns to the identity of the token, reads it back,
// unassigns, and re-assigns.
func TestAccWorkItem_assignedTo(t *testing.T) {
	me := workItemExtAuthenticatedUser(t)
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemExtAssignedToConfig(title, ""),
				Check:  resource.TestCheckResourceAttr(tfNode, "assigned_to", ""),
			},
			{
				Config: workItemExtAssignedToConfig(title, me),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "assigned_to", me),
					resource.TestCheckResourceAttrSet(tfNode, "fields.System.AssignedTo"),
					func(s *terraform.State) error {
						wi, err := workItemExtGet(s, tfNode)
						if err != nil {
							return err
						}
						identity, _ := (*wi.Fields)["System.AssignedTo"].(map[string]interface{})
						if got, _ := identity["uniqueName"].(string); !strings.EqualFold(got, me) {
							return fmt.Errorf("the service holds %q as assignee, expected %q", got, me)
						}
						return nil
					},
				),
			},
			{
				Config:             workItemExtAssignedToConfig(title, me),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
			},
			{
				Config: workItemExtAssignedToConfig(title, ""),
				Check:  resource.TestCheckResourceAttr(tfNode, "assigned_to", ""),
			},
		},
	})
}

func workItemExtTypeConfig(title, itemType string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title      = %[1]q
  project_id = data.betterado_project.test.id
  type       = %[2]q
  state      = "Active"
}
`, title, itemType))
}

// TestAccWorkItem_typeChange changes the type in place: the id stays.
func TestAccWorkItem_typeChange(t *testing.T) {
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"
	var idBefore string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemExtTypeConfig(title, "User Story"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "type", "User Story"),
					workItemExtRemember(tfNode, "id", &idBefore),
				),
			},
			{
				Config: workItemExtTypeConfig(title, "Bug"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "type", "Bug"),
					resource.TestCheckResourceAttr(tfNode, "fields.System.WorkItemType", "Bug"),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[tfNode].Primary.ID; got != idBefore {
							return fmt.Errorf("the work item was replaced: id %s became %s", idBefore, got)
						}
						return nil
					},
				),
			},
			{
				Config:             workItemExtTypeConfig(title, "Bug"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func workItemExtStateConfig(title, state string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title      = %[1]q
  project_id = data.betterado_project.test.id
  type       = "User Story"
  state      = %[2]q
}
`, title, state))
}

// TestAccWorkItem_stateTransitions walks a user story through its states in place.
func TestAccWorkItem_stateTransitions(t *testing.T) {
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"
	var changeDate string

	step := func(state string, check ...resource.TestCheckFunc) resource.TestStep {
		return resource.TestStep{
			Config: workItemExtStateConfig(title, state),
			Check: resource.ComposeTestCheckFunc(append([]resource.TestCheckFunc{
				resource.TestCheckResourceAttr(tfNode, "state", state),
				resource.TestCheckResourceAttr(tfNode, "fields.System.State", state),
				resource.TestCheckResourceAttrSet(tfNode, "reason"),
				workItemExtCheckBoardFields(tfNode),
			}, check...)...),
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			step("New", workItemExtRemember(tfNode, "state_change_date", &changeDate)),
			step("Active", workItemExtChanged(tfNode, "state_change_date", &changeDate)),
			step("Resolved"),
			step("Closed"),
			{
				Config:             workItemExtStateConfig(title, "Closed"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
			},
			step("Active"),
		},
	})
}

func workItemExtPathsConfig(title, iterationSuffix string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title          = %[1]q
  project_id     = data.betterado_project.test.id
  type           = "User Story"
  area_path      = data.betterado_project.test.name
  iteration_path = "${data.betterado_project.test.name}%[2]s"
}
`, title, iterationSuffix))
}

// TestAccWorkItem_areaAndIterationPath sets the paths explicitly, moves the work item
// to an iteration of the fixture project and back.
func TestAccWorkItem_areaAndIterationPath(t *testing.T) {
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemExtPathsConfig(title, `\\Iteration 1`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "area_path", "data.betterado_project.test", "name"),
					resource.TestCheckResourceAttr(tfNode, "iteration_path", SharedFixtureProjectName+`\Iteration 1`),
					resource.TestCheckResourceAttrSet(tfNode, "area_id"),
					resource.TestCheckResourceAttrSet(tfNode, "iteration_id"),
				),
			},
			{
				Config:             workItemExtPathsConfig(title, `\\Iteration 1`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: workItemExtPathsConfig(title, `\\Iteration 2`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "iteration_path", SharedFixtureProjectName+`\Iteration 2`),
					resource.TestCheckResourceAttr(tfNode, "fields.System.IterationPath", SharedFixtureProjectName+`\Iteration 2`),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
			},
		},
	})
}

func workItemExtLinksConfig(title string, withHyperlink bool, relatedComment string, withSuccessor bool) string {
	hyperlink := ""
	if withHyperlink {
		hyperlink = `
    {
      rel    = "Hyperlink"
      target = "https://example.com/test-acc"
    },`
	}
	successor := ""
	if withSuccessor {
		successor = `
    {
      rel    = "System.LinkTypes.Dependency-Forward"
      target = betterado_workitem.successor.id
    },`
	}
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "target" {
  title      = "%[1]s target"
  project_id = data.betterado_project.test.id
  type       = "Task"
}

resource "betterado_workitem" "successor" {
  title      = "%[1]s successor"
  project_id = data.betterado_project.test.id
  type       = "Task"
}

resource "betterado_workitem" "test" {
  title      = %[1]q
  project_id = data.betterado_project.test.id
  type       = "User Story"
  relation = [
    {
      rel     = "System.LinkTypes.Related"
      target  = betterado_workitem.target.id
      comment = %[2]q
    },
%[3]s
  ]
}
`, title, relatedComment, hyperlink+successor))
}

// TestAccWorkItem_relations manages related, hyperlink and successor links: adds, edits a
// comment, removes, and leaves the links it does not manage alone.
func TestAccWorkItem_relations(t *testing.T) {
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemExtLinksConfig(title, true, "first", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "relation.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "relations.#", "2"),
					resource.TestMatchResourceAttr(tfNode, "relations.0.attributes.%", regexp.MustCompile(`^[1-9]\d*$`)),
					workItemExtCheckRelations(tfNode, func(rels []workitemtracking.WorkItemRelation) error {
						if n := workItemExtCountRel(rels, "System.LinkTypes.Related", "first"); n != 1 {
							return fmt.Errorf("expected one related link with the comment, found %d", n)
						}
						if n := workItemExtCountRel(rels, "Hyperlink", ""); n != 1 {
							return fmt.Errorf("expected one hyperlink, found %d", n)
						}
						return nil
					}),
				),
			},
			{
				Config:             workItemExtLinksConfig(title, true, "first", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Edit the comment, drop the hyperlink, add a successor.
				Config: workItemExtLinksConfig(title, false, "second", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "relation.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "relations.#", "2"),
					workItemExtCheckRelations(tfNode, func(rels []workitemtracking.WorkItemRelation) error {
						if n := workItemExtCountRel(rels, "System.LinkTypes.Related", "second"); n != 1 {
							return fmt.Errorf("expected the related link with the new comment, found %d", n)
						}
						if n := workItemExtCountRel(rels, "Hyperlink", ""); n != 0 {
							return fmt.Errorf("the hyperlink should be gone, found %d", n)
						}
						if n := workItemExtCountRel(rels, "System.LinkTypes.Dependency-Forward", ""); n != 1 {
							return fmt.Errorf("expected one successor link, found %d", n)
						}
						return nil
					}),
				),
			},
			{
				Config:             workItemExtLinksConfig(title, false, "second", true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: []string{"relation", "relation.#"},
			},
		},
	})
}

func workItemExtAttachmentConfig(title string, files map[string]string) string {
	var blocks []string
	for name, content := range files {
		blocks = append(blocks, fmt.Sprintf(`    {
      file_name      = %q
      content_base64 = base64encode(%q)
      comment        = "attached by terraform"
    }`, name, content))
	}
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title      = %[1]q
  project_id = data.betterado_project.test.id
  type       = "User Story"
  attachment = [
%[2]s
  ]
}
`, title, strings.Join(blocks, ",\n")))
}

// TestAccWorkItem_attachment uploads a file, adds a second, replaces the content of the
// first and removes the second.
func TestAccWorkItem_attachment(t *testing.T) {
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"
	attached := func(names ...string) resource.TestCheckFunc {
		return workItemExtCheckRelations(tfNode, func(rels []workitemtracking.WorkItemRelation) error {
			var held []string
			for _, r := range rels {
				if r.Rel != nil && *r.Rel == "AttachedFile" && r.Attributes != nil {
					name, _ := (*r.Attributes)["name"].(string)
					held = append(held, name)
				}
			}
			if len(held) != len(names) {
				return fmt.Errorf("the work item holds attachments %v, expected %v", held, names)
			}
			for _, want := range names {
				found := false
				for _, got := range held {
					found = found || got == want
				}
				if !found {
					return fmt.Errorf("attachment %q missing, the work item holds %v", want, held)
				}
			}
			return nil
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemExtAttachmentConfig(title, map[string]string{"notes.txt": "first"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "attachment.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "relations.#", "1"),
					attached("notes.txt"),
				),
			},
			{
				Config:             workItemExtAttachmentConfig(title, map[string]string{"notes.txt": "first"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: workItemExtAttachmentConfig(title, map[string]string{"notes.txt": "first", "more.txt": "second"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "attachment.#", "2"),
					attached("notes.txt", "more.txt"),
				),
			},
			{
				Config: workItemExtAttachmentConfig(title, map[string]string{"notes.txt": "changed content"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "attachment.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "relations.#", "1"),
					attached("notes.txt"),
				),
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: []string{"attachment", "attachment.#"},
			},
		},
	})
}

func workItemExtDestroyConfig(title string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title             = %[1]q
  project_id        = data.betterado_project.test.id
  type              = "Task"
  destroy_on_delete = true
}
`, title))
}

// TestAccWorkItem_destroyOnDelete permanently destroys the work item: it is in
// neither the project nor the recycle bin afterwards.
func TestAccWorkItem_destroyOnDelete(t *testing.T) {
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             workItemExtCheckDestroyed(true),
		Steps: []resource.TestStep{
			{
				Config: workItemExtDestroyConfig(title),
				Check:  resource.TestCheckResourceAttr(tfNode, "destroy_on_delete", "true"),
			},
			{
				Config:             workItemExtDestroyConfig(title),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func workItemExtFlagsConfig(title, createdDate string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title                  = %[1]q
  project_id             = data.betterado_project.test.id
  type                   = "Task"
  bypass_rules           = true
  suppress_notifications = true
  additional_fields_json = jsonencode({ "System.CreatedDate" = %[2]q })
}
`, title, createdDate))
}

// TestAccWorkItem_bypassRules writes System.CreatedDate, which the work item type rules
// forbid, with bypass_rules, and sends the writes without notifications.
func TestAccWorkItem_bypassRules(t *testing.T) {
	title := testutils.GenerateResourceName()
	tfNode := "betterado_workitem.test"
	const createdDate = "2021-03-04T05:06:07Z"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemExtFlagsConfig(title, createdDate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "bypass_rules", "true"),
					resource.TestCheckResourceAttr(tfNode, "suppress_notifications", "true"),
					resource.TestCheckResourceAttr(tfNode, "created_date", createdDate),
				),
			},
			{
				Config:             workItemExtFlagsConfig(title, createdDate),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: strings.Replace(workItemExtFlagsConfig(title, createdDate), `title                  = "`+title+`"`, `title                  = "`+title+` renamed"`, 1),
				Check:  resource.TestCheckResourceAttr(tfNode, "title", title+" renamed"),
			},
		},
	})
}
