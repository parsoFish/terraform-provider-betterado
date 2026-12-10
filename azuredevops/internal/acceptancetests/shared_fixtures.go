package acceptancetests

// shared_fixtures.go — canonical multi-stage release definition fixture for acceptance tests.
//
// SharedReleaseFixture provisions a real ADO project, Git repo, build definition, variable group,
// and a canonical multi-stage release definition that satisfies every known ADO REST API 7.x
// validity constraint:
//
//   - VS402877: every stage has BOTH pre_deploy_approval AND post_deploy_approval
//   - VS402982: every stage has a retention_policy block
//   - Correct permission key: EditReleaseEnvironment (not the stale EditReleaseStage)
//
// All resources are torn down via t.Cleanup so no orphaned cloud resources survive.
//
// AC3: if TF_ACC is not set the function calls t.Skip immediately, before any ADO API call.

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// SharedFixtureResult holds the IDs returned by SharedReleaseFixture.
// Consuming tests can reference these IDs in HCL via string interpolation or
// direct SDK calls.
type SharedFixtureResult struct {
	ProjectID           string
	RepoID              string
	BuildDefinitionID   int
	VariableGroupID     int
	ReleaseDefinitionID int
	// ApproverID is a REAL Azure DevOps identity (a project group), used as a
	// genuine manual approver on the canonical release definition — not the
	// zero-UUID automated placeholder. Consumers can assert against it.
	ApproverID string
	// VariableGroup2ID is a second variable group, linked at STAGE scope (QA) so
	// the env-level variable_groups option is exercised (ADO forbids linking the
	// same group at both pipeline and stage scope).
	VariableGroup2ID int
	// WorkItemQueryID backs the "Query Work Items" deployment-gate task.
	WorkItemQueryID string
}

// Non-default fixture constants. These are deliberately NOT the ADO defaults
// (30 days / 3 releases / retain=true, concurrency 1, etc.) so a read-back can
// PROVE the option was actually configured rather than left at its default.
const (
	fixtureApproverTimeoutMin = 1440 // 24h — non-default (default is 43200/30d)
)

// SharedReleaseFixture provisions a canonical multi-stage release definition
// and all its prerequisites in a fresh ADO project.
//
// REQUIRES: TF_ACC=1, AZDO_ORG_SERVICE_URL, AZDO_PERSONAL_ACCESS_TOKEN
//
// Every resource is registered with t.Cleanup for automatic teardown.
func SharedReleaseFixture(t *testing.T) SharedFixtureResult {
	t.Helper()

	// AC3: skip immediately if TF_ACC is not set — keep offline unit suite creds-free.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live fixture")
	}

	testutils.PreCheck(t, nil)

	// Build a dedicated ADO client from environment variables.
	// We build the client directly rather than relying on testutils.GetCheckClient() because
	// SharedReleaseFixture may be called from plain TestXxx functions that don't go
	// through the Terraform resource.Test lifecycle (whose PreCheck builds that client).
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	authProvider := azuredevops.NewAuthProviderPAT(pat)
	clients, err := client.GetAzdoClient(sharedFixtureContext(), authProvider, orgURL)
	if err != nil {
		t.Fatalf("SharedReleaseFixture: GetAzdoClient: %v", err)
	}

	name := testutils.GenerateResourceName()

	// ── 1. Resolve (or create once) the PERSISTENT shared project ────────────
	// The project is reused across runs and never deleted — see
	// SharedFixtureProjectName. Only the per-run sub-resources below are torn down.
	project := resolveOrCreateFixtureProject(t, clients)
	projectID := project.Id.String()

	// ── 2. Create Git repository ─────────────────────────────────────────────
	repo := createFixtureRepo(t, clients, projectID, name)
	repoID := repo.Id.String()
	// The project persists, so the per-run repo MUST be torn down explicitly.
	t.Cleanup(func() {
		repoUUID, err := uuid.Parse(repoID)
		if err != nil {
			return
		}
		if err := clients.GitReposClient.DeleteRepository(sharedFixtureContext(), git.DeleteRepositoryArgs{
			RepositoryId: &repoUUID,
		}); err != nil {
			t.Logf("fixture cleanup: DeleteRepository(%s): %v", repoID, err)
		}
	})

	// ── 3. Create build definition ───────────────────────────────────────────
	buildDef := createFixtureBuildDefinition(t, clients, projectID, repoID, name)
	buildDefID := *buildDef.Id

	t.Cleanup(func() {
		if err := clients.BuildClient.DeleteDefinition(sharedFixtureContext(), build.DeleteDefinitionArgs{
			Project:      &projectID,
			DefinitionId: &buildDefID,
		}); err != nil {
			t.Logf("fixture cleanup: DeleteDefinition(%d): %v", buildDefID, err)
		}
	})

	// ── 4. Create variable group ─────────────────────────────────────────────
	vg := createFixtureVariableGroup(t, clients, projectID, name)
	vgID := *vg.Id

	t.Cleanup(func() {
		if err := clients.TaskAgentClient.DeleteVariableGroup(sharedFixtureContext(), taskagent.DeleteVariableGroupArgs{
			ProjectIds: &[]string{projectID},
			GroupId:    &vgID,
		}); err != nil {
			t.Logf("fixture cleanup: DeleteVariableGroup(%d): %v", vgID, err)
		}
	})

	// ── 5. Create a SECOND variable group (linked at stage scope on QA) ───────
	vg2 := createFixtureVariableGroup(t, clients, projectID, name+"-2")
	vg2ID := *vg2.Id
	t.Cleanup(func() {
		if err := clients.TaskAgentClient.DeleteVariableGroup(sharedFixtureContext(), taskagent.DeleteVariableGroupArgs{
			ProjectIds: &[]string{projectID},
			GroupId:    &vg2ID,
		}); err != nil {
			t.Logf("fixture cleanup: DeleteVariableGroup(%d): %v", vg2ID, err)
		}
	})

	// ── 6. Create a work-item query (backs the deployment-gate task) ──────────
	queryID := createFixtureWorkItemQuery(t, clients, projectID, name)

	// ── 7. Resolve a REAL approver identity ───────────────────────────────────
	// Use a real project group (Project Administrators) as a genuine manual
	// approver instead of the zero-UUID automated placeholder, so the canonical
	// definition demonstrates a real approval gate a read-back can prove.
	approverID := resolveApproverIdentity(t, clients, projectID)

	// ── 8. Create canonical multi-stage release definition ────────────────────
	relDef := createFixtureReleaseDefinition(t, clients, projectID, buildDefID, vgID, vg2ID, approverID, queryID, name)
	relDefID := *relDef.Id

	t.Cleanup(func() {
		if err := clients.ReleaseClient.DeleteReleaseDefinition(sharedFixtureContext(), releaseapi.DeleteReleaseDefinitionArgs{
			Project:      &projectID,
			DefinitionId: &relDefID,
		}); err != nil {
			t.Logf("fixture cleanup: DeleteReleaseDefinition(%d): %v", relDefID, err)
		}
	})

	return SharedFixtureResult{
		ProjectID:           projectID,
		RepoID:              repoID,
		BuildDefinitionID:   buildDefID,
		VariableGroupID:     vgID,
		ReleaseDefinitionID: relDefID,
		ApproverID:          approverID,
		VariableGroup2ID:    vg2ID,
		WorkItemQueryID:     queryID,
	}
}

// resolveApproverIdentity returns a real Azure DevOps group identity GUID for the
// project — preferring "Project Administrators" — to use as a genuine manual
// approver. Uses IdentityClient.ListGroups (a registered location that works with
// a PAT; GetSelf's location is not registered on this org's vssps host).
func resolveApproverIdentity(t *testing.T, clients *client.AggregatedClient, projectID string) string {
	t.Helper()
	groups, err := clients.IdentityClient.ListGroups(sharedFixtureContext(), identity.ListGroupsArgs{
		ScopeIds: &projectID,
	})
	if err != nil {
		t.Fatalf("SharedReleaseFixture: IdentityClient.ListGroups: %v", err)
	}
	if groups == nil || len(*groups) == 0 {
		t.Fatalf("SharedReleaseFixture: no project groups found to use as an approver")
	}
	fallback := ""
	for _, g := range *groups {
		if g.Id == nil {
			continue
		}
		id := g.Id.String()
		if fallback == "" {
			fallback = id
		}
		if g.ProviderDisplayName != nil && strings.Contains(*g.ProviderDisplayName, "Project Administrators") {
			return id
		}
	}
	if fallback == "" {
		t.Fatalf("SharedReleaseFixture: no usable project group identity found")
	}
	return fallback
}

// resolveAgentQueueID returns the project's "Azure Pipelines" (Microsoft-hosted)
// agent queue id, for use as the agent job's pool. Every project gets this queue.
func resolveAgentQueueID(t *testing.T, clients *client.AggregatedClient, projectID string) int {
	t.Helper()
	const poolName = "Azure Pipelines"
	queues, err := clients.TaskAgentClient.GetAgentQueues(sharedFixtureContext(), taskagent.GetAgentQueuesArgs{
		Project:   &projectID,
		QueueName: converter.String(poolName),
	})
	if err != nil {
		t.Fatalf("SharedReleaseFixture: GetAgentQueues(%q): %v", poolName, err)
	}
	if queues == nil || len(*queues) == 0 || (*queues)[0].Id == nil {
		t.Fatalf("SharedReleaseFixture: agent queue %q not found in project", poolName)
	}
	return *(*queues)[0].Id
}

// createFixtureWorkItemQuery creates a shared work-item query (under "Shared
// Queries") whose id backs the "Query Work Items" deployment gate. The fixture
// lives in the shared project, which is never deleted, so the query is removed
// in t.Cleanup (registered before the release definition's, so it runs after it).
func createFixtureWorkItemQuery(t *testing.T, clients *client.AggregatedClient, projectID, name string) string {
	t.Helper()
	parent := "Shared Queries"
	q, err := clients.WorkItemTrackingClient.CreateQuery(sharedFixtureContext(), workitemtracking.CreateQueryArgs{
		Project: &projectID,
		Query:   &parent,
		PostedQuery: &workitemtracking.QueryHierarchyItem{
			Name:     converter.String(name + "-gate-query"),
			Wiql:     converter.String("SELECT [System.Id] FROM WorkItems WHERE [System.WorkItemType] = 'Bug'"),
			IsFolder: converter.Bool(false),
		},
	})
	if err != nil {
		t.Fatalf("SharedReleaseFixture: CreateQuery: %v", err)
	}
	if q == nil || q.Id == nil {
		t.Fatalf("SharedReleaseFixture: CreateQuery returned no id")
	}
	queryID := q.Id.String()
	t.Cleanup(func() {
		if err := clients.WorkItemTrackingClient.DeleteQuery(sharedFixtureContext(), workitemtracking.DeleteQueryArgs{
			Project: &projectID,
			Query:   &queryID,
		}); err != nil {
			t.Errorf("fixture cleanup: DeleteQuery(%s): %v", queryID, err)
		}
	})
	return queryID
}

// sharedFixtureContext is the context of the shared fixtures. They are built and
// torn down around a test, outside any Terraform request, and their cleanups
// run after the test's own context is cancelled, so none is derived from it.
func sharedFixtureContext() context.Context {
	return context.Background()
}
