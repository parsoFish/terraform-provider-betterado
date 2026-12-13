package pipelinesapproval

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The service is eventually consistent after a write: a read issued straight after the PATCH can
// still return the approval as it was. The settle loop re-reads until the read shows the write.
var (
	pipelineApprovalSettleTimeout  time.Duration // zero: the retry package's default
	pipelineApprovalSettleInterval time.Duration // zero: the retry package's default
)

// pipelineApprovalExpand asks for everything the resource reports: the steps and the permissions.
const pipelineApprovalExpand = adoApproval.ApprovalDetailsExpandParameter("steps,permissions")

// pipelineApprovalWaiting reports whether an overall status means the approval has not been
// decided yet.
func pipelineApprovalWaiting(status string) bool {
	switch adoApproval.ApprovalStatus(status) {
	case adoApproval.ApprovalStatusValues.Pending, adoApproval.ApprovalStatusValues.Uninitiated, adoApproval.ApprovalStatusValues.Undefined:
		return true
	}
	return false
}

func pipelineApprovalAnyStep(a *adoApproval.Approval, match func(*adoApproval.ApprovalStep) bool) bool {
	if a == nil || a.Steps == nil {
		return false
	}
	for i := range *a.Steps {
		if match(&(*a.Steps)[i]) {
			return true
		}
	}
	return false
}

func pipelineApprovalStepHasStatus(s *adoApproval.ApprovalStep, status string) bool {
	return s.Status != nil && string(*s.Status) == status
}

// pipelineApprovalResolveStatus is the status to show for an approval. It is the overall
// status, except that while the approval still waits for other approvers a decision this
// resource recorded on a step is kept (the overall status stays pending until enough approvers
// have acted).
func pipelineApprovalResolveStatus(prior types.String, a *adoApproval.Approval) types.String {
	if a.Status == nil {
		return pipelineApprovalKnownOrNull(prior)
	}
	overall := string(*a.Status)
	if pipelineApprovalWaiting(overall) && !prior.IsNull() && !prior.IsUnknown() && !pipelineApprovalWaiting(prior.ValueString()) &&
		pipelineApprovalAnyStep(a, func(s *adoApproval.ApprovalStep) bool {
			return pipelineApprovalStepHasStatus(s, prior.ValueString())
		}) {
		return prior
	}
	return types.StringValue(overall)
}

// pipelineApprovalResolveComment is the comment recorded with the decision: the comment of the
// most recently modified step that carries the status. When no such step holds a comment the
// prior value stays (a reassignment's comment lives in the step history, not on the step).
func pipelineApprovalResolveComment(prior, status types.String, a *adoApproval.Approval) types.String {
	if status.IsNull() || status.IsUnknown() || a.Steps == nil {
		return pipelineApprovalKnownOrNull(prior)
	}
	var best *adoApproval.ApprovalStep
	for i := range *a.Steps {
		s := &(*a.Steps)[i]
		if !pipelineApprovalStepHasStatus(s, status.ValueString()) || s.Comment == nil {
			continue
		}
		if best == nil || (s.LastModifiedOn != nil && (best.LastModifiedOn == nil || s.LastModifiedOn.Time.After(best.LastModifiedOn.Time))) {
			best = s
		}
	}
	if best == nil {
		return pipelineApprovalKnownOrNull(prior)
	}
	return types.StringValue(*best.Comment)
}

func pipelineApprovalKnownOrNull(v types.String) types.String {
	if v.IsUnknown() {
		return types.StringNull()
	}
	return v
}

// pipelineApprovalWriteShown reports whether an approval, as read, shows the write that was
// sent: the decision on a step (or as the overall status) and the new approver on a step.
func pipelineApprovalWriteShown(a *adoApproval.Approval, sent adoApproval.ApprovalUpdateParameters) bool {
	if sent.Status != nil {
		want := string(*sent.Status)
		overall := a.Status != nil && string(*a.Status) == want
		if !overall && !pipelineApprovalAnyStep(a, func(s *adoApproval.ApprovalStep) bool { return pipelineApprovalStepHasStatus(s, want) }) {
			return false
		}
	}
	if sent.ReassignTo != nil && sent.ReassignTo.Id != nil {
		want := *sent.ReassignTo.Id
		if !pipelineApprovalAnyStep(a, func(s *adoApproval.ApprovalStep) bool {
			return s.AssignedApprover != nil && s.AssignedApprover.Id != nil && strings.EqualFold(*s.AssignedApprover.Id, want)
		}) {
			return false
		}
	}
	return true
}

// pipelineApprovalGet reads one approval with its steps and permissions.
func pipelineApprovalGet(ctx context.Context, c *client.AggregatedClient, project string, id uuid.UUID) (*adoApproval.Approval, error) {
	expand := pipelineApprovalExpand
	return c.PipelinesApprovalClient.GetApproval(ctx, adoApproval.GetApprovalArgs{
		Project:    &project,
		ApprovalId: &id,
		Expand:     &expand,
	})
}

// pipelineApprovalSettle re-reads the approval until it shows the write in sent, within the
// settle timeout, and returns the approval as last read. It fails with the last status seen
// when the read never caught up.
func pipelineApprovalSettle(ctx context.Context, c *client.AggregatedClient, project string, id uuid.UUID, sent adoApproval.ApprovalUpdateParameters) (*adoApproval.Approval, error) {
	approval, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("approval %s to show the update", id),
		Timeout:  pipelineApprovalSettleTimeout,
		Interval: pipelineApprovalSettleInterval,
	}, func(ctx context.Context) (*adoApproval.Approval, bool, error) {
		a, err := pipelineApprovalGet(ctx, c, project, id)
		if err != nil {
			return nil, false, fmt.Errorf("reading approval %s after the update: %w", id, err)
		}
		return a, pipelineApprovalWriteShown(a, sent), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			seen := "none"
			if approval != nil && approval.Status != nil {
				seen = string(*approval.Status)
			}
			return fmt.Sprintf("approval %s did not show the update within %s (status read: %s)", id, t.Timeout, seen)
		})
	}
	return approval, nil
}
