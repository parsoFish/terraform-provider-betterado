//go:build (all || data_pipeline_approvals) && !exclude_data_pipeline_approvals

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	pipelineApprovalsAccDataBase   = "data.betterado_pipeline_approvals."
	pipelineApprovalsAccWaitLimit  = 4 * time.Minute
	pipelineApprovalsAccPollPeriod = 5 * time.Second
	pipelineApprovalsAccComment    = "ship it"
	pipelineApprovalsAccDeferDays  = 5
	pipelineApprovalsAccHandover   = "handover"
)

// pipelineApprovalsAccRuns records what the first step queued, so the later steps can name it.
type pipelineApprovalsAccRuns struct {
	projectID  string
	pipelineID int
	// a run per scenario and the approval it raised
	pending, other, decided, deferred, reassigned                     int
	reassignedApproval                                                string
	pendingApproval, otherApproval, decidedApproval, deferredApproval string
	deferredTo                                                        time.Time
}

func (r *pipelineApprovalsAccRuns) runIDs() []int {
	return []int{r.pending, r.other, r.decided, r.deferred, r.reassigned}
}

// TestAccDataPipelineApprovals lists the approvals that real pipeline runs raise. Terraform cannot queue a
// run, so the first step builds the fixture (a repository that holds a deployment pipeline, an environment
// that asks for approval, and the pipeline's permission to use that environment) and queues five runs through
// the SDK: two that are left pending, one that is approved with a comment, one that is deferred and one that
// is reassigned to a group. The later steps read them back through each filter of the data source. The runs
// are cancelled before destroy.
func TestAccDataPipelineApprovals(t *testing.T) {
	name := testutils.GenerateResourceName()
	runs := &pipelineApprovalsAccRuns{}

	// ConfigFile is evaluated while the test case is validated, before step 1 has run: give it a placeholder.
	placeholder, err := os.CreateTemp("", "betterado_pipeline_approvals_placeholder_*.tf")
	if err != nil {
		t.Fatalf("create placeholder config file: %v", err)
	}
	_ = placeholder.Close()
	configFilePath := placeholder.Name()
	t.Cleanup(func() { _ = os.Remove(configFilePath) })
	// A failed test must not leave runs waiting on an approval.
	t.Cleanup(func() { _ = pipelineApprovalsAccCancelRuns(runs) })
	dataConfig := func(_ config.TestStepConfigRequest) string { return configFilePath }

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelineApprovalsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclPipelineApprovalsAccFixture(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("betterado_pipeline.test", "id"),
					func(s *terraform.State) error {
						if err := pipelineApprovalsAccQueueRuns(s, runs); err != nil {
							return err
						}
						path, err := pipelineApprovalsAccWriteConfig(hclPipelineApprovalsAccFixture(name) + hclPipelineApprovalsAccData(runs))
						if err != nil {
							return err
						}
						configFilePath = path
						return nil
					},
				),
			},
			{
				ConfigFile: dataConfig,
				Check: resource.ComposeTestCheckFunc(
					pipelineApprovalsAccCheckByRun(runs, name),
					pipelineApprovalsAccCheckFilters(runs),
					pipelineApprovalsAccCheckDecided(runs),
					pipelineApprovalsAccCheckDeferred(runs),
					pipelineApprovalsAccCheckReassigned(runs),
					pipelineApprovalsAccCaptureEvidence(runs),
				),
			},
			// Idempotency: the same configuration plans to nothing.
			{ConfigFile: dataConfig, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Cancel the runs so the pipeline can be deleted by the destroy that follows.
			{
				Config: hclPipelineApprovalsAccFixture(name),
				Check:  func(*terraform.State) error { return pipelineApprovalsAccCancelRuns(runs) },
			},
		},
	})
}

func hclPipelineApprovalsAccFixture(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_profile" "me" {
  id = "me"
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "test" {
  repository_id       = betterado_git_repository.test.id
  file                = "azure-pipelines.yml"
  branch              = "refs/heads/master"
  overwrite_on_create = true
  content             = <<-EOT
trigger: none
pool:
  vmImage: ubuntu-latest
stages:
  - stage: deploy
    jobs:
      - deployment: d
        environment: %[1]s
        strategy:
          runOnce:
            deploy:
              steps:
                - script: echo hi
EOT
}

resource "betterado_pipeline" "test" {
  project_id         = data.betterado_project.test.id
  name               = %[1]q
  configuration_type = "yaml"
  repo_id            = betterado_git_repository.test.id
  yaml_path          = "/azure-pipelines.yml"
  depends_on         = [betterado_git_repository_file.test]
}

resource "betterado_group" "test" {
  display_name = %[1]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}

resource "betterado_check_approval" "test" {
  project_id            = data.betterado_project.test.id
  target_resource_id    = betterado_environment.test.id
  target_resource_type  = "environment"
  requester_can_approve = true
  approvers             = [data.betterado_profile.me.profile_id]
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_environment.test.id
  type        = "environment"
  pipeline_id = betterado_pipeline.test.id
}
`, name, SharedFixtureProjectName)
}

// hclPipelineApprovalsAccData reads the queued runs back through the data source, one block per filter.
func hclPipelineApprovalsAccData(r *pipelineApprovalsAccRuns) string {
	return fmt.Sprintf(`
data "betterado_pipeline_approvals" "by_run" {
  project_id      = data.betterado_project.test.id
  pipeline_run_id = "%[1]d"
}

data "betterado_pipeline_approvals" "by_ids" {
  project_id   = data.betterado_project.test.id
  approval_ids = [%[5]q, %[6]q]
}

data "betterado_pipeline_approvals" "pending_for_me" {
  project_id      = data.betterado_project.test.id
  pipeline_run_id = "%[2]d"
  state           = "pending"
  assigned_to     = [data.betterado_profile.me.profile_id]
  expand          = "steps,permissions"
}

data "betterado_pipeline_approvals" "approved_for_pending_run" {
  project_id      = data.betterado_project.test.id
  pipeline_run_id = "%[1]d"
  state           = "approved"
}

data "betterado_pipeline_approvals" "decided" {
  project_id      = data.betterado_project.test.id
  pipeline_run_id = "%[3]d"
}

data "betterado_pipeline_approvals" "deferred" {
  project_id      = data.betterado_project.test.id
  pipeline_run_id = "%[4]d"
  state           = "deferred"
}

data "betterado_pipeline_approvals" "reassigned" {
  project_id      = data.betterado_project.test.id
  pipeline_run_id = "%[7]d"
}

data "betterado_pipeline_approvals" "no_steps" {
  project_id      = data.betterado_project.test.id
  pipeline_run_id = "%[1]d"
  expand          = "none"
}

data "betterado_pipeline_approvals" "top_one" {
  project_id = data.betterado_project.test.id
  state      = "pending"
  top        = 1
}
`, r.pending, r.other, r.decided, r.deferred, r.pendingApproval, r.otherApproval, r.reassigned)
}

func pipelineApprovalsAccWriteConfig(body string) (string, error) {
	// A ConfigFile carries its own provider requirement (the framework only injects one into Config steps).
	host := "registry.terraform.io"
	if v := os.Getenv("TF_ACC_PROVIDER_HOST"); v != "" {
		host = strings.TrimSuffix(v, "/")
	}
	namespace := "hashicorp"
	if v := os.Getenv("TF_ACC_PROVIDER_NAMESPACE"); v != "" {
		namespace = strings.TrimSuffix(v, "/")
	}
	content := fmt.Sprintf("terraform {\n  required_providers {\n    betterado = {\n      source = %q\n    }\n  }\n}\n%s", host+"/"+namespace+"/betterado", body)
	f, err := os.CreateTemp("", "betterado_pipeline_approvals_*.tf")
	if err != nil {
		return "", fmt.Errorf("create config file: %w", err)
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("write config file: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close config file: %w", err)
	}
	return f.Name(), nil
}

// ── queueing the runs ───────────────────────────────────────────────────────────

func pipelineApprovalsAccQueueRuns(s *terraform.State, r *pipelineApprovalsAccRuns) error {
	res, ok := s.RootModule().Resources["betterado_pipeline.test"]
	if !ok {
		return fmt.Errorf("betterado_pipeline.test not in state")
	}
	pipelineID, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return fmt.Errorf("pipeline id %q: %w", res.Primary.ID, err)
	}
	r.projectID = res.Primary.Attributes["project_id"]
	r.pipelineID = pipelineID
	clients, err := getDirectClient()
	if err != nil {
		return err
	}

	queue := func() (int, string, error) {
		run, err := clients.PipelinesClient.RunPipeline(context.Background(), adoPipelines.RunPipelineArgs{
			Project: &r.projectID, PipelineId: &pipelineID, RunParameters: &adoPipelines.RunPipelineParameters{},
		})
		if err != nil {
			return 0, "", fmt.Errorf("queueing a run: %w", err)
		}
		if run == nil || run.Id == nil {
			return 0, "", fmt.Errorf("queueing a run returned no run")
		}
		approval, err := pipelineApprovalsAccWaitForApproval(clients, r.projectID, *run.Id)
		return *run.Id, approval, err
	}
	if r.pending, r.pendingApproval, err = queue(); err != nil {
		return err
	}
	if r.other, r.otherApproval, err = queue(); err != nil {
		return err
	}
	if r.decided, r.decidedApproval, err = queue(); err != nil {
		return err
	}
	if r.deferred, r.deferredApproval, err = queue(); err != nil {
		return err
	}
	if r.reassigned, r.reassignedApproval, err = queue(); err != nil {
		return err
	}

	comment := pipelineApprovalsAccComment
	approved := adoApproval.ApprovalStatusValues.Approved
	if err := pipelineApprovalsAccDecide(clients, r.projectID, r.decidedApproval,
		adoApproval.ApprovalUpdateParameters{Status: &approved, Comment: &comment}); err != nil {
		return err
	}
	group := s.RootModule().Resources["betterado_group.test"].Primary.Attributes["origin_id"]
	handover := pipelineApprovalsAccHandover
	if err := pipelineApprovalsAccDecide(clients, r.projectID, r.reassignedApproval,
		adoApproval.ApprovalUpdateParameters{ReassignTo: &webapi.IdentityRef{Id: &group}, Comment: &handover}); err != nil {
		return err
	}
	deferStatus := adoApproval.ApprovalStatusValues.Deferred
	r.deferredTo = time.Now().UTC().Add(pipelineApprovalsAccDeferDays * 24 * time.Hour).Truncate(time.Second)
	deferredTo := azuredevops.Time{Time: r.deferredTo}
	return pipelineApprovalsAccDecide(clients, r.projectID, r.deferredApproval,
		adoApproval.ApprovalUpdateParameters{Status: &deferStatus, DeferredTo: &deferredTo})
}

// pipelineApprovalsAccWaitForApproval waits for the approval a run raises when it reaches the environment.
func pipelineApprovalsAccWaitForApproval(clients *client.AggregatedClient, project string, runID int) (string, error) {
	expand := adoApproval.ApprovalDetailsExpandParameterValues.Steps
	deadline := time.Now().Add(pipelineApprovalsAccWaitLimit)
	for {
		found, err := clients.PipelinesApprovalClient.QueryApprovals(context.Background(), adoApproval.QueryApprovalsArgs{Project: &project, Expand: &expand})
		if err != nil {
			return "", fmt.Errorf("listing approvals while waiting for run %d: %w", runID, err)
		}
		if found != nil {
			for _, a := range *found {
				if a.Pipeline != nil && a.Pipeline.Owner != nil && a.Pipeline.Owner.Id != nil && *a.Pipeline.Owner.Id == runID && a.Id != nil {
					return a.Id.String(), nil
				}
			}
		}
		if !time.Now().Before(deadline) {
			return "", fmt.Errorf("run %d raised no approval within %s", runID, pipelineApprovalsAccWaitLimit)
		}
		time.Sleep(pipelineApprovalsAccPollPeriod)
	}
}

func pipelineApprovalsAccDecide(clients *client.AggregatedClient, project, approvalID string, update adoApproval.ApprovalUpdateParameters) error {
	id, err := uuid.Parse(approvalID)
	if err != nil {
		return fmt.Errorf("approval id %q: %w", approvalID, err)
	}
	update.ApprovalId = &id
	_, err = clients.PipelinesApprovalClient.UpdateApprovals(context.Background(), adoApproval.UpdateApprovalsArgs{
		Project: &project, UpdateParameters: &[]adoApproval.ApprovalUpdateParameters{update},
	})
	if err != nil {
		return fmt.Errorf("updating approval %s: %w", approvalID, err)
	}
	return nil
}

// pipelineApprovalsAccCancelRuns cancels the queued runs and waits for them to finish. It is safe to call
// more than once and before any run was queued.
func pipelineApprovalsAccCancelRuns(r *pipelineApprovalsAccRuns) error {
	if r.projectID == "" {
		return nil
	}
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	var firstErr error
	for _, id := range r.runIDs() {
		if id == 0 {
			continue
		}
		buildID := id
		status := build.BuildStatusValues.Cancelling
		if _, err := clients.BuildClient.UpdateBuild(context.Background(), build.UpdateBuildArgs{
			Project: &r.projectID, BuildId: &buildID, Build: &build.Build{Status: &status},
		}); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("cancelling run %d: %w", id, err)
		}
	}
	deadline := time.Now().Add(pipelineApprovalsAccWaitLimit)
	for _, id := range r.runIDs() {
		if id == 0 {
			continue
		}
		buildID := id
		for {
			b, err := clients.BuildClient.GetBuild(context.Background(), build.GetBuildArgs{Project: &r.projectID, BuildId: &buildID})
			if err == nil && b != nil && b.Status != nil && *b.Status == build.BuildStatusValues.Completed {
				break
			}
			if !time.Now().Before(deadline) {
				if firstErr == nil {
					firstErr = fmt.Errorf("run %d did not finish after being cancelled", id)
				}
				break
			}
			time.Sleep(pipelineApprovalsAccPollPeriod)
		}
	}
	return firstErr
}

func pipelineApprovalsAccCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_pipeline" {
			continue
		}
		pipelineID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline id %q: %w", res.Primary.ID, err)
		}
		project := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			p, err := clients.PipelinesClient.GetPipeline(context.Background(), adoPipelines.GetPipelineArgs{Project: &project, PipelineId: &pipelineID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading pipeline %d after destroy: %w", pipelineID, err)
			}
			if p == nil || p.Id == nil {
				return nil
			}
			return fmt.Errorf("pipeline %d still exists after destroy", pipelineID)
		}); err != nil {
			return err
		}
	}
	return testutils.CheckPipelineCheckDestroyed("betterado_check_approval")(s)
}

// ── assertions ──────────────────────────────────────────────────────────────────

func pipelineApprovalsAccCheckByRun(r *pipelineApprovalsAccRuns, name string) resource.TestCheckFunc {
	const n = pipelineApprovalsAccDataBase + "by_run"
	return func(s *terraform.State) error {
		me := s.RootModule().Resources["data.betterado_profile.me"].Primary.Attributes["profile_id"]
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair(n, "project_id", "data.betterado_project.test", "id"),
			resource.TestCheckResourceAttr(n, "id", fmt.Sprintf("%s/%d", r.projectID, r.pending)),
			resource.TestCheckResourceAttr(n, "approvals.#", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.id", r.pendingApproval),
			resource.TestCheckResourceAttr(n, "approvals.0.status", "pending"),
			resource.TestCheckResourceAttr(n, "approvals.0.execution_order", "anyOrder"),
			resource.TestCheckResourceAttr(n, "approvals.0.min_required_approvers", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.blocked_approvers.#", "0"),
			resource.TestCheckResourceAttrSet(n, "approvals.0.created_on"),
			resource.TestCheckResourceAttrSet(n, "approvals.0.last_modified_on"),
			resource.TestCheckNoResourceAttr(n, "approvals.0.permissions"),
			resource.TestCheckNoResourceAttr(n, "approvals.0.approved_by_id"),
			resource.TestCheckNoResourceAttr(n, "approvals.0.comment"),
			resource.TestCheckResourceAttr(n, "approvals.0.pipeline.id", strconv.Itoa(r.pipelineID)),
			resource.TestCheckResourceAttr(n, "approvals.0.pipeline.name", name),
			resource.TestCheckResourceAttr(n, "approvals.0.pipeline.run_id", strconv.Itoa(r.pending)),
			resource.TestCheckResourceAttrSet(n, "approvals.0.pipeline.run_name"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.#", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.status", "pending"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.order", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.assigned_approver.id", me),
			resource.TestCheckResourceAttrSet(n, "approvals.0.steps.0.assigned_approver.display_name"),
			resource.TestCheckResourceAttrSet(n, "approvals.0.steps.0.assigned_approver.unique_name"),
			resource.TestCheckResourceAttrSet(n, "approvals.0.steps.0.assigned_approver.descriptor"),
			resource.TestCheckResourceAttrSet(n, "approvals.0.steps.0.initiated_on"),
			resource.TestCheckNoResourceAttr(n, "approvals.0.steps.0.actual_approver.id"),
			resource.TestCheckNoResourceAttr(n, "approvals.0.steps.0.deferred_to"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.history.#", "0"),
		)(s)
	}
}

// pipelineApprovalsAccCheckFilters covers approval_ids, assigned_to, state, top and expand.
func pipelineApprovalsAccCheckFilters(r *pipelineApprovalsAccRuns) resource.TestCheckFunc {
	base := pipelineApprovalsAccDataBase
	// Built when the step runs: the run and approval ids are only known after step 1.
	return func(s *terraform.State) error {
		return pipelineApprovalsAccFilterChecks(base, r)(s)
	}
}

func pipelineApprovalsAccFilterChecks(base string, r *pipelineApprovalsAccRuns) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		// approval_ids: exactly the two named approvals
		resource.TestCheckResourceAttr(base+"by_ids", "id", r.projectID),
		resource.TestCheckResourceAttr(base+"by_ids", "approvals.#", "2"),
		resource.TestCheckTypeSetElemAttr(base+"by_ids", "approval_ids.*", r.pendingApproval),
		pipelineApprovalsAccCheckContainsApprovals(base+"by_ids", r.pendingApproval, r.otherApproval),
		// assigned_to + state + expand=steps,permissions, narrowed to one run
		resource.TestCheckResourceAttr(base+"pending_for_me", "approvals.#", "1"),
		resource.TestCheckResourceAttr(base+"pending_for_me", "approvals.0.id", r.otherApproval),
		resource.TestCheckResourceAttr(base+"pending_for_me", "approvals.0.status", "pending"),
		resource.TestCheckResourceAttrSet(base+"pending_for_me", "approvals.0.permissions"),
		resource.TestCheckResourceAttrSet(base+"pending_for_me", "approvals.0.steps.0.permissions"),
		// state: the pending run's approval is not an approved one
		resource.TestCheckResourceAttr(base+"approved_for_pending_run", "approvals.#", "0"),
		// expand = none: no steps come back
		resource.TestCheckResourceAttr(base+"no_steps", "approvals.#", "1"),
		resource.TestCheckResourceAttr(base+"no_steps", "approvals.0.steps.#", "0"),
		resource.TestCheckNoResourceAttr(base+"no_steps", "approvals.0.approved_by_id"),
		// top: capped at one although two approvals of this fixture are pending
		resource.TestCheckResourceAttr(base+"top_one", "approvals.#", "1"),
		resource.TestCheckResourceAttr(base+"top_one", "approvals.0.status", "pending"),
	)
}

func pipelineApprovalsAccCheckContainsApprovals(node string, ids ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not in state", node)
		}
		got := map[string]bool{}
		for i := 0; ; i++ {
			v, ok := res.Primary.Attributes[fmt.Sprintf("approvals.%d.id", i)]
			if !ok {
				break
			}
			got[v] = true
		}
		for _, id := range ids {
			if !got[id] {
				return fmt.Errorf("%s: approval %s not listed (got %v)", node, id, got)
			}
		}
		return nil
	}
}

// pipelineApprovalsAccCheckDecided: an approved run shows who decided and the comment, per step and rolled up.
func pipelineApprovalsAccCheckDecided(r *pipelineApprovalsAccRuns) resource.TestCheckFunc {
	n := pipelineApprovalsAccDataBase + "decided"
	return func(s *terraform.State) error {
		me := s.RootModule().Resources["data.betterado_profile.me"].Primary.Attributes["profile_id"]
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(n, "approvals.#", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.id", r.decidedApproval),
			resource.TestCheckResourceAttr(n, "approvals.0.status", "approved"),
			resource.TestCheckResourceAttr(n, "approvals.0.comment", pipelineApprovalsAccComment),
			resource.TestCheckResourceAttr(n, "approvals.0.approved_by_id", me),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.status", "approved"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.comment", pipelineApprovalsAccComment),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.actual_approver.id", me),
			resource.TestCheckResourceAttrSet(n, "approvals.0.steps.0.actual_approver.display_name"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.last_modified_by.id", me),
			resource.TestCheckResourceAttrSet(n, "approvals.0.steps.0.last_modified_on"),
		)(s)
	}
}

// pipelineApprovalsAccCheckDeferred: a deferred approval carries the date it is deferred to.
func pipelineApprovalsAccCheckDeferred(r *pipelineApprovalsAccRuns) resource.TestCheckFunc {
	n := pipelineApprovalsAccDataBase + "deferred"
	return func(s *terraform.State) error {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(n, "approvals.#", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.id", r.deferredApproval),
			resource.TestCheckResourceAttr(n, "approvals.0.status", "deferred"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.deferred_to", r.deferredTo.Format(time.RFC3339Nano)),
		)(s)
	}
}

func pipelineApprovalsAccCaptureEvidence(r *pipelineApprovalsAccRuns) resource.TestCheckFunc {
	return func(*terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		expand := adoApproval.ApprovalDetailsExpandParameterValues.Steps
		found, err := clients.PipelinesApprovalClient.QueryApprovals(context.Background(), adoApproval.QueryApprovalsArgs{Project: &r.projectID, Expand: &expand})
		if err != nil {
			return fmt.Errorf("reading approvals for the evidence: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/approvals?$expand=steps&api-version=7.2-preview.2",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), r.projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline-approvals", url, found)
		return nil
	}
}

// pipelineApprovalsAccCheckReassigned: a reassignment is recorded in the step's history, with who did it and why.
func pipelineApprovalsAccCheckReassigned(r *pipelineApprovalsAccRuns) resource.TestCheckFunc {
	n := pipelineApprovalsAccDataBase + "reassigned"
	return func(s *terraform.State) error {
		me := s.RootModule().Resources["data.betterado_profile.me"].Primary.Attributes["profile_id"]
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(n, "approvals.#", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.id", r.reassignedApproval),
			resource.TestCheckResourceAttr(n, "approvals.0.status", "pending"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.history.#", "1"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.history.0.comment", pipelineApprovalsAccHandover),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.history.0.created_by.id", me),
			resource.TestCheckResourceAttrSet(n, "approvals.0.steps.0.history.0.created_on"),
			resource.TestCheckResourceAttrPair(n, "approvals.0.steps.0.history.0.assigned_to.id", n, "approvals.0.steps.0.assigned_approver.id"),
			resource.TestCheckResourceAttrPair(n, "approvals.0.steps.0.assigned_approver.id", "betterado_group.test", "origin_id"),
			resource.TestCheckResourceAttr(n, "approvals.0.steps.0.last_modified_by.id", me),
		)(s)
	}
}
