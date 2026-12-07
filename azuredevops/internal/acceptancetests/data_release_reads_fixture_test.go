//go:build all || data_release_approvals || data_release_changes

package acceptancetests

import (
	"fmt"
	"testing"
	"time"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseReadsAccTimeout bounds how long the fixture waits for the service to show the approval
// a new release creates (the release service is eventually consistent).
const releaseReadsAccTimeout = 90 * time.Second

// releaseReadsAccRelease is a release created for a test, outside Terraform: the release data
// sources read an instance, and Terraform cannot create one.
type releaseReadsAccRelease struct {
	ProjectID      string
	ApproverID     string
	DefinitionID   int
	DefinitionName string
	ReleaseID      int
	ReleaseName    string
	StageName      string
}

// releaseReadsAccStartRelease creates, in the shared fixture project, a release definition with
// one stage that starts when the release is created and waits for a pre-deployment approval by a
// project group, then creates a release of it. The stage has an agentless job, so no agent is
// needed: the release stops at the approval. Both are removed in t.Cleanup (the release is
// abandoned first, then the definition is force-deleted).
func releaseReadsAccStartRelease(t *testing.T) releaseReadsAccRelease {
	t.Helper()
	projectID := SharedFixtureProjectID(t)
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("release reads fixture: building the client: %v", err)
	}

	approverID := resolveApproverIdentity(t, clients, projectID)
	stageName := "Dev"
	defName := testutils.GenerateResourceName()

	phases := []interface{}{agentlessPhase()}
	conditions := []releaseapi.Condition{stageCondition("ReleaseStarted", "event", "")}
	def, err := clients.ReleaseClient.CreateReleaseDefinition(clients.Ctx, releaseapi.CreateReleaseDefinitionArgs{
		Project: &projectID,
		ReleaseDefinition: &releaseapi.ReleaseDefinition{
			Name: converter.String(defName),
			Environments: &[]releaseapi.ReleaseDefinitionEnvironment{{
				Name:                converter.String(stageName),
				Rank:                converter.Int(1),
				Conditions:          &conditions,
				DeployPhases:        &phases,
				PreDeployApprovals:  realManualApproval(approverID, 1, approvalOptions("beforeGates", 60, 1, true, false)),
				PostDeployApprovals: realManualApproval(approverID, 1, nil),
				RetentionPolicy:     retention(7, 2, false),
				EnvironmentOptions:  environmentOptions("Never", false, false, false),
				ExecutionPolicy:     executionPolicy(1, 1),
			}},
		},
	})
	if err != nil || def == nil || def.Id == nil {
		t.Fatalf("release reads fixture: creating the release definition: %v", err)
	}
	defID := *def.Id
	t.Cleanup(func() {
		force := true
		if err := clients.ReleaseClient.DeleteReleaseDefinition(clients.Ctx, releaseapi.DeleteReleaseDefinitionArgs{
			Project:      &projectID,
			DefinitionId: &defID,
			ForceDelete:  &force,
		}); err != nil {
			t.Logf("release reads fixture cleanup: DeleteReleaseDefinition(%d): %v", defID, err)
		}
	})

	description := "release reads acceptance fixture"
	reason := releaseapi.ReleaseReasonValues.Manual
	rel, err := clients.ReleaseClient.CreateRelease(clients.Ctx, releaseapi.CreateReleaseArgs{
		Project: &projectID,
		ReleaseStartMetadata: &releaseapi.ReleaseStartMetadata{
			DefinitionId: &defID,
			Description:  &description,
			IsDraft:      converter.Bool(false),
			Reason:       &reason,
		},
	})
	if err != nil || rel == nil || rel.Id == nil {
		t.Fatalf("release reads fixture: creating the release: %v", err)
	}
	relID := *rel.Id
	t.Cleanup(func() {
		abandoned := releaseapi.ReleaseStatusValues.Abandoned
		if _, err := clients.ReleaseClient.UpdateRelease(clients.Ctx, releaseapi.UpdateReleaseArgs{
			Project:   &projectID,
			ReleaseId: &relID,
			Release:   &releaseapi.Release{Id: &relID, Status: &abandoned},
		}); err != nil {
			t.Logf("release reads fixture cleanup: abandoning release %d: %v", relID, err)
		}
	})

	deadline := time.Now().Add(releaseReadsAccTimeout)
	for {
		approvals, err := clients.ReleaseClient.GetApprovals(clients.Ctx, releaseapi.GetApprovalsArgs{
			Project:          &projectID,
			ReleaseIdsFilter: &[]int{relID},
		})
		if err == nil && approvals != nil && len(approvals.Value) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("release reads fixture: no pending approval for release %d after %s (last error: %v)", relID, releaseReadsAccTimeout, err)
		}
		time.Sleep(3 * time.Second)
	}

	releaseName := fmt.Sprintf("Release-%d", relID)
	if rel.Name != nil {
		releaseName = *rel.Name
	}
	return releaseReadsAccRelease{
		ProjectID:      projectID,
		ApproverID:     approverID,
		DefinitionID:   defID,
		DefinitionName: defName,
		ReleaseID:      relID,
		ReleaseName:    releaseName,
		StageName:      stageName,
	}
}
