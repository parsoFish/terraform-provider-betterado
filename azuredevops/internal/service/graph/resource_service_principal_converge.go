package graph

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
)

// servicePrincipalConvergeTimeout bounds how long a write waits for the Graph
// service to serve what was just written, and servicePrincipalConvergeInterval
// is the pause between reads. They are variables so unit tests need not wait.
var (
	servicePrincipalConvergeTimeout  = 90 * time.Second
	servicePrincipalConvergeInterval = 2 * time.Second
)

// servicePrincipalConvergeStable is how many consecutive reads must show the
// written values: reads are served by replicas that lag a write by several
// seconds, so a single matching read proves nothing.
const servicePrincipalConvergeStable = 3

// convergedState builds the state after a write. The service principal object
// comes from the write's own response; the storage key and the managed parent
// groups are read until servicePrincipalConvergeStable consecutive reads show
// what the plan asked for. On cancellation or timeout it returns the last
// state read together with an error that names the attribute still differing,
// so the created service principal stays in state and the user sees why the
// apply failed.
func (r *ServicePrincipalResource) convergedState(ctx context.Context, plan servicePrincipalResourceModel, written *graph.GraphServicePrincipal) (*servicePrincipalResourceModel, diag.Diagnostics) {
	descriptor := *written.Descriptor
	timer := time.NewTimer(servicePrincipalConvergeTimeout)
	defer timer.Stop()

	var last *servicePrincipalResourceModel
	stable := 0
	for {
		got, diags := r.flattenWithReads(ctx, plan, written)
		if diags.HasError() {
			if last == nil {
				// The service principal exists: keep it in state so it is not orphaned.
				partial := servicePrincipalKeepSpelling(plan, flattenServicePrincipalResource(written, plan.ServicePrincipalID, types.SetNull(types.StringType)))
				last = &partial
				if !known(plan.ServicePrincipalID) {
					last.ServicePrincipalID = types.StringNull()
				}
			}
			return last, diags
		}
		last = &got
		mismatch := servicePrincipalMismatch(plan, got)
		if mismatch == "" {
			stable++
		} else {
			stable = 0
		}
		if stable >= servicePrincipalConvergeStable {
			return last, diags
		}

		wait := time.NewTimer(servicePrincipalConvergeInterval)
		select {
		case <-ctx.Done():
			wait.Stop()
			diags.AddError("Service principal write was cancelled before it converged",
				fmt.Sprintf("service principal %q: the apply was cancelled (%v) while waiting for %s to read back as written", descriptor, ctx.Err(), mismatchOrAll(mismatch)))
			return last, diags
		case <-timer.C:
			wait.Stop()
			diags.AddError("Service principal write did not converge",
				fmt.Sprintf("service principal %q: %s still did not read back as written after %s (%d consecutive matching reads were required). The Azure DevOps Graph service serves reads from lagging replicas; the write was accepted, so run terraform apply again once it has settled", descriptor, mismatchOrAll(mismatch), servicePrincipalConvergeTimeout, servicePrincipalConvergeStable))
			return last, diags
		case <-wait.C:
		}
	}
}

// servicePrincipalMismatch names the first writable attribute of got that
// differs from the plan, or returns "" when they all match.
func servicePrincipalMismatch(plan, got servicePrincipalResourceModel) string {
	if known(plan.ServicePrincipalID) && !plan.ServicePrincipalID.Equal(got.ServicePrincipalID) {
		return "service_principal_id"
	}
	if known(plan.MemberOf) && !types.Set.Equal(plan.MemberOf, got.MemberOf) {
		return "member_of"
	}
	return ""
}
