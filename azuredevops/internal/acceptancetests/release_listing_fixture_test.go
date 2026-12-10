//go:build all || data_releases || data_release_work_items

package acceptancetests

// release_listing_fixture_test.go: a release (a runtime instance) in the shared fixture project, for
// the release data sources. Terraform cannot create a release, so the test creates the definition
// and the release through the SDK and removes both when it ends.
//
// The release is started with every stage marked manual, so no deployment starts and no agent is
// needed. The service has no delete for a single release: deleting its definition removes the
// release with it, which is what the cleanup does.

import (
	"context"
	"os"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseInstanceFixtureResult names what releaseInstanceFixture created.
type releaseInstanceFixtureResult struct {
	ProjectID      string
	DefinitionID   int
	DefinitionName string
	ReleaseID      int
	BaseReleaseID  int // an earlier release of the same definition
	ReleaseName    string
	Description    string
	Clients        *client.AggregatedClient
}

// releaseInstanceFixture creates a release definition with one manual stage and one release of it in
// the shared fixture project. Both are deleted by t.Cleanup.
func releaseInstanceFixture(t *testing.T) releaseInstanceFixtureResult {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live fixture")
	}
	testutils.PreCheck(t, nil)

	clients, err := client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
	if err != nil {
		t.Fatalf("releaseInstanceFixture: GetAzdoClient: %v", err)
	}

	project := resolveOrCreateFixtureProject(t, clients)
	projectID := project.Id.String()
	defName := testutils.GenerateResourceName()
	stageName := "Manual"

	automatedApproval := &releaseapi.ReleaseDefinitionApprovals{
		Approvals: &[]releaseapi.ReleaseDefinitionApprovalStep{
			{IsAutomated: converter.Bool(true), Rank: converter.Int(1)},
		},
	}
	phases := []interface{}{agentlessPhase()}
	conditions := []releaseapi.Condition{}
	stage := releaseapi.ReleaseDefinitionEnvironment{
		Name:                converter.String(stageName),
		Rank:                converter.Int(1),
		Conditions:          &conditions,
		DeployPhases:        &phases,
		PreDeployApprovals:  automatedApproval,
		PostDeployApprovals: automatedApproval,
		RetentionPolicy:     retention(30, 3, false),
		EnvironmentOptions:  environmentOptions("OnlyOnFailure", false, false, false),
		ExecutionPolicy:     executionPolicy(1, 0),
	}
	definition, err := clients.ReleaseClient.CreateReleaseDefinition(context.Background(), releaseapi.CreateReleaseDefinitionArgs{
		Project: &projectID,
		ReleaseDefinition: &releaseapi.ReleaseDefinition{
			Name:              converter.String(defName),
			Path:              converter.String(`\`),
			ReleaseNameFormat: converter.String("Release-$(rev:r)"),
			Environments:      &[]releaseapi.ReleaseDefinitionEnvironment{stage},
		},
	})
	if err != nil {
		t.Fatalf("releaseInstanceFixture: CreateReleaseDefinition: %v", err)
	}
	if definition == nil || definition.Id == nil {
		t.Fatalf("releaseInstanceFixture: CreateReleaseDefinition returned no id")
	}
	definitionID := *definition.Id
	t.Cleanup(func() {
		if err := clients.ReleaseClient.DeleteReleaseDefinition(context.Background(), releaseapi.DeleteReleaseDefinitionArgs{
			Project:      &projectID,
			DefinitionId: &definitionID,
			ForceDelete:  converter.Bool(true),
		}); err != nil {
			t.Logf("fixture cleanup: DeleteReleaseDefinition(%d): %v", definitionID, err)
		}
	})

	description := "betterado release data source fixture"
	startRelease := func(what string) *releaseapi.Release {
		reason := releaseapi.ReleaseReasonValues.Manual
		created, err := clients.ReleaseClient.CreateRelease(context.Background(), releaseapi.CreateReleaseArgs{
			Project: &projectID,
			ReleaseStartMetadata: &releaseapi.ReleaseStartMetadata{
				DefinitionId:       &definitionID,
				Description:        &description,
				IsDraft:            converter.Bool(false),
				Reason:             &reason,
				ManualEnvironments: &[]string{stageName},
			},
		})
		if err != nil {
			t.Fatalf("releaseInstanceFixture: CreateRelease (%s): %v", what, err)
		}
		if created == nil || created.Id == nil || created.Name == nil {
			t.Fatalf("releaseInstanceFixture: CreateRelease (%s) returned no id or name", what)
		}
		return created
	}
	base := startRelease("base")
	created := startRelease("current")

	return releaseInstanceFixtureResult{
		ProjectID:      projectID,
		DefinitionID:   definitionID,
		DefinitionName: defName,
		ReleaseID:      *created.Id,
		BaseReleaseID:  *base.Id,
		ReleaseName:    *created.Name,
		Description:    description,
		Clients:        clients,
	}
}
