//go:build (all || data_pipeline_approval) && !exclude_data_pipeline_approval

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccPipelineApprovalDataSource reads a real pending approval by its id: the test queues a run
// of a pipeline that deploys to an environment with an approval check, and the run stops at the
// approval.
func TestAccPipelineApprovalDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	me := pipelineApprovalAccCurrentUser(t)
	infrastructure := pipelineApprovalAccInfrastructure(name, me)
	var pipeline pipelineApprovalAccPipeline
	var run pipelineApprovalAccRun
	node := "data.betterado_pipeline_approval.pending"

	config := infrastructure + `
variable "approval" {
  type = string
}

data "betterado_pipeline_approval" "pending" {
  project_id  = data.betterado_project.project.id
  approval_id = var.approval
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: infrastructure,
				Check: func(s *terraform.State) (err error) {
					pipeline, err = pipelineApprovalAccPipelineOf(s)
					return err
				},
			},
			{
				PreConfig: func() {
					run = pipelineApprovalAccQueue(t, pipeline)
					t.Setenv("TF_VAR_approval", run.ApprovalID)
				},
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPtr(node, "id", &run.ApprovalID),
					resource.TestCheckResourceAttr(node, "status", "pending"),
					resource.TestCheckResourceAttr(node, "execution_order", "anyOrder"),
					resource.TestCheckResourceAttr(node, "min_required_approvers", "1"),
					resource.TestCheckResourceAttr(node, "instructions", "Approve in the acceptance test"),
					resource.TestCheckResourceAttrSet(node, "created_on"),
					resource.TestCheckResourceAttrSet(node, "last_modified_on"),
					resource.TestCheckResourceAttrSet(node, "permissions"),
					resource.TestCheckResourceAttr(node, "blocked_approvers.#", "0"),
					resource.TestCheckResourceAttr(node, "pipeline.name", name),
					resource.TestCheckResourceAttrSet(node, "pipeline.id"),
					func(s *terraform.State) error {
						return resource.TestCheckResourceAttr(node, "pipeline.run_id", fmt.Sprint(run.RunID))(s)
					},
					resource.TestCheckResourceAttr(node, "steps.#", "1"),
					resource.TestCheckResourceAttr(node, "steps.0.status", "pending"),
					resource.TestCheckResourceAttr(node, "steps.0.order", "1"),
					resource.TestCheckResourceAttr(node, "steps.0.assigned_approver.id", me),
					resource.TestCheckResourceAttrSet(node, "steps.0.initiated_on"),
					func(*terraform.State) error {
						pipelineApprovalAccCapture("acceptance-data-pipeline_approval", run)
						pipelineApprovalAccCancel(t, run)
						return nil
					},
				),
			},
		},
	})
}
