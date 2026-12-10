//go:build all || data_release || data_release_agent_artifacts || data_release_approval_history

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	releaseInstanceAccStageName   = "Stage1"
	releaseInstanceAccDescription = "Created by the release instance acceptance tests"
	// releaseInstanceAccApprovalWait bounds the wait for the service to create the approval step of a started stage.
	releaseInstanceAccApprovalWait = 90 * time.Second
)

// releaseInstanceAccFixture is a release the acceptance tests of the release instance data sources read.
// Terraform cannot create a release (a person or a trigger does), so the fixture creates one through the SDK.
type releaseInstanceAccFixture struct {
	ProjectID      string
	DefinitionID   int
	DefinitionName string
	ReleaseID      int
	ReleaseName    string
	EnvironmentID  int
	// ApprovalStepID is the pre-deployment approval step of the started stage; zero when the stage was not started.
	ApprovalStepID int
}

// releaseInstanceAccSetup creates a release definition with one manual stage (a project group is its
// pre-deployment approver) in the shared fixture project and a release of it. No agent is needed: the
// stage is created manual, so nothing deploys. With startStage the stage is started, which makes the
// service create its pre-deployment approval step and leave it pending. The definition, and with it the
// release, is force-deleted when the test ends.
func releaseInstanceAccSetup(t *testing.T, startStage bool) releaseInstanceAccFixture {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live fixture")
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("releaseInstanceAccSetup: build client: %v", err)
	}
	projectID := resolveOrCreateFixtureProject(t, clients).Id.String()
	approverID := resolveApproverIdentity(t, clients, projectID)

	noConditions := []releaseapi.Condition{}
	phases := []interface{}{agentlessPhase()}
	stage := releaseapi.ReleaseDefinitionEnvironment{
		Name:                converter.String(releaseInstanceAccStageName),
		Rank:                converter.Int(1),
		Conditions:          &noConditions,
		DeployPhases:        &phases,
		PreDeployApprovals:  realManualApproval(approverID, 1, approvalOptions("beforeGates", 60, 1, true, false)),
		PostDeployApprovals: realManualApproval(approverID, 1, nil),
		RetentionPolicy:     retention(7, 2, false),
		EnvironmentOptions:  environmentOptions("Never", false, false, false),
		ExecutionPolicy:     executionPolicy(1, 0),
	}
	definitionName := testutils.GenerateResourceName() + "-relinst"
	definition, err := clients.ReleaseClient.CreateReleaseDefinition(context.Background(), releaseapi.CreateReleaseDefinitionArgs{
		Project: &projectID,
		ReleaseDefinition: &releaseapi.ReleaseDefinition{
			Name:         converter.String(definitionName),
			Environments: &[]releaseapi.ReleaseDefinitionEnvironment{stage},
		},
	})
	if err != nil || definition == nil || definition.Id == nil {
		t.Fatalf("releaseInstanceAccSetup: CreateReleaseDefinition: %v", err)
	}
	definitionID := *definition.Id
	t.Cleanup(func() {
		// ForceDelete also cancels what is in progress and removes the releases of the definition.
		if err := clients.ReleaseClient.DeleteReleaseDefinition(context.Background(), releaseapi.DeleteReleaseDefinitionArgs{
			Project: &projectID, DefinitionId: &definitionID, ForceDelete: converter.Bool(true),
		}); err != nil {
			t.Logf("fixture cleanup: DeleteReleaseDefinition(%d): %v", definitionID, err)
		}
	})

	manual := releaseapi.ReleaseReasonValues.Manual
	created, err := clients.ReleaseClient.CreateRelease(context.Background(), releaseapi.CreateReleaseArgs{
		Project: &projectID,
		ReleaseStartMetadata: &releaseapi.ReleaseStartMetadata{
			DefinitionId:       &definitionID,
			Description:        converter.String(releaseInstanceAccDescription),
			IsDraft:            converter.Bool(false),
			Reason:             &manual,
			ManualEnvironments: &[]string{releaseInstanceAccStageName},
		},
	})
	if err != nil || created == nil || created.Id == nil || created.Environments == nil || len(*created.Environments) == 0 || (*created.Environments)[0].Id == nil {
		t.Fatalf("releaseInstanceAccSetup: CreateRelease: %v (%+v)", err, created)
	}
	fixture := releaseInstanceAccFixture{
		ProjectID:      projectID,
		DefinitionID:   definitionID,
		DefinitionName: definitionName,
		ReleaseID:      *created.Id,
		ReleaseName:    converter.ToString(created.Name, ""),
		EnvironmentID:  *(*created.Environments)[0].Id,
	}
	if startStage {
		fixture.ApprovalStepID = releaseInstanceAccStartStage(t, clients, fixture)
	}
	return fixture
}

// releaseInstanceAccStartStage starts the stage of the release and returns the ID of the pre-deployment
// approval step the service creates for it.
func releaseInstanceAccStartStage(t *testing.T, clients *client.AggregatedClient, fixture releaseInstanceAccFixture) int {
	t.Helper()
	inProgress := releaseapi.EnvironmentStatusValues.InProgress
	if _, err := clients.ReleaseClient.UpdateReleaseEnvironment(context.Background(), releaseapi.UpdateReleaseEnvironmentArgs{
		Project:               &fixture.ProjectID,
		ReleaseId:             &fixture.ReleaseID,
		EnvironmentId:         &fixture.EnvironmentID,
		EnvironmentUpdateData: &releaseapi.ReleaseEnvironmentUpdateMetadata{Status: &inProgress, Comment: converter.String("started by the acceptance test")},
	}); err != nil {
		t.Fatalf("releaseInstanceAccStartStage: UpdateReleaseEnvironment: %v", err)
	}
	deadline := time.Now().Add(releaseInstanceAccApprovalWait)
	for {
		rel, err := clients.ReleaseClient.GetRelease(context.Background(), releaseapi.GetReleaseArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			t.Fatalf("releaseInstanceAccStartStage: GetRelease: %v", err)
		}
		if rel != nil && rel.Environments != nil {
			for _, env := range *rel.Environments {
				if env.Id != nil && *env.Id == fixture.EnvironmentID && env.PreDeployApprovals != nil {
					for _, approval := range *env.PreDeployApprovals {
						if approval.Id != nil {
							return *approval.Id
						}
					}
				}
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("releaseInstanceAccStartStage: no approval step appeared within %s", releaseInstanceAccApprovalWait)
		}
		time.Sleep(2 * time.Second)
	}
}

// releaseInstanceAccVsrmURL is the base URL of the release (vsrm) host.
func releaseInstanceAccVsrmURL() string {
	return strings.Replace(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "//dev.azure.com", "//vsrm.dev.azure.com", 1)
}

// releaseInstanceAccCheckReleaseKept is the CheckDestroy of the tests: a data source is read-only, so the
// release it read must still exist after the destroy.
func releaseInstanceAccCheckReleaseKept(fixture releaseInstanceAccFixture) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		rel, err := clients.ReleaseClient.GetRelease(context.Background(), releaseapi.GetReleaseArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			return fmt.Errorf("the release %d was read by a data source and must survive the destroy: %w", fixture.ReleaseID, err)
		}
		if rel == nil || rel.Id == nil {
			return fmt.Errorf("the release %d no longer exists after the destroy", fixture.ReleaseID)
		}
		return nil
	}
}
