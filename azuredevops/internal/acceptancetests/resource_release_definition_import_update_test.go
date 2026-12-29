//go:build (all || resource_release_definition) && !exclude_resource_release_definition

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionImportFixture creates, outside Terraform, a definition with a plain and a secret variable on the
// pipeline and on its stage, and an artifact whose default version is the latest build of a branch.
func releaseDefinitionImportFixture(t *testing.T, clients *client.AggregatedClient, fixture SharedFixtureResult, name string) (definitionID, stageID int) {
	t.Helper()
	automated := &release.ReleaseDefinitionApprovals{Approvals: &[]release.ReleaseDefinitionApprovalStep{
		{IsAutomated: converter.Bool(true), Rank: converter.Int(1)},
	}}
	ref := func(id string) release.ArtifactSourceReference { return release.ArtifactSourceReference{Id: &id} }
	phases := []interface{}{agentlessPhase()}
	created, err := clients.ReleaseClient.CreateReleaseDefinition(context.Background(), release.CreateReleaseDefinitionArgs{
		Project: &fixture.ProjectID,
		ReleaseDefinition: &release.ReleaseDefinition{
			Name: &name, Path: converter.String(`\`), Description: converter.String("made in the portal"),
			ReleaseNameFormat: converter.String("Release-$(rev:r)"),
			Variables: &map[string]release.ConfigurationVariableValue{
				"DEF_PLAIN":  {Value: converter.String("plain")},
				"DEF_SECRET": {Value: converter.String("def-super-secret"), IsSecret: converter.Bool(true)},
			},
			Artifacts: &[]release.Artifact{{
				Alias: converter.String("_build"), Type: converter.String("Build"), IsPrimary: converter.Bool(true),
				DefinitionReference: &map[string]release.ArtifactSourceReference{
					"definition":           ref(strconv.Itoa(fixture.BuildDefinitionID)),
					"project":              ref(fixture.ProjectID),
					"defaultVersionType":   ref("latestWithBranchAndTagsType"),
					"defaultVersionBranch": ref("refs/heads/main"),
				},
			}},
			Environments: &[]release.ReleaseDefinitionEnvironment{{
				Name: converter.String("Production"), Rank: converter.Int(1), DeployPhases: &phases,
				PreDeployApprovals: automated, PostDeployApprovals: automated, RetentionPolicy: retention(30, 3, true),
				Variables: &map[string]release.ConfigurationVariableValue{
					"STAGE_PLAIN":  {Value: converter.String("stage-plain")},
					"STAGE_SECRET": {Value: converter.String("stage-super-secret"), IsSecret: converter.Bool(true)},
				},
			}},
		},
	})
	if err != nil {
		t.Fatalf("creating the definition to import: %v", err)
	}
	if created == nil || created.Id == nil || created.Environments == nil || len(*created.Environments) != 1 || (*created.Environments)[0].Id == nil {
		t.Fatal("creating the definition to import returned no id for it or its stage")
	}
	id := *created.Id
	t.Cleanup(func() {
		err := clients.ReleaseClient.DeleteReleaseDefinition(context.Background(), release.DeleteReleaseDefinitionArgs{Project: &fixture.ProjectID, DefinitionId: &id})
		if err != nil && !utils.ResponseWasNotFound(err) {
			t.Logf("cleanup: deleting release definition %d: %v", id, err)
		}
	})
	return id, *(*created.Environments)[0].Id
}

// releaseDefinitionImportConfig matches the definition of the fixture, without a value for either secret.
func releaseDefinitionImportConfig(name string, fixture SharedFixtureResult, description string) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name        = %[1]q
  project_id  = %[2]q
  description = %[4]q

  variables = {
    DEF_PLAIN  = { value = "plain" }
    DEF_SECRET = { is_secret = true }
  }

  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true
    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  stages = [{
    name = "Production"
    rank = 1
    variables = {
      STAGE_PLAIN  = { value = "stage-plain" }
      STAGE_SECRET = { is_secret = true }
    }
  }]
}
`, name, fixture.ProjectID, fixture.BuildDefinitionID, description)
}

// releaseDefinitionImportCheckLive checks what an update must not lose. The service never returns the value of a secret,
// so this shows only that each variable is still a secret: that its value survived has to be seen in a deployment.
func releaseDefinitionImportCheckLive(s *terraform.State) error {
	def, err := releaseDefinitionExtLiveDefinition(s)
	if err != nil {
		return err
	}
	if def.Variables == nil || def.Environments == nil || len(*def.Environments) != 1 || (*def.Environments)[0].Variables == nil || def.Artifacts == nil || len(*def.Artifacts) != 1 {
		return fmt.Errorf("the definition lost its variables, its stage or its artifact")
	}
	for name, vars := range map[string]map[string]release.ConfigurationVariableValue{"DEF_SECRET": *def.Variables, "STAGE_SECRET": *(*def.Environments)[0].Variables} {
		if v, ok := vars[name]; !ok || !converter.ToBool(v.IsSecret, false) {
			return fmt.Errorf("%s is no longer a secret variable of the definition", name)
		}
	}
	if got := converter.ToString((*def.Variables)["DEF_PLAIN"].Value, ""); got != "plain" {
		return fmt.Errorf("DEF_PLAIN is %q, want plain", got)
	}
	refs := (*def.Artifacts)[0].DefinitionReference
	if refs == nil {
		return fmt.Errorf("the artifact lost its definition reference")
	}
	for key, want := range map[string]string{"defaultVersionType": "latestWithBranchAndTagsType", "defaultVersionBranch": "refs/heads/main"} {
		if got := converter.ToString((*refs)[key].Id, ""); got != want {
			return fmt.Errorf("%s is %q after the update, want %q", key, got, want)
		}
	}
	return nil
}

// TestAccReleaseDefinition_importThenUpdate imports a definition made outside Terraform, by project name, and changes only
// its description: the secrets stay secret, the artifact keeps its default version, and an edit made afterwards to a plain
// variable shows in the plan.
func TestAccReleaseDefinition_importThenUpdate(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	testutils.PreCheck(t, nil)
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: &fixture.ProjectID})
	if err != nil {
		t.Fatalf("reading the fixture project: %v", err)
	}
	name := testutils.GenerateResourceName()
	id, stageID := releaseDefinitionImportFixture(t, clients, fixture, name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config:             releaseDefinitionImportConfig(name, fixture, "made in the portal"),
				ResourceName:       releaseDefinitionExtNode,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateId:      fmt.Sprintf("%s/%d", *project.Name, id),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["project_id"] != fixture.ProjectID {
						return fmt.Errorf("the import did not resolve the project name to its ID: %v", states)
					}
					return nil
				},
			},
			{Config: releaseDefinitionImportConfig(name, fixture, "made in the portal"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: releaseDefinitionImportConfig(name, fixture, "changed by terraform"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "id", strconv.Itoa(id)),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "description", "changed by terraform"),
					releaseDefinitionImportCheckLive,
					// The stage is still the same one: its permissions, history and secrets hang on its id.
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						if got := converter.ToInt((*def.Environments)[0].Id, 0); got != stageID {
							return fmt.Errorf("the update gave the stage id %d, it was %d", got, stageID)
						}
						return resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.id", strconv.Itoa(stageID))(s)
					},
				),
			},
			{Config: releaseDefinitionImportConfig(name, fixture, "changed by terraform"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				PreConfig: func() {
					def, err := clients.ReleaseClient.GetReleaseDefinition(context.Background(), release.GetReleaseDefinitionArgs{Project: &fixture.ProjectID, DefinitionId: &id})
					if err != nil {
						t.Fatalf("reading definition %d: %v", id, err)
					}
					(*def.Variables)["DEF_PLAIN"] = release.ConfigurationVariableValue{Value: converter.String("edited in the portal")}
					if _, err := clients.ReleaseClient.UpdateReleaseDefinition(context.Background(), release.UpdateReleaseDefinitionArgs{Project: &fixture.ProjectID, ReleaseDefinition: def}); err != nil {
						t.Fatalf("editing definition %d: %v", id, err)
					}
				},
				Config:             releaseDefinitionImportConfig(name, fixture, "changed by terraform"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: releaseDefinitionImportConfig(name, fixture, "changed by terraform"), Check: releaseDefinitionImportCheckLive},
			{Config: releaseDefinitionImportConfig(name, fixture, "changed by terraform"), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
