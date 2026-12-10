//go:build all || data_release_history || data_release_issues || data_release_tags || data_release_manual_intervention || data_release_manual_interventions || data_release_task_attachments

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	releaseRuntimeAccStageName   = "Stage1"
	releaseRuntimeAccDescription = "Created by the release runtime data source acceptance tests"
	// releaseRuntimeAccInstructions is the text of the manual intervention the fixture raises.
	releaseRuntimeAccInstructions = "Raised by an acceptance test, nobody needs to act"
	// releaseRuntimeAccWait bounds the wait for the service to start a stage and raise its intervention.
	releaseRuntimeAccWait = 3 * time.Minute

	// releaseRuntimeAccManualInterventionTaskID is the built-in "Manual Intervention" server task.
	releaseRuntimeAccManualInterventionTaskID = "bcb64569-d51a-4af0-9c01-ea5d05b3b622"
	// releaseRuntimeAccTagsLocationID is the resource location of the release tags route.
	releaseRuntimeAccTagsLocationID = "c5b602b6-d1b3-4363-8a51-94384f78068f"
)

// releaseRuntimeAccFixture is a release the acceptance tests of the release runtime data sources read.
// Terraform cannot create a release (a person or a trigger does), so the fixture creates one through the SDK.
type releaseRuntimeAccFixture struct {
	ProjectID     string
	DefinitionID  int
	ReleaseID     int
	EnvironmentID int
	// The following are set only when the stage was started (releaseRuntimeAccOptions.StartStage).
	InterventionID int
	PlanID         string
	AttemptID      int
}

// releaseRuntimeAccOptions says what the fixture release holds.
type releaseRuntimeAccOptions struct {
	// StartStage starts the manual stage. Its agentless phase holds a Manual Intervention task, so the
	// service raises a pending intervention and runs a deploy plan without any agent.
	StartStage bool
	// Tags are added to the release.
	Tags []string
}

// releaseRuntimeAccSetup creates a release definition with one manual stage in the shared fixture
// project and a release of it. No agent is needed: the stage is created manual, and when started its
// only job is an agentless Manual Intervention task. The definition, and with it the release, is
// force-deleted when the test ends.
func releaseRuntimeAccSetup(t *testing.T, opts releaseRuntimeAccOptions) releaseRuntimeAccFixture {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live fixture")
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("releaseRuntimeAccSetup: build client: %v", err)
	}
	projectID := resolveOrCreateFixtureProject(t, clients).Id.String()

	noConditions := []releaseapi.Condition{}
	phases := []interface{}{releaseRuntimeAccPhase()}
	stage := releaseapi.ReleaseDefinitionEnvironment{
		Name:                converter.String(releaseRuntimeAccStageName),
		Rank:                converter.Int(1),
		Conditions:          &noConditions,
		DeployPhases:        &phases,
		PreDeployApprovals:  releaseRuntimeAccAutomatedApprovals(),
		PostDeployApprovals: releaseRuntimeAccAutomatedApprovals(),
		RetentionPolicy:     retention(7, 2, false),
		EnvironmentOptions:  environmentOptions("Never", false, false, false),
		ExecutionPolicy:     executionPolicy(1, 0),
	}
	definition, err := clients.ReleaseClient.CreateReleaseDefinition(context.Background(), releaseapi.CreateReleaseDefinitionArgs{
		Project: &projectID,
		ReleaseDefinition: &releaseapi.ReleaseDefinition{
			Name:         converter.String(testutils.GenerateResourceName() + "-relrt"),
			Environments: &[]releaseapi.ReleaseDefinitionEnvironment{stage},
		},
	})
	if err != nil || definition == nil || definition.Id == nil {
		t.Fatalf("releaseRuntimeAccSetup: CreateReleaseDefinition: %v", err)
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
			Description:        converter.String(releaseRuntimeAccDescription),
			IsDraft:            converter.Bool(false),
			Reason:             &manual,
			ManualEnvironments: &[]string{releaseRuntimeAccStageName},
		},
	})
	if err != nil || created == nil || created.Id == nil || created.Environments == nil || len(*created.Environments) == 0 || (*created.Environments)[0].Id == nil {
		t.Fatalf("releaseRuntimeAccSetup: CreateRelease: %v (%+v)", err, created)
	}
	fixture := releaseRuntimeAccFixture{
		ProjectID:     projectID,
		DefinitionID:  definitionID,
		ReleaseID:     *created.Id,
		EnvironmentID: *(*created.Environments)[0].Id,
	}
	if len(opts.Tags) > 0 {
		releaseRuntimeAccAddTags(t, clients, fixture, opts.Tags)
	}
	if opts.StartStage {
		releaseRuntimeAccStartStage(t, clients, &fixture)
	}
	return fixture
}

// releaseRuntimeAccAutomatedApprovals is a pre- or post-deployment approval step the service resolves
// by itself, so a started stage does not wait for a person.
func releaseRuntimeAccAutomatedApprovals() *releaseapi.ReleaseDefinitionApprovals {
	return &releaseapi.ReleaseDefinitionApprovals{
		Approvals: &[]releaseapi.ReleaseDefinitionApprovalStep{
			{IsAutomated: converter.Bool(true), Rank: converter.Int(1)},
		},
	}
}

// releaseRuntimeAccPhase is an agentless (server) job with one Manual Intervention task.
func releaseRuntimeAccPhase() map[string]interface{} {
	taskID := uuid.MustParse(releaseRuntimeAccManualInterventionTaskID)
	return map[string]interface{}{
		"name":      "Agentless job",
		"rank":      1,
		"phaseType": "runOnServer",
		"deploymentInput": map[string]interface{}{
			"timeoutInMinutes":          0,
			"jobCancelTimeoutInMinutes": 1,
			"condition":                 "succeeded()",
		},
		"workflowTasks": []releaseapi.WorkflowTask{
			{
				Name:            converter.String("Manual Intervention"),
				TaskId:          &taskID,
				Version:         converter.String("8.*"),
				Enabled:         converter.Bool(true),
				AlwaysRun:       converter.Bool(false),
				ContinueOnError: converter.Bool(false),
				Condition:       converter.String("succeeded()"),
				DefinitionType:  converter.String("task"),
				Inputs: &map[string]string{
					"instructions": releaseRuntimeAccInstructions,
					"onTimeout":    "reject",
				},
			},
		},
	}
}

// releaseRuntimeAccAddTags adds tags to the release. The release SDK has no method for the route, so
// the request goes through the release host client of the SDK (POST releases/{id}/tags, body: the tags).
func releaseRuntimeAccAddTags(t *testing.T, clients *client.AggregatedClient, fixture releaseRuntimeAccFixture, tags []string) {
	t.Helper()
	impl, ok := clients.ReleaseClient.(*releaseapi.ClientImpl)
	if !ok {
		t.Fatalf("releaseRuntimeAccAddTags: release client is %T, want *release.ClientImpl", clients.ReleaseClient)
	}
	body, err := json.Marshal(tags)
	if err != nil {
		t.Fatalf("releaseRuntimeAccAddTags: %v", err)
	}
	resp, err := impl.Client.Send(context.Background(), http.MethodPost, uuid.MustParse(releaseRuntimeAccTagsLocationID), "7.1",
		map[string]string{"project": fixture.ProjectID, "releaseId": fmt.Sprint(fixture.ReleaseID)}, nil,
		bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		t.Fatalf("releaseRuntimeAccAddTags: %v", err)
	}
	_ = resp.Body.Close()
}

// releaseRuntimeAccStartStage starts the stage of the release and waits for the Manual Intervention
// task to raise its intervention; it records the intervention id, the deploy plan id and the attempt.
func releaseRuntimeAccStartStage(t *testing.T, clients *client.AggregatedClient, fixture *releaseRuntimeAccFixture) {
	t.Helper()
	inProgress := releaseapi.EnvironmentStatusValues.InProgress
	if _, err := clients.ReleaseClient.UpdateReleaseEnvironment(context.Background(), releaseapi.UpdateReleaseEnvironmentArgs{
		Project:               &fixture.ProjectID,
		ReleaseId:             &fixture.ReleaseID,
		EnvironmentId:         &fixture.EnvironmentID,
		EnvironmentUpdateData: &releaseapi.ReleaseEnvironmentUpdateMetadata{Status: &inProgress, Comment: converter.String("started by the acceptance test")},
	}); err != nil {
		t.Fatalf("releaseRuntimeAccStartStage: UpdateReleaseEnvironment: %v", err)
	}
	deadline := time.Now().Add(releaseRuntimeAccWait)
	for {
		interventions, err := clients.ReleaseClient.GetManualInterventions(context.Background(), releaseapi.GetManualInterventionsArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			t.Fatalf("releaseRuntimeAccStartStage: GetManualInterventions: %v", err)
		}
		rel, err := clients.ReleaseClient.GetRelease(context.Background(), releaseapi.GetReleaseArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			t.Fatalf("releaseRuntimeAccStartStage: GetRelease: %v", err)
		}
		planID, attempt := releaseRuntimeAccDeployPlan(rel, fixture.EnvironmentID)
		if interventions != nil && len(*interventions) > 0 && (*(*interventions)[0].Id) > 0 && planID != "" {
			fixture.InterventionID = *(*interventions)[0].Id
			fixture.PlanID, fixture.AttemptID = planID, attempt
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("releaseRuntimeAccStartStage: no manual intervention and deploy plan within %s", releaseRuntimeAccWait)
		}
		time.Sleep(3 * time.Second)
	}
}

// releaseRuntimeAccDeployPlan returns the plan id and the attempt of the latest deployment of the stage.
func releaseRuntimeAccDeployPlan(rel *releaseapi.Release, environmentID int) (string, int) {
	if rel == nil || rel.Environments == nil {
		return "", 0
	}
	for _, env := range *rel.Environments {
		if env.Id == nil || *env.Id != environmentID || env.DeploySteps == nil {
			continue
		}
		for _, step := range *env.DeploySteps {
			if step.Attempt == nil || step.ReleaseDeployPhases == nil {
				continue
			}
			for _, phase := range *step.ReleaseDeployPhases {
				if phase.RunPlanId != nil {
					return phase.RunPlanId.String(), *step.Attempt
				}
			}
		}
	}
	return "", 0
}

// releaseRuntimeAccVsrmURL is the base URL of the release (vsrm) host.
func releaseRuntimeAccVsrmURL() string {
	return strings.Replace(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "//dev.azure.com", "//vsrm.dev.azure.com", 1)
}

// releaseRuntimeAccCheckReleaseKept is the CheckDestroy of the tests: a data source is read-only, so the
// release it read must still exist after the destroy.
func releaseRuntimeAccCheckReleaseKept(fixture releaseRuntimeAccFixture) resource.TestCheckFunc {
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
