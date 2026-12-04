package graph

import (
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
// groupConvergeStable consecutive reads or the timeout passes, and returns the
// last read. A read that never converges is returned as is: Terraform then
// reports the difference as an inconsistent result instead of the provider
// hiding it.
//
// descriptionCleared says the update removed the description, so the read must
// show it empty; otherwise a description the plan leaves unset is not compared,
// because an externally backed group carries one of its own.
func (r *GroupResource) readConverged(descriptor string, plan groupResourceModel, descriptionCleared bool) (groupResourceModel, diag.Diagnostics) {
	deadline := time.Now().Add(groupConvergeTimeout)
	stable := 0
	for {
		got, diags := r.readGroupIntoModel(descriptor, plan)
		if diags.HasError() {
			return got, diags
		}
		if groupMatchesPlan(plan, got, descriptionCleared) {
			stable++
		} else {
			stable = 0
		}
		if stable >= groupConvergeStable || !time.Now().Before(deadline) {
			return got, diags
		}
		time.Sleep(groupConvergeInterval)
	}
}

// groupMatchesPlan reports whether the writable attributes of got equal what
// the plan asked for. Attributes the plan leaves unknown are not compared.
func groupMatchesPlan(plan, got groupResourceModel, descriptionCleared bool) bool {
	if known(plan.DisplayName) && !plan.DisplayName.Equal(got.DisplayName) {
		return false
	}
	// description is cleared with "", so null and "" are the same value.
	if (known(plan.Description) || descriptionCleared) && plan.Description.ValueString() != got.Description.ValueString() {
		return false
	}
	if known(plan.Members) && !plan.Members.Equal(got.Members) {
		return false
	}
	if known(plan.MemberOf) && !plan.MemberOf.Equal(got.MemberOf) {
		return false
	}
	return true
}

// known reports whether v is a configured or planned value.
func known[T interface {
	IsNull() bool
	IsUnknown() bool
}](v T) bool {
	return !v.IsNull() && !v.IsUnknown()
}
