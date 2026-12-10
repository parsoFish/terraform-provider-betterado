//go:build all || data_release_definition_source_branches || data_release_definition_tags || data_release_deployment_resource || data_release_deployments || data_release_environment || data_release_environment_tasks

package acceptancetests

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	releaseTrackingAccStageName = "Stage1"
	// releaseTrackingAccDeployWait bounds the wait for the started stage to leave its in-progress states.
	releaseTrackingAccDeployWait = 4 * time.Minute
	// releaseTrackingAccAutomatedApprover is the placeholder identity of an automated approval step.
	releaseTrackingAccAutomatedApprover = "00000000-0000-0000-0000-000000000000"
)

// releaseTrackingAccDoesNotExist matches the service's answer for a release, definition or deployment resource
// that does not exist, or a stage ID that is not valid (the terminal wraps the message across lines).
var releaseTrackingAccDoesNotExist = regexp.MustCompile(`(?is)does\s+not\s+exist|could\s+not\s+be\s+found|is\s+not\s+valid`)

// releaseTrackingAccFixture is a release the acceptance tests of the release runtime data sources read.
// Terraform cannot create a release (a person or a trigger does), so the fixture creates one through the SDK.
type releaseTrackingAccFixture struct {
	ProjectID     string
	DefinitionID  int
	ReleaseID     int
	EnvironmentID int
	// DefinitionEnvironmentID is the stage's ID in the release definition.
	DefinitionEnvironmentID int
	// DeploymentID is the deployment of the started stage; zero when the stage was not started.
	DeploymentID int
}

// releaseTrackingAccSetup creates a release definition with one manual stage in the shared fixture project
// and a release of it. The stage runs one agentless (runOnServer) job with automated approvals, so a
// started stage deploys with no agent and no person. With startStage the stage is started and the call
// waits for the deployment to finish. The definition, and with it the release, is force-deleted when
// the test ends.
func releaseTrackingAccSetup(t *testing.T, startStage bool) releaseTrackingAccFixture {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live fixture")
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("releaseTrackingAccSetup: build client: %v", err)
	}
	projectID := resolveOrCreateFixtureProject(t, clients).Id.String()

	automated := func() *releaseapi.ReleaseDefinitionApprovals {
		return &releaseapi.ReleaseDefinitionApprovals{
			Approvals: &[]releaseapi.ReleaseDefinitionApprovalStep{{
				Approver:    &webapi.IdentityRef{Id: converter.String(releaseTrackingAccAutomatedApprover)},
				IsAutomated: converter.Bool(true),
				Rank:        converter.Int(1),
			}},
		}
	}
	noConditions := []releaseapi.Condition{}
	phases := []interface{}{agentlessPhase()}
	stage := releaseapi.ReleaseDefinitionEnvironment{
		Name:                converter.String(releaseTrackingAccStageName),
		Rank:                converter.Int(1),
		Conditions:          &noConditions,
		DeployPhases:        &phases,
		PreDeployApprovals:  automated(),
		PostDeployApprovals: automated(),
		RetentionPolicy:     retention(7, 2, false),
		EnvironmentOptions:  environmentOptions("Never", false, false, false),
		ExecutionPolicy:     executionPolicy(1, 0),
	}
	definition, err := clients.ReleaseClient.CreateReleaseDefinition(context.Background(), releaseapi.CreateReleaseDefinitionArgs{
		Project: &projectID,
		ReleaseDefinition: &releaseapi.ReleaseDefinition{
			Name:         converter.String(testutils.GenerateResourceName() + "-reltrack"),
			Environments: &[]releaseapi.ReleaseDefinitionEnvironment{stage},
		},
	})
	if err != nil || definition == nil || definition.Id == nil {
		t.Fatalf("releaseTrackingAccSetup: CreateReleaseDefinition: %v", err)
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
			Description:        converter.String("Created by the release tracking acceptance tests"),
			IsDraft:            converter.Bool(false),
			Reason:             &manual,
			ManualEnvironments: &[]string{releaseTrackingAccStageName},
		},
	})
	if err != nil || created == nil || created.Id == nil || created.Environments == nil || len(*created.Environments) == 0 || (*created.Environments)[0].Id == nil {
		t.Fatalf("releaseTrackingAccSetup: CreateRelease: %v (%+v)", err, created)
	}
	fixture := releaseTrackingAccFixture{
		ProjectID:               projectID,
		DefinitionID:            definitionID,
		ReleaseID:               *created.Id,
		EnvironmentID:           *(*created.Environments)[0].Id,
		DefinitionEnvironmentID: converter.ToInt((*created.Environments)[0].DefinitionEnvironmentId, 0),
	}
	if startStage {
		fixture.DeploymentID = releaseTrackingAccStartStage(t, clients, fixture)
	}
	return fixture
}

// releaseTrackingAccStartStage starts the stage of the release, waits until the stage has left its
// in-progress states and returns the ID of its deployment.
func releaseTrackingAccStartStage(t *testing.T, clients *client.AggregatedClient, fixture releaseTrackingAccFixture) int {
	t.Helper()
	inProgress := releaseapi.EnvironmentStatusValues.InProgress
	if _, err := clients.ReleaseClient.UpdateReleaseEnvironment(context.Background(), releaseapi.UpdateReleaseEnvironmentArgs{
		Project:               &fixture.ProjectID,
		ReleaseId:             &fixture.ReleaseID,
		EnvironmentId:         &fixture.EnvironmentID,
		EnvironmentUpdateData: &releaseapi.ReleaseEnvironmentUpdateMetadata{Status: &inProgress, Comment: converter.String("started by the acceptance test")},
	}); err != nil {
		t.Fatalf("releaseTrackingAccStartStage: UpdateReleaseEnvironment: %v", err)
	}
	deadline := time.Now().Add(releaseTrackingAccDeployWait)
	for {
		environment, err := clients.ReleaseClient.GetReleaseEnvironment(context.Background(), releaseapi.GetReleaseEnvironmentArgs{
			Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID, EnvironmentId: &fixture.EnvironmentID,
		})
		if err != nil {
			t.Fatalf("releaseTrackingAccStartStage: GetReleaseEnvironment: %v", err)
		}
		if environment != nil && environment.Status != nil && environment.DeploySteps != nil && len(*environment.DeploySteps) > 0 {
			switch *environment.Status {
			case releaseapi.EnvironmentStatusValues.Succeeded, releaseapi.EnvironmentStatusValues.PartiallySucceeded,
				releaseapi.EnvironmentStatusValues.Rejected, releaseapi.EnvironmentStatusValues.Canceled:
				if id := (*environment.DeploySteps)[0].DeploymentId; id != nil {
					return *id
				}
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("releaseTrackingAccStartStage: the stage did not finish within %s (%+v)", releaseTrackingAccDeployWait, environment)
		}
		time.Sleep(3 * time.Second)
	}
}

// releaseTrackingAccVsrmURL is the base URL of the release (vsrm) host.
func releaseTrackingAccVsrmURL() string {
	return strings.Replace(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "//dev.azure.com", "//vsrm.dev.azure.com", 1)
}

// releaseTrackingAccVsrmClient is an HTTP client bound to the release (vsrm) host, for the routes the SDK has no method for.
func releaseTrackingAccVsrmClient(ctx context.Context) (*azuredevops.Client, error) {
	connection := azuredevops.NewPatConnection(os.Getenv("AZDO_ORG_SERVICE_URL"), os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	return connection.GetClientByResourceAreaId(ctx, releaseapi.ResourceAreaId)
}

// releaseTrackingAccTagDefinition tags a release definition (PATCH definitions/{id}/tags/{tag}). The
// tag goes with the definition when the test removes it.
func releaseTrackingAccTagDefinition(t *testing.T, projectID string, definitionID int, tag string) {
	t.Helper()
	ctx := context.Background()
	vsrm, err := releaseTrackingAccVsrmClient(ctx)
	if err != nil {
		t.Fatalf("releaseTrackingAccTagDefinition: %v", err)
	}
	route := map[string]string{"project": projectID, "releaseDefinitionId": fmt.Sprint(definitionID), "tag": tag}
	resp, err := vsrm.Send(ctx, http.MethodPatch, uuid.MustParse("3d21b4c8-c32e-45b2-a7cb-770a369012f4"), "7.1-preview.1", route, nil, nil, "", "application/json", nil)
	if err != nil {
		t.Fatalf("releaseTrackingAccTagDefinition: PATCH tag %q on definition %d: %v", tag, definitionID, err)
	}
	_ = resp.Body.Close()
}

// releaseTrackingAccCheckDefinitionKept is the CheckDestroy of the tests: a data source is read-only, so the
// release definition (and its release) it read must still exist after the destroy.
func releaseTrackingAccCheckDefinitionKept(fixture releaseTrackingAccFixture) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		definition, err := clients.ReleaseClient.GetReleaseDefinition(context.Background(), releaseapi.GetReleaseDefinitionArgs{
			Project: &fixture.ProjectID, DefinitionId: &fixture.DefinitionID,
		})
		if err != nil {
			return fmt.Errorf("release definition %d was read by a data source and must survive the destroy: %w", fixture.DefinitionID, err)
		}
		if definition == nil || definition.Id == nil {
			return fmt.Errorf("release definition %d no longer exists after the destroy", fixture.DefinitionID)
		}
		return nil
	}
}

// releaseTrackingAccAttribute reads one attribute of a data source from the state.
func releaseTrackingAccAttribute(s *terraform.State, node, key string) (string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return "", fmt.Errorf("data source %s not found in state", node)
	}
	return rs.Primary.Attributes[key], nil
}

// mustReleaseTrackingAttr is the attribute's value, or the empty string when the data source is not in the state.
func mustReleaseTrackingAttr(s *terraform.State, node, key string) string {
	v, _ := releaseTrackingAccAttribute(s, node, key)
	return v
}
