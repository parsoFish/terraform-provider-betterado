package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/operations"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// ── helpers ──────────────────────────────────────────────────────────────────

// SharedFixtureProjectName is the single, PERSISTENT ADO project all release
// acceptance fixtures share. It is the SAME long-lived project that hosts the
// standing demo — reused for both so live acceptance tests can run immediately
// without creating a project (the org sits at the 1000-project cap; creates fail
// — see brain theme 2026-06-20-ado-org-project-limit-blocks-test-creates).
//
// It is REUSED across runs and NEVER deleted: ADO soft-deletes projects (28-day
// retention) and soft-deleted projects count toward the 1000-project cap, so a
// create+delete per run fills the recycle bin and eventually blocks all project
// creation org-wide. Per-run sub-resources (repo, build def, variable groups,
// release def, work-item query) are created with unique `test-acc-*` names and
// torn down in t.Cleanup — they don't count toward the project cap and never
// touch the standing-demo's own resources (different names/IDs). Allowlisted in
// the sweeper (keepProjects) so it is never reaped.
const SharedFixtureProjectName = "betterado-standing-demo"

// resolveOrCreateFixtureProject returns the shared persistent fixture project.
// It NEVER creates, auto-discovers, or substitutes a project: the fixture is
// long-lived shared infrastructure (it hosts the standing demo), and any
// "helpful" fallback turns a missing fixture into live writes against whatever
// project the fallback picks — on 2026-07-02 an auto-discover fallback ran
// terraform apply/destroy inside an unrelated real project after the fixture
// was accidentally soft-deleted. If the lookup fails, fail loudly: the operator
// restores the project from the ADO recycle bin (28-day retention).
func resolveOrCreateFixtureProject(t *testing.T, clients *client.AggregatedClient) *core.TeamProject {
	t.Helper()

	existing, err := clients.CoreClient.GetProject(sharedFixtureContext(), core.GetProjectArgs{
		ProjectId: converter.String(SharedFixtureProjectName),
	})
	if err != nil || existing == nil || existing.Id == nil {
		t.Fatalf("SharedReleaseFixture: fixture project %q not found (%v). "+
			"DO NOT create, auto-discover, or substitute another project — restore the fixture "+
			"from the ADO recycle bin (Organization settings → Projects) and re-run.",
			SharedFixtureProjectName, err)
	}
	return existing
}

func deleteFixtureProject(clients *client.AggregatedClient, projectID string) error {
	id, err := uuid.Parse(projectID)
	if err != nil {
		return fmt.Errorf("invalid project UUID %s: %w", projectID, err)
	}

	var operationRef *operations.OperationReference
	err = retry.Retry(sharedFixtureContext(), retry.Options{
		What:      "the project to accept the delete",
		Timeout:   5 * time.Minute,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) error {
		var deleteErr error
		operationRef, deleteErr = clients.CoreClient.QueueDeleteProject(ctx, core.QueueDeleteProjectArgs{
			ProjectId: &id,
		})
		return deleteErr
	})
	if err != nil {
		return err
	}

	err = retry.UntilState(sharedFixtureContext(), retry.Options{
		What:        "the project delete to finish",
		Timeout:     10 * time.Minute,
		Delay:       10 * time.Second,
		Interval:    10 * time.Second,
		MaxInterval: retry.DefaultMaxInterval,
	}, retry.StateSet{
		Pending: []string{
			string(operations.OperationStatusValues.InProgress),
			string(operations.OperationStatusValues.Queued),
			string(operations.OperationStatusValues.NotSet),
		},
		Target: []string{
			string(operations.OperationStatusValues.Failed),
			string(operations.OperationStatusValues.Succeeded),
			string(operations.OperationStatusValues.Cancelled),
		},
	}, func(ctx context.Context) (string, error) {
		ret, err := clients.OperationsClient.GetOperation(ctx, operations.GetOperationArgs{
			OperationId: operationRef.Id,
			PluginId:    operationRef.PluginId,
		})
		if err != nil {
			return "", err
		}
		return string(*ret.Status), nil
	})
	if err != nil {
		return retry.Wrapf(err, "waiting for project delete")
	}
	return nil
}

// mustParseUUID parses an ADO project/resource UUID inside a fixture, failing the
// test on a malformed value. Keeps the error checked (errcheck check-blank clean)
// while still being usable inline in a struct literal.
func mustParseUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatalf("fixture: parsing UUID %q: %v", s, err)
	}
	return id
}

func createFixtureRepo(t *testing.T, clients *client.AggregatedClient, projectID, name string) *git.GitRepository {
	t.Helper()
	repo, err := clients.GitReposClient.CreateRepository(sharedFixtureContext(), git.CreateRepositoryArgs{
		GitRepositoryToCreate: &git.GitRepositoryCreateOptions{
			Name: converter.String(name + "-repo"),
			Project: &core.TeamProjectReference{
				Id: func() *uuid.UUID { id := mustParseUUID(t, projectID); return &id }(),
			},
		},
		Project: &projectID,
	})
	if err != nil {
		t.Fatalf("SharedReleaseFixture: CreateRepository: %v", err)
	}
	return repo
}

func createFixtureBuildDefinition(t *testing.T, clients *client.AggregatedClient, projectID, repoID, name string) *build.BuildDefinition {
	t.Helper()
	repoType := "TfsGit"
	ymlPath := "azure-pipelines.yml"
	defaultBranch := "refs/heads/main"
	agentPool := "Azure Pipelines"
	defName := name + "-build"
	def := &build.BuildDefinition{
		Name: converter.String(defName),
		Queue: &build.AgentPoolQueue{
			Pool: &build.TaskAgentPoolReference{
				Name: converter.String(agentPool),
			},
		},
		Repository: &build.BuildRepository{
			Type:          converter.String(repoType),
			Id:            converter.String(repoID),
			DefaultBranch: converter.String(defaultBranch),
			Properties: &map[string]string{
				"reportBuildStatus": "true",
			},
		},
		Process: &build.YamlProcess{
			YamlFilename: converter.String(ymlPath),
		},
	}
	created, err := clients.BuildClient.CreateDefinition(sharedFixtureContext(), build.CreateDefinitionArgs{
		Definition: def,
		Project:    &projectID,
	})
	if err != nil {
		t.Fatalf("SharedReleaseFixture: CreateDefinition: %v", err)
	}
	return created
}

func createFixtureVariableGroup(t *testing.T, clients *client.AggregatedClient, projectID, name string) *taskagent.VariableGroup {
	t.Helper()
	vgType := "Vsts"
	vgName := name + "-vg"
	vgParams := &taskagent.VariableGroupParameters{
		Name:        converter.String(vgName),
		Description: converter.String("shared fixture variable group"),
		Type:        converter.String(vgType),
		Variables: &map[string]interface{}{
			"FIXTURE_VAR": map[string]interface{}{
				"value":    "fixture-value",
				"isSecret": false,
			},
		},
		VariableGroupProjectReferences: &[]taskagent.VariableGroupProjectReference{
			{
				Name:        converter.String(vgName),
				Description: converter.String("shared fixture variable group"),
				ProjectReference: &taskagent.ProjectReference{
					Id: func() *uuid.UUID { id := mustParseUUID(t, projectID); return &id }(),
				},
			},
		},
	}
	created, err := clients.TaskAgentClient.AddVariableGroup(sharedFixtureContext(), taskagent.AddVariableGroupArgs{
		VariableGroupParameters: vgParams,
	})
	if err != nil {
		t.Fatalf("SharedReleaseFixture: AddVariableGroup: %v", err)
	}
	return created
}

// SharedFixtureProjectID resolves the shared fixture project and returns its
// UUID. Fails the test loudly if the fixture is missing — it never creates,
// auto-discovers, or substitutes a project (see resolveOrCreateFixtureProject).
//
// REQUIRES: TF_ACC=1, AZDO_ORG_SERVICE_URL, AZDO_PERSONAL_ACCESS_TOKEN
func SharedFixtureProjectID(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live fixture")
	}
	testutils.PreCheck(t, nil)

	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	authProvider := azuredevops.NewAuthProviderPAT(pat)
	clients, err := client.GetAzdoClient(sharedFixtureContext(), authProvider, orgURL)
	if err != nil {
		t.Fatalf("SharedFixtureProjectID: GetAzdoClient: %v", err)
	}

	project := resolveOrCreateFixtureProject(t, clients)
	return project.Id.String()
}

// Fails loudly if the fixture project is not found — the org must have a
// betterado-standing-demo project for the live tests to be valid.
func ResolveFixtureProjectID(t *testing.T) string {
	t.Helper()

	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")

	projectName := SharedFixtureProjectName
	if override := os.Getenv("AZDO_TEST_EXISTING_PROJECT"); override != "" {
		projectName = override
	}

	azdoClient, err := client.GetAzdoClient(sharedFixtureContext(), azuredevops.NewAuthProviderPAT(pat), orgURL)
	if err != nil {
		t.Fatalf("ResolveFixtureProjectID: GetAzdoClient: %v", err)
	}
	p, err := azdoClient.CoreClient.GetProject(sharedFixtureContext(), core.GetProjectArgs{
		ProjectId: &projectName,
	})
	if err != nil || p == nil || p.Id == nil {
		t.Fatalf("ResolveFixtureProjectID: fixture project %q not found: %v. "+
			"Restore it from the ADO recycle bin before running live acceptance tests.",
			projectName, err)
	}
	t.Logf("ResolveFixtureProjectID: using project %q (%s)", *p.Name, p.Id)
	return p.Id.String()
}
