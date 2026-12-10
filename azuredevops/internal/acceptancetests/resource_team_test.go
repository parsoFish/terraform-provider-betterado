//go:build (all || resource_team) && !exclude_resource_team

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
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// identityDescriptorPattern is the shape of a team's legacy identity descriptor.
var identityDescriptorPattern = regexp.MustCompile(`^Microsoft\.TeamFoundation\.Identity;S-1-9-`)

// teamImportID builds the "<project_id>/<team_id>" import address of a team.
func teamImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.ID, nil
	}
}

// teamImportStep imports the team and verifies every attribute round-trips.
func teamImportStep(tfNode string) resource.TestStep {
	return resource.TestStep{
		ResourceName:      tfNode,
		ImportState:       true,
		ImportStateVerify: true,
		ImportStateIdFunc: teamImportID(tfNode),
	}
}

// teamTopForDestroyCheck is how many teams of the fixture project one list call
// asks for; the project holds a handful.
const teamTopForDestroyCheck = 1000

// checkTeamDestroyed asserts through the API that every betterado_team of the
// test is gone. A deleted team disappears from the project's team list at once,
// but a GET by id can keep serving its identity for minutes (observed: a team
// removed from the list answered 200 for over five minutes after the DELETE
// returned 204), so the list is the authority.
func checkTeamDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("checkTeamDestroyed: building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.ID
		err := testutils.EventuallyGone(func() error {
			teams, listErr := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(teamTopForDestroyCheck),
			})
			if listErr != nil {
				return fmt.Errorf("listing the teams of project %s: %w", projectID, listErr)
			}
			if teams != nil {
				for _, team := range *teams {
					if team.Id != nil && strings.EqualFold(team.Id.String(), teamID) {
						return fmt.Errorf("team %s is still listed in project %s", teamID, projectID)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// checkTeamLive reads the team straight from the API and asserts what the
// service holds against what Terraform recorded.
func checkTeamLive(tfNode, wantName, wantDescription string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		team, err := clients.CoreClient.GetTeam(context.Background(), adocore.GetTeamArgs{
			ProjectId:      converter.String(projectID),
			TeamId:         converter.String(rs.Primary.ID),
			ExpandIdentity: converter.Bool(true),
		})
		if err != nil {
			return fmt.Errorf("reading team %s: %w", rs.Primary.ID, err)
		}
		// A GET by id keeps serving a team's previous name and description for
		// minutes after a rename (observed: still the old name 60 s later, flipping
		// between old and new), so the project's team list is the authority here,
		// as it is for the destroy check.
		teams, err := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
			ProjectId: converter.String(projectID),
			Top:       converter.Int(teamTopForDestroyCheck),
		})
		if err != nil {
			return fmt.Errorf("listing the teams of project %s: %w", projectID, err)
		}
		var listed *adocore.WebApiTeam
		if teams != nil {
			for i := range *teams {
				if t := &(*teams)[i]; t.Id != nil && strings.EqualFold(t.Id.String(), rs.Primary.ID) {
					listed = t
				}
			}
		}
		if listed == nil {
			return fmt.Errorf("team %s is not in the team list of project %s", rs.Primary.ID, projectID)
		}
		if listed.Name == nil || *listed.Name != wantName {
			return fmt.Errorf("live team name = %q, want %q", stringOrEmpty(listed.Name), wantName)
		}
		if listed.Description == nil || *listed.Description != wantDescription {
			return fmt.Errorf("live team description = %q, want %q", stringOrEmpty(listed.Description), wantDescription)
		}
		if team.ProjectName == nil || rs.Primary.Attributes["project_name"] != *team.ProjectName {
			return fmt.Errorf("project_name = %q, live = %v", rs.Primary.Attributes["project_name"], team.ProjectName)
		}
		if team.IdentityUrl == nil || rs.Primary.Attributes["identity_url"] != *team.IdentityUrl {
			return fmt.Errorf("identity_url = %q, live = %v", rs.Primary.Attributes["identity_url"], team.IdentityUrl)
		}
		if team.Identity == nil || team.Identity.Descriptor == nil || rs.Primary.Attributes["identity_descriptor"] != *team.Identity.Descriptor {
			return fmt.Errorf("identity_descriptor = %q, live identity = %v", rs.Primary.Attributes["identity_descriptor"], team.Identity)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		apiURL := fmt.Sprintf("%s/_apis/projects/%s/teams/%s?$expandIdentity=true&api-version=7.1", orgURL, projectID, rs.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team", apiURL, team)
		return nil
	}
}

// stringOrEmpty renders an optional API string for a failure message.
func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// checkTeamIdentityAttributes asserts the computed read-only attributes are set.
func checkTeamIdentityAttributes(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(tfNode, "project_name", SharedFixtureProjectName),
		resource.TestCheckResourceAttrSet(tfNode, "identity_url"),
		resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
		resource.TestMatchResourceAttr(tfNode, "identity_descriptor", identityDescriptorPattern),
	)
}

func TestAccTeam_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()
	description := "acceptance test team"

	tfNode := "betterado_team.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamBasicFixture(projectID, teamName, description),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "project_id", projectID),
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "description", description),
					checkTeamIdentityAttributes(tfNode),
					checkTeamLive(tfNode, teamName, description),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclTeamBasicFixture(projectID, teamName, description),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			teamImportStep(tfNode),
		},
	})
}

func TestAccTeam_update(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()
	teamDescription := "description"
	teamName2 := testutils.GenerateResourceName()
	teamDescription2 := "@@descriptionUpdate"

	tfNode := "betterado_team.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamBasicFixture(projectID, teamName, teamDescription),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "description", teamDescription),
					resource.TestCheckResourceAttrSet(tfNode, "administrators.#"),
					resource.TestCheckResourceAttrSet(tfNode, "members.#"),
					checkTeamIdentityAttributes(tfNode),
					checkTeamLive(tfNode, teamName, teamDescription),
				),
			},
			{
				Config: hclTeamBasicFixture(projectID, teamName2, teamDescription2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName2),
					resource.TestCheckResourceAttr(tfNode, "description", teamDescription2),
					resource.TestCheckResourceAttrSet(tfNode, "administrators.#"),
					checkTeamIdentityAttributes(tfNode),
					checkTeamLive(tfNode, teamName2, teamDescription2),
				),
			},
			{
				Config:             hclTeamBasicFixture(projectID, teamName2, teamDescription2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			teamImportStep(tfNode),
		},
	})
}

func TestAccTeam_membersUpdate(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	tfNode := "betterado_team.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamMembers(projectID, teamName, "Contributors"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "members.#", "1"),
				),
			},
			{
				Config:             hclTeamMembers(projectID, teamName, "Contributors"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTeamMembers(projectID, teamName, "Contributors", "Readers"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "members.#", "2"),
				),
			},
			teamImportStep(tfNode),
			{
				Config: hclTeamMembers(projectID, teamName, "Contributors"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "members.#", "1"),
				),
			},
		},
	})
}

func TestAccTeam_administratorsUpdate(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	tfNode := "betterado_team.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamAdministrators(projectID, teamName, "Contributors"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "administrators.#", "1"),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
				),
			},
			{
				Config:             hclTeamAdministrators(projectID, teamName, "Contributors"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTeamAdministrators(projectID, teamName, "Contributors", "Readers"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "administrators.#", "2"),
				),
			},
			teamImportStep(tfNode),
			{
				Config: hclTeamAdministrators(projectID, teamName, "Contributors"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "administrators.#", "1"),
				),
			},
		},
	})
}

func TestAccTeam_complete(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	tfNode := "betterado_team.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamComplete(projectID, teamName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", teamName),
					resource.TestCheckResourceAttr(tfNode, "administrators.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "members.#", "1"),
					resource.TestCheckResourceAttrSet(tfNode, "descriptor"),
					checkTeamIdentityAttributes(tfNode),
				),
			},
			{
				Config:             hclTeamComplete(projectID, teamName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			teamImportStep(tfNode),
		},
	})
}

// TestAccTeam_validation asserts the schema rejects at plan what the service
// would reject at apply, without creating anything.
func TestAccTeam_validation(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclTeamBasicFixture(projectID, teamName, strings.Repeat("a", 257)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)description.*at most 256`),
			},
			{
				Config:      hclTeamBlankMember(projectID, teamName, "   "),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be whitespace-only`),
			},
			{
				Config:      hclTeamBlankAdministrator(projectID, teamName, "   "),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be whitespace-only`),
			},
		},
	})
}

// hclTeamBasicFixture creates a team inside the standing-demo fixture project
// (no new project is provisioned: the project UUID is injected directly).
func hclTeamBasicFixture(projectID, teamName, description string) string {
	return fmt.Sprintf(`
resource "betterado_team" "test" {
  project_id  = %q
  name        = %q
  description = %q
}
`, projectID, teamName, description)
}

func hclTeamBlankMember(projectID, teamName, value string) string {
	return fmt.Sprintf(`
resource "betterado_team" "test" {
  project_id = %q
  name       = %q
  members    = [%q]
}
`, projectID, teamName, value)
}

func hclTeamBlankAdministrator(projectID, teamName, value string) string {
	return fmt.Sprintf(`
resource "betterado_team" "test" {
  project_id     = %q
  name           = %q
  administrators = [%q]
}
`, projectID, teamName, value)
}

// hclTeamGroupDescriptors declares one built-in project group data source per
// name and returns the descriptor expressions.
func hclTeamGroupDescriptors(projectID string, groups []string) (string, string) {
	var data, refs []string
	for i, g := range groups {
		data = append(data, fmt.Sprintf(`
data "betterado_group" "g%d" {
  project_id = %q
  name       = %q
}
`, i, projectID, g))
		refs = append(refs, fmt.Sprintf("data.betterado_group.g%d.descriptor", i))
	}
	return strings.Join(data, ""), strings.Join(refs, ",\n    ")
}

func hclTeamMembers(projectID, teamName string, groups ...string) string {
	data, refs := hclTeamGroupDescriptors(projectID, groups)
	return fmt.Sprintf(`
%s
resource "betterado_team" "test" {
  project_id  = %q
  name        = %q
  description = "Test sTeam"

  members = [
    %s
  ]
}
`, data, projectID, teamName, refs)
}

func hclTeamAdministrators(projectID, teamName string, groups ...string) string {
	data, refs := hclTeamGroupDescriptors(projectID, groups)
	return fmt.Sprintf(`
%s
resource "betterado_team" "test" {
  project_id  = %q
  name        = %q
  description = "Test sTeam"

  administrators = [
    %s
  ]
}
`, data, projectID, teamName, refs)
}

func hclTeamComplete(projectID, teamName string) string {
	data, _ := hclTeamGroupDescriptors(projectID, []string{"Contributors", "Readers"})
	return fmt.Sprintf(`
%s
resource "betterado_team" "test" {
  project_id  = %q
  name        = %q
  description = "Test sTeam"

  administrators = [
    data.betterado_group.g0.descriptor,
  ]

  members = [
    data.betterado_group.g1.descriptor
  ]
}
`, data, projectID, teamName)
}
