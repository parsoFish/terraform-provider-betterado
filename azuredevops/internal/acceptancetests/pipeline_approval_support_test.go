//go:build all || resource_pipeline_approval || data_pipeline_approval

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	pipelineApprovalAccFindTimeout  = 4 * time.Minute
	pipelineApprovalAccFindInterval = 5 * time.Second
)

// pipelineApprovalAccGet issues a GET against the organisation with the test PAT and returns the
// body of a 200 answer.
func pipelineApprovalAccGet(url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return body, nil
}

func pipelineApprovalAccOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// pipelineApprovalAccCurrentUser returns the identity id of the user the test PAT belongs to:
// the approver the fixture's check names, so no second user is involved.
func pipelineApprovalAccCurrentUser(t *testing.T) string {
	t.Helper()
	body, err := pipelineApprovalAccGet(pipelineApprovalAccOrgURL() + "/_apis/connectionData?api-version=7.1-preview")
	if err != nil {
		t.Fatalf("reading the current user: %v", err)
	}
	var data struct {
		AuthenticatedUser struct {
			ID string `json:"id"`
		} `json:"authenticatedUser"`
	}
	if err := json.Unmarshal(body, &data); err != nil || data.AuthenticatedUser.ID == "" {
		t.Fatalf("the connection data names no authenticated user: %v", err)
	}
	return data.AuthenticatedUser.ID
}

// pipelineApprovalAccInfrastructure is the HCL of a YAML pipeline whose deployment job targets an
// environment guarded by an approval check, so every run of it stops at a pending approval
// before an agent is requested. The only approver is the test user (requester_can_approve).
func pipelineApprovalAccInfrastructure(name, approver string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_git_repository" "repo" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "yaml" {
  repository_id       = betterado_git_repository.repo.id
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
                - script: echo hello
EOT
}

resource "betterado_pipeline" "pipeline" {
  project_id         = data.betterado_project.project.id
  name               = %[1]q
  configuration_type = "yaml"
  repo_id            = betterado_git_repository.repo.id
  yaml_path          = "/azure-pipelines.yml"
  depends_on         = [betterado_git_repository_file.yaml]
}

resource "betterado_environment" "env" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
}

resource "betterado_group" "other" {
  display_name = %[1]q
}

resource "betterado_check_approval" "gate" {
  project_id            = data.betterado_project.project.id
  target_resource_id    = betterado_environment.env.id
  target_resource_type  = "environment"
  requester_can_approve = true
  instructions          = "Approve in the acceptance test"
  approvers             = [%[3]q]
}

resource "betterado_pipeline_authorization" "env" {
  project_id  = data.betterado_project.project.id
  resource_id = betterado_environment.env.id
  type        = "environment"
  pipeline_id = betterado_pipeline.pipeline.id
}
`, name, SharedFixtureProjectName, approver)
}

// pipelineApprovalAccRun is a queued run and the approval it stopped at.
type pipelineApprovalAccRun struct {
	RunID      int
	ApprovalID string
	ProjectID  string
}

// pipelineApprovalAccPipeline names the pipeline of the fixture, as read from state.
type pipelineApprovalAccPipeline struct {
	ProjectID  string
	PipelineID int
}

// pipelineApprovalAccPipelineOf reads the fixture's pipeline from state.
func pipelineApprovalAccPipelineOf(s *terraform.State) (pipelineApprovalAccPipeline, error) {
	pipeline := s.RootModule().Resources["betterado_pipeline.pipeline"]
	if pipeline == nil {
		return pipelineApprovalAccPipeline{}, fmt.Errorf("betterado_pipeline.pipeline is not in state")
	}
	var id int
	if _, err := fmt.Sscanf(pipeline.Primary.ID, "%d", &id); err != nil {
		return pipelineApprovalAccPipeline{}, fmt.Errorf("pipeline id %q is not a number: %w", pipeline.Primary.ID, err)
	}
	return pipelineApprovalAccPipeline{ProjectID: pipeline.Primary.Attributes["project_id"], PipelineID: id}, nil
}

// pipelineApprovalAccQueue queues a run of the pipeline and waits until it has stopped at its
// pending approval. Terraform has no resource for a run, so this is the one imperative step.
func pipelineApprovalAccQueue(t *testing.T, p pipelineApprovalAccPipeline) pipelineApprovalAccRun {
	t.Helper()
	projectID, pipelineID := p.ProjectID, p.PipelineID
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("direct client: %v", err)
	}
	run, err := clients.PipelinesClient.RunPipeline(context.Background(), adoPipelines.RunPipelineArgs{
		Project: &projectID, PipelineId: &pipelineID, RunParameters: &adoPipelines.RunPipelineParameters{},
	})
	if err != nil || run == nil || run.Id == nil {
		t.Fatalf("queueing a run of pipeline %d: %v", pipelineID, err)
	}

	deadline := time.Now().Add(pipelineApprovalAccFindTimeout)
	for time.Now().Before(deadline) {
		id, err := pipelineApprovalAccFind(projectID, *run.Id)
		if err != nil {
			t.Fatalf("listing approvals: %v", err)
		}
		if id != "" {
			return pipelineApprovalAccRun{RunID: *run.Id, ApprovalID: id, ProjectID: projectID}
		}
		time.Sleep(pipelineApprovalAccFindInterval)
	}
	t.Fatalf("run %d did not stop at an approval within %s", *run.Id, pipelineApprovalAccFindTimeout)
	return pipelineApprovalAccRun{}
}

// pipelineApprovalAccFind returns the id of the approval that belongs to a run, or "" when the
// run has not reached it yet.
func pipelineApprovalAccFind(projectID string, runID int) (string, error) {
	body, err := pipelineApprovalAccGet(fmt.Sprintf("%s/%s/_apis/pipelines/approvals?$expand=steps&api-version=7.2-preview.2", pipelineApprovalAccOrgURL(), projectID))
	if err != nil {
		return "", err
	}
	var list struct {
		Value []struct {
			ID       string `json:"id"`
			Pipeline struct {
				Owner struct {
					ID int `json:"id"`
				} `json:"owner"`
			} `json:"pipeline"`
		} `json:"value"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return "", err
	}
	for _, a := range list.Value {
		if a.Pipeline.Owner.ID == runID {
			return a.ID, nil
		}
	}
	return "", nil
}

// pipelineApprovalAccCancel cancels runs so none is left waiting when the pipeline is deleted.
// A run that already ended cannot be cancelled; that is not a failure.
func pipelineApprovalAccCancel(t *testing.T, runs ...pipelineApprovalAccRun) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Logf("cancelling runs: direct client: %v", err)
		return
	}
	for _, r := range runs {
		project, id := r.ProjectID, r.RunID
		_, err := clients.BuildClient.UpdateBuild(context.Background(), build.UpdateBuildArgs{
			Project: &project, BuildId: &id,
			Build: &build.Build{Status: &build.BuildStatusValues.Cancelling},
		})
		if err != nil {
			t.Logf("run %d was not cancelled (it may have ended): %v", id, err)
		}
	}
}

// pipelineApprovalAccGetApproval reads an approval through the SDK.
func pipelineApprovalAccGetApproval(projectID, approvalID string) (*pipelinesapproval.Approval, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(approvalID)
	if err != nil {
		return nil, err
	}
	expand := pipelinesapproval.ApprovalDetailsExpandParameter("steps,permissions")
	return clients.PipelinesApprovalClient.GetApproval(context.Background(), pipelinesapproval.GetApprovalArgs{
		Project: &projectID, ApprovalId: &id, Expand: &expand,
	})
}

// pipelineApprovalAccCapture records the live read of an approval as evidence, once per run.
func pipelineApprovalAccCapture(label string, run pipelineApprovalAccRun) {
	approval, err := pipelineApprovalAccGetApproval(run.ProjectID, run.ApprovalID)
	if err != nil || approval == nil {
		return
	}
	url := fmt.Sprintf("%s/%s/_apis/pipelines/approvals/%s?$expand=steps,permissions&api-version=7.2-preview.2", pipelineApprovalAccOrgURL(), run.ProjectID, run.ApprovalID)
	_ = testutils.CaptureLiveEvidence(label, url, approval)
}
