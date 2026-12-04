package graph

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	timeout := groupConvergeTimeout
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	stable := 0
	for {
		got, diags := r.readGroupIntoModel(descriptor, plan)
		if diags.HasError() {
			return got, diags
		}
		mismatch := groupMismatch(plan, got, descriptionCleared)
		if mismatch == "" {
			stable++
		} else {
			stable = 0
		}
		if stable >= groupConvergeStable {
			return got, diags
		}
		wait := time.NewTimer(groupConvergeInterval)
		select {
		case <-ctx.Done():
			wait.Stop()
			diags.AddError("Group write was cancelled before it converged",
				fmt.Sprintf("group %q: the apply was cancelled (%v) while waiting for %s to read back as written", descriptor, ctx.Err(), mismatchOrAll(mismatch)))
			return got, diags
		case <-timer.C:
			wait.Stop()
			diags.AddError("Group write did not converge",
				fmt.Sprintf("group %q: %s still did not read back as written after %s (%d consecutive matching reads were required). The Azure DevOps Graph service serves reads from lagging replicas; the write was accepted, so run terraform apply again once it has settled", descriptor, mismatchOrAll(mismatch), timeout, groupConvergeStable))
			return got, diags
		case <-wait.C:
		}
	}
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
