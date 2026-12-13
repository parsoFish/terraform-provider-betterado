//go:build (all || resource_board_card_settings) && !exclude_resource_board_card_settings

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBoardCardSettingsResource_cards sets the card fields of the Stories
// board of the fixture project's default team, reads them back from the
// service, changes them, imports them, and checks the board has the fields it
// started with once destroyed. A team created by the test cannot be used: until
// a backlog iteration is chosen for it the service refuses every board read
// (TF400497). The settings of the Stories board are one singleton nothing else
// in the suite writes, so the test may run in parallel with the others.
func TestAccBoardCardSettingsResource_cards(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	tf := "betterado_board_card_settings.test"
	before := readBoardCardSettingsBefore(t, projectID, "Stories")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBoardCardSettingsRestored(before),
		Steps: []resource.TestStep{
			{
				Config: hclBoardCardSettingsFirst(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "board", "Stories"),
					resource.TestMatchResourceAttr(tf, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}/Stories$`)),
					resource.TestCheckResourceAttr(tf, "cards.#", "5"),
					resource.TestCheckResourceAttr(tf, "cards.0.work_item_type", "User Story"),
					resource.TestCheckResourceAttr(tf, "cards.0.field_identifier", "System.Id"),
					resource.TestCheckNoResourceAttr(tf, "cards.0.display_format"),
					resource.TestCheckResourceAttr(tf, "cards.1.field_identifier", "System.Title"),
					resource.TestCheckResourceAttr(tf, "cards.2.field_identifier", "System.AssignedTo"),
					resource.TestCheckResourceAttr(tf, "cards.2.display_format", "AvatarOnly"),
					resource.TestCheckResourceAttr(tf, "cards.3.field_identifier", "System.State"),
					resource.TestCheckResourceAttr(tf, "cards.4.field_identifier", "Microsoft.VSTS.Scheduling.StoryPoints"),
					checkBoardCardSettingsMatchService(tf),
				),
			},
			{
				Config:             hclBoardCardSettingsFirst(projectID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBoardCardSettingsSecond(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "cards.#", "4"),
					resource.TestCheckResourceAttr(tf, "cards.0.field_identifier", "System.Title"),
					resource.TestCheckResourceAttr(tf, "cards.1.field_identifier", "System.AssignedTo"),
					resource.TestCheckResourceAttr(tf, "cards.1.display_format", "FullName"),
					resource.TestCheckResourceAttr(tf, "cards.2.field_identifier", "System.Tags"),
					resource.TestCheckResourceAttr(tf, "cards.3.field_identifier", "System.State"),
					checkBoardCardSettingsMatchService(tf),
				),
			},
			{
				Config:             hclBoardCardSettingsSecond(projectID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccBoardCardSettingsResource_rejected checks the validators: fields of
// one work item type split by another type's, and a field listed twice.
func TestAccBoardCardSettingsResource_rejected(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBoardCardSettingsRaw(projectID, `
    { work_item_type = "User Story", field_identifier = "System.Id" },
    { work_item_type = "Bug", field_identifier = "System.Id" },
    { work_item_type = "User Story", field_identifier = "System.Title" },`),
				ExpectError: regexp.MustCompile(`(?s)Card fields of one work item type must be listed together`),
			},
			{
				Config: hclBoardCardSettingsRaw(projectID, `
    { work_item_type = "User Story", field_identifier = "System.Id" },
    { work_item_type = "User Story", field_identifier = "System.Id" },`),
				ExpectError: regexp.MustCompile(`(?s)Duplicate card field`),
			},
			{
				Config: hclBoardCardSettingsRaw(projectID, `
    { work_item_type = "User Story", field_identifier = "System.Id" },`),
				ExpectError: regexp.MustCompile(`(?s)Card fields must include the title`),
			},
			{
				Config:      hclBoardCardSettingsRaw(projectID, ``),
				ExpectError: regexp.MustCompile(`(?s)cards.*at least 1`),
			},
		},
	})
}

func hclBoardCardSettingsFirst(projectID string) string {
	return hclBoardCardSettingsRaw(projectID, `
    { work_item_type = "User Story", field_identifier = "System.Id" },
    { work_item_type = "User Story", field_identifier = "System.Title" },
    { work_item_type = "User Story", field_identifier = "System.AssignedTo", display_format = "AvatarOnly" },
    { work_item_type = "User Story", field_identifier = "System.State" },
    { work_item_type = "User Story", field_identifier = "Microsoft.VSTS.Scheduling.StoryPoints" },`)
}

func hclBoardCardSettingsSecond(projectID string) string {
	return hclBoardCardSettingsRaw(projectID, `
    { work_item_type = "User Story", field_identifier = "System.Title" },
    { work_item_type = "User Story", field_identifier = "System.AssignedTo", display_format = "FullName" },
    { work_item_type = "User Story", field_identifier = "System.Tags" },
    { work_item_type = "User Story", field_identifier = "System.State" },`)
}

// hclBoardCardSettingsRaw is a card settings resource on the Stories board of
// the fixture project's default team with the given elements of the cards list.
func hclBoardCardSettingsRaw(projectID, cards string) string {
	return hclBoardCardSettingsBase(projectID) + fmt.Sprintf(`
resource "betterado_board_card_settings" "test" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  board      = "Stories"

  cards = %s
}
`, "["+cards+"\n  ]")
}
