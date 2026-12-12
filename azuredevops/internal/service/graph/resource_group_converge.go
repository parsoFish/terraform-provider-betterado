package graph

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// groupConvergeTimeout bounds how long a write waits for the Graph service to
// serve what was just written, and groupConvergeInterval is the pause between
// reads. They are variables so unit tests can run without waiting.
var (
	groupConvergeTimeout  = 90 * time.Second
	groupConvergeInterval = 2 * time.Second
)

const (
	// groupConvergeStable is how many consecutive reads must show the written
	// values. Group reads are served by replicas that lag a write by several
	// seconds: after an update the new value and the old one alternate for about
	// eight seconds, so a single matching read proves nothing and the next
	// refresh would read the old value back.
	groupConvergeStable = 5
)

// readConverged reads the group until the plan has been visible for
// groupConvergeStable consecutive reads. It stops early when ctx is cancelled
// and gives up after groupConvergeTimeout. In both cases it returns the last
// read together with an error diagnostic that names the group and the
// attribute that still differed, so the caller can keep the created object in
// state and the user sees why the apply failed instead of Terraform's generic
// "inconsistent result after apply".
//
// descriptionCleared says the update removed the description, so the read must
// show it empty; otherwise a description the plan leaves unset is not compared,
// because an externally backed group carries one of its own.
func (r *GroupResource) readConverged(ctx context.Context, descriptor string, plan groupResourceModel, descriptionCleared bool) (groupResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	var got groupResourceModel
	var mismatch string
	err := retry.UntilDiff(ctx, retry.Options{
		What:     fmt.Sprintf("group %q to read back as written", descriptor),
		Timeout:  groupConvergeTimeout,
		Interval: groupConvergeInterval,
		Stable:   groupConvergeStable,
	}, func(context.Context) (string, error) {
		var readDiags diag.Diagnostics
		got, readDiags = r.readGroupIntoModel(ctx, descriptor, plan)
		if readDiags.HasError() {
			return "", diagsErr{readDiags}
		}
		mismatch = groupMismatch(plan, got, descriptionCleared)
		return mismatch, nil
	})
	var failed diagsErr
	switch {
	case err == nil:
	case errors.As(err, &failed):
		diags = failed.diags
	case retry.IsTimeout(err) && !retry.ContextEnded(err):
		diags.AddError("Group write did not converge",
			fmt.Sprintf("group %q: %s still did not read back as written after %s (%d consecutive matching reads were required). The Azure DevOps Graph service serves reads from lagging replicas; the write was accepted, so run terraform apply again once it has settled", descriptor, mismatchOrAll(mismatch), groupConvergeTimeout, groupConvergeStable))
	default:
		diags.AddError("Group write was cancelled before it converged",
			fmt.Sprintf("group %q: the apply was cancelled (%v) while waiting for %s to read back as written", descriptor, ctx.Err(), mismatchOrAll(mismatch)))
	}
	return got, diags
}

func mismatchOrAll(attribute string) string {
	if attribute == "" {
		return "its attributes"
	}
	return "attribute " + attribute
}

// groupMismatch names the first writable attribute of got that differs from the
// plan, or returns "" when they all match.
func groupMismatch(plan, got groupResourceModel, descriptionCleared bool) string {
	if known(plan.DisplayName) && !plan.DisplayName.Equal(got.DisplayName) {
		return "display_name"
	}
	// description is cleared with "", so null and "" are the same value.
	if (known(plan.Description) || descriptionCleared) && plan.Description.ValueString() != got.Description.ValueString() {
		return "description"
	}
	if known(plan.Members) && !plan.Members.Equal(got.Members) {
		return "members"
	}
	if known(plan.MemberOf) && !plan.MemberOf.Equal(got.MemberOf) {
		return "member_of"
	}
	return ""
}

// known reports whether v is a configured or planned value.
func known[T interface {
	IsNull() bool
	IsUnknown() bool
}](v T) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// readErr marks a failed read inside a convergence wait, so the caller can tell it from
// the wait running out of time.
type readErr struct{ err error }

func (e readErr) Error() string { return e.err.Error() }
func (e readErr) Unwrap() error { return e.err }

// diagsErr carries the diagnostics of a failed read out of a convergence wait.
type diagsErr struct{ diags diag.Diagnostics }

func (e diagsErr) Error() string {
	if len(e.diags) == 0 {
		return "read failed"
	}
	return e.diags[0].Detail()
}

// waitParentsRemoved returns once the service has stopped listing every removed parent of the group, for
// groupConvergeStable consecutive reads. The service answers a membership removal before its replicas
// stop listing the membership, and readConverged compares only the parents the plan keeps, so without
// this wait an apply that dropped a parent returns while the API still lists it.
func (r *GroupResource) waitParentsRemoved(ctx context.Context, descriptor string, removed []graph.GraphMembership) error {
	if len(removed) == 0 {
		return nil
	}
	err := retry.UntilDiff(ctx, retry.Options{
		What:     fmt.Sprintf("group %q to stop listing its removed parents", descriptor),
		Timeout:  groupConvergeTimeout,
		Interval: groupConvergeInterval,
		Stable:   groupConvergeStable,
	}, func(context.Context) (string, error) {
		parents, err := groupReadParents(ctx, descriptor, r.client)
		if err != nil {
			return "", err
		}
		listed := toStringSet(parents)
		for _, m := range removed {
			if m.ContainerDescriptor != nil && listed[*m.ContainerDescriptor] {
				return *m.ContainerDescriptor, nil
			}
		}
		return "", nil
	})
	if err != nil {
		return fmt.Errorf("group %q: removing its parent memberships did not settle: %w", descriptor, err)
	}
	return nil
}
