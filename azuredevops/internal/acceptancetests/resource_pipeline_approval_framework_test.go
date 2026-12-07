//go:build (all || resource_pipeline_approval) && !exclude_resource_pipeline_approval

package acceptancetests

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// pipelineApprovalAccVars are the Terraform variables the approval ids reach the configuration
// through: a run, and so its approval, only exists once the test has queued it.
const (
	pipelineApprovalAccDeferredVar   = "TF_VAR_approval_deferred"
	pipelineApprovalAccRejectedVar   = "TF_VAR_approval_rejected"
	pipelineApprovalAccReassignedVar = "TF_VAR_approval_reassigned"
)

// pipelineApprovalAccDecisions returns the three approvals the test decides: one deferred (then
// approved in place), one rejected, one handed to another approver.
func pipelineApprovalAccDecisions(deferredStatus, deferredComment, deferredTo, rejectedAssignee string) string {
	deferredLine := ""
	if deferredTo != "" {
		deferredLine = fmt.Sprintf("  deferred_to = %q", deferredTo)
	}
	assigneeLine := ""
	if rejectedAssignee != "" {
		assigneeLine = fmt.Sprintf("  assigned_approver = %q", rejectedAssignee)
	}
	return fmt.Sprintf(`
variable "approval_deferred" {
  type = string
}

variable "approval_rejected" {
  type = string
}

variable "approval_reassigned" {
  type = string
}

resource "betterado_pipeline_approval" "deferred" {
  project_id  = data.betterado_project.project.id
  approval_id = var.approval_deferred
  status      = %[1]q
  comment     = %[2]q
%[3]s
}

resource "betterado_pipeline_approval" "rejected" {
  project_id  = data.betterado_project.project.id
  approval_id = var.approval_rejected
  status      = "rejected"
  comment     = "rejected by the acceptance test"
%[4]s
}

resource "betterado_pipeline_approval" "reassigned" {
  project_id  = data.betterado_project.project.id
  approval_id = var.approval_reassigned
  status      = "pending"
  reassign_to = betterado_group.other.origin_id
  comment     = "handed over by the acceptance test"
}
`, deferredStatus, deferredComment, deferredLine, assigneeLine)
}

// TestAccPipelineApproval decides three real pending approvals: it defers one and then approves
// it in place, rejects one, and reassigns one. The approvals are created by the test: a YAML
// pipeline deploys to an environment with an approval check, and each queued run stops at its
// approval before any agent is requested.
func TestAccPipelineApproval(t *testing.T) {
	name := testutils.GenerateResourceName()
	me := pipelineApprovalAccCurrentUser(t)
	infrastructure := pipelineApprovalAccInfrastructure(name, me)
	deferredTo := time.Now().UTC().Add(5 * 24 * time.Hour).Format(time.RFC3339)

	var pipeline pipelineApprovalAccPipeline
	var deferred, rejected, reassigned pipelineApprovalAccRun
	deferredNode := "betterado_pipeline_approval.deferred"
	rejectedNode := "betterado_pipeline_approval.rejected"
	reassignedNode := "betterado_pipeline_approval.reassigned"

	// Every attribute the service reports on a decided approval.
	reported := func(node string) []resource.TestCheckFunc {
		return []resource.TestCheckFunc{
			resource.TestCheckResourceAttrSet(node, "id"),
			resource.TestCheckResourceAttrSet(node, "created_on"),
			resource.TestCheckResourceAttrSet(node, "last_modified_on"),
			resource.TestCheckResourceAttr(node, "execution_order", "anyOrder"),
			resource.TestCheckResourceAttr(node, "min_required_approvers", "1"),
			resource.TestCheckResourceAttr(node, "instructions", "Approve in the acceptance test"),
			resource.TestCheckResourceAttrSet(node, "permissions"),
			resource.TestCheckResourceAttr(node, "blocked_approvers.#", "0"),
			resource.TestCheckResourceAttr(node, "pipeline.name", name),
			resource.TestCheckResourceAttrSet(node, "pipeline.id"),
			resource.TestCheckResourceAttrSet(node, "pipeline.run_id"),
			resource.TestCheckResourceAttrSet(node, "pipeline.run_name"),
			resource.TestCheckResourceAttr(node, "steps.#", "1"),
			resource.TestCheckResourceAttr(node, "steps.0.order", "1"),
			resource.TestCheckResourceAttrSet(node, "steps.0.initiated_on"),
			resource.TestCheckResourceAttrSet(node, "steps.0.last_modified_on"),
			resource.TestCheckResourceAttrSet(node, "steps.0.last_modified_by.id"),
			resource.TestCheckResourceAttr(node, "steps.0.assigned_approver.id", me),
		}
	}
	join := func(groups ...[]resource.TestCheckFunc) resource.TestCheckFunc {
		var all []resource.TestCheckFunc
		for _, g := range groups {
			all = append(all, g...)
		}
		return resource.ComposeAggregateTestCheckFunc(all...)
	}
	decisions := pipelineApprovalAccDecisions("deferred", "deferred by the acceptance test", deferredTo, me)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkPipelineApprovalDecisionsKept(&deferred, &rejected),
		Steps: []resource.TestStep{
			{
				// The fixture, with no approval yet: a pending approval needs a run.
				Config: infrastructure,
				Check: func(s *terraform.State) (err error) {
					pipeline, err = pipelineApprovalAccPipelineOf(s)
					return err
				},
			},
			{
				PreConfig: func() {
					deferred = pipelineApprovalAccQueue(t, pipeline)
					rejected = pipelineApprovalAccQueue(t, pipeline)
					reassigned = pipelineApprovalAccQueue(t, pipeline)
					t.Setenv(pipelineApprovalAccDeferredVar, deferred.ApprovalID)
					t.Setenv(pipelineApprovalAccRejectedVar, rejected.ApprovalID)
					t.Setenv(pipelineApprovalAccReassignedVar, reassigned.ApprovalID)
				},
				Config: infrastructure + decisions,
				Check: join(
					reported(deferredNode),
					[]resource.TestCheckFunc{
						resource.TestCheckResourceAttrPtr(deferredNode, "approval_id", &deferred.ApprovalID),
						resource.TestCheckResourceAttr(deferredNode, "status", "deferred"),
						resource.TestCheckResourceAttr(deferredNode, "comment", "deferred by the acceptance test"),
						resource.TestCheckResourceAttr(deferredNode, "deferred_to", deferredTo),
						resource.TestCheckResourceAttr(deferredNode, "steps.0.status", "deferred"),
						resource.TestCheckResourceAttr(deferredNode, "steps.0.comment", "deferred by the acceptance test"),
						resource.TestCheckResourceAttrSet(deferredNode, "steps.0.deferred_to"),
						resource.TestCheckResourceAttr(deferredNode, "steps.0.actual_approver.id", me),
						resource.TestCheckResourceAttrSet(deferredNode, "steps.0.actual_approver.display_name"),
						resource.TestCheckResourceAttrSet(deferredNode, "steps.0.actual_approver.unique_name"),
						resource.TestCheckResourceAttr(deferredNode, "steps.0.history.#", "0"),
					},
					reported(rejectedNode),
					[]resource.TestCheckFunc{
						resource.TestCheckResourceAttr(rejectedNode, "status", "rejected"),
						resource.TestCheckResourceAttr(rejectedNode, "assigned_approver", me),
						resource.TestCheckResourceAttr(rejectedNode, "comment", "rejected by the acceptance test"),
						resource.TestCheckResourceAttr(rejectedNode, "steps.0.status", "rejected"),
						resource.TestCheckResourceAttr(rejectedNode, "steps.0.comment", "rejected by the acceptance test"),
						resource.TestCheckResourceAttr(rejectedNode, "steps.0.actual_approver.id", me),
					},
					[]resource.TestCheckFunc{
						resource.TestCheckResourceAttr(reassignedNode, "status", "pending"),
						resource.TestCheckResourceAttr(reassignedNode, "comment", "handed over by the acceptance test"),
						resource.TestCheckResourceAttrPair(reassignedNode, "reassign_to", "betterado_group.other", "origin_id"),
						resource.TestCheckResourceAttrPair(reassignedNode, "steps.0.assigned_approver.id", "betterado_group.other", "origin_id"),
						resource.TestCheckResourceAttr(reassignedNode, "steps.0.status", "pending"),
						resource.TestCheckResourceAttr(reassignedNode, "steps.0.permissions", "reassign"),
						resource.TestCheckResourceAttr(reassignedNode, "steps.0.history.#", "1"),
						resource.TestCheckResourceAttr(reassignedNode, "steps.0.history.0.comment", "handed over by the acceptance test"),
						resource.TestCheckResourceAttrPair(reassignedNode, "steps.0.history.0.assigned_to.id", "betterado_group.other", "origin_id"),
						resource.TestCheckResourceAttr(reassignedNode, "steps.0.history.0.created_by.id", me),
						resource.TestCheckResourceAttrSet(reassignedNode, "steps.0.history.0.created_on"),
						func(*terraform.State) error {
							pipelineApprovalAccCapture("acceptance-resource-pipeline_approval", deferred)
							return nil
						},
					},
				),
			},
			{
				// Idempotency: nothing to change, and the refresh finds no drift.
				Config:             infrastructure + decisions,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// A deferred approval is decided in place: approved, with a new comment and no date.
				Config: infrastructure + pipelineApprovalAccDecisions("approved", "approved by the acceptance test", "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(deferredNode, "status", "approved"),
					resource.TestCheckResourceAttr(deferredNode, "comment", "approved by the acceptance test"),
					resource.TestCheckNoResourceAttr(deferredNode, "deferred_to"),
					resource.TestCheckResourceAttr(deferredNode, "steps.0.status", "approved"),
					resource.TestCheckResourceAttr(deferredNode, "steps.0.comment", "approved by the acceptance test"),
					resource.TestCheckResourceAttr(deferredNode, "steps.0.actual_approver.id", me),
					resource.TestCheckResourceAttr(rejectedNode, "status", "rejected"),
					resource.TestCheckNoResourceAttr(rejectedNode, "assigned_approver"),
					resource.TestCheckResourceAttr(reassignedNode, "status", "pending"),
				),
			},
			{
				Config:             infrastructure + pipelineApprovalAccDecisions("approved", "approved by the acceptance test", "", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The decision is also importable, by project and approval id. deferred_to, reassign_to
				// and assigned_approver are request fields the service does not report back.
				ResourceName:            deferredNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       pipelineApprovalAccImportID(deferredNode),
				ImportStateVerifyIgnore: []string{"deferred_to", "reassign_to", "assigned_approver"},
			},
			{
				ResourceName:            rejectedNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       pipelineApprovalAccImportID(rejectedNode),
				ImportStateVerifyIgnore: []string{"deferred_to", "reassign_to", "assigned_approver"},
				ImportStateCheck: func([]*terraform.InstanceState) error {
					// Last step: cancel the runs still waiting (a cancelled run turns its pending
					// approval into "canceled", so this cannot come before the plans above).
					pipelineApprovalAccCancel(t, deferred, reassigned)
					return nil
				},
			},
		},
	})
}

func pipelineApprovalAccImportID(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("%s not found in state", node)
		}
		return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.Attributes["approval_id"], nil
	}
}

// checkPipelineApprovalDecisionsKept is the CheckDestroy. Destroying the resource cannot revoke a
// decision (the service resolves an approval once), so after the destroy each approval is either
// gone with its pipeline or still carries the decision: never back to pending. The check waits
// for the service to settle, as the object may be served for a few seconds after the delete.
func checkPipelineApprovalDecisionsKept(runs ...*pipelineApprovalAccRun) resource.TestCheckFunc {
	return func(*terraform.State) error {
		for _, run := range runs {
			run := run
			if run.ApprovalID == "" {
				continue
			}
			err := testutils.EventuallyGone(func() error {
				approval, err := pipelineApprovalAccGetApproval(run.ProjectID, run.ApprovalID)
				if err != nil {
					return nil // gone with its pipeline
				}
				if approval != nil && approval.Status != nil && string(*approval.Status) == "pending" {
					return fmt.Errorf("approval %s is pending again after the destroy", run.ApprovalID)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}
