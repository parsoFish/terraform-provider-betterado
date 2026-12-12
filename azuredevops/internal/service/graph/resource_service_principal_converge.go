package graph

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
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
	var last *servicePrincipalResourceModel
	var mismatch string
	var failed diag.Diagnostics
	err := retry.UntilDiff(ctx, retry.Options{
		What:     fmt.Sprintf("service principal %q to read back as written", descriptor),
		Timeout:  servicePrincipalConvergeTimeout,
		Interval: servicePrincipalConvergeInterval,
		Stable:   servicePrincipalConvergeStable,
	}, func(ctx context.Context) (string, error) {
		got, diags := r.flattenWithReads(ctx, plan, written)
		if diags.HasError() {
			failed = diags
			return "", diagsErr{diags}
		}
		last = &got
		mismatch = servicePrincipalMismatch(plan, got)
		return mismatch, nil
	})
	var diags diag.Diagnostics
	var readFailed diagsErr
	switch {
	case err == nil:
	case errors.As(err, &readFailed):
		if last == nil {
			// The service principal exists: keep it in state so it is not orphaned.
			partial := servicePrincipalKeepSpelling(plan, flattenServicePrincipalResource(written, plan.ServicePrincipalID, types.SetNull(types.StringType)))
			last = &partial
			if !known(plan.ServicePrincipalID) {
				last.ServicePrincipalID = types.StringNull()
			}
		}
		return last, failed
	case retry.IsTimeout(err) && !retry.ContextEnded(err):
		diags.AddError("Service principal write did not converge",
			fmt.Sprintf("service principal %q: %s still did not read back as written after %s (%d consecutive matching reads were required). The Azure DevOps Graph service serves reads from lagging replicas; the write was accepted, so run terraform apply again once it has settled", descriptor, mismatchOrAll(mismatch), servicePrincipalConvergeTimeout, servicePrincipalConvergeStable))
	default:
		diags.AddError("Service principal write was cancelled before it converged",
			fmt.Sprintf("service principal %q: the apply was cancelled (%v) while waiting for %s to read back as written", descriptor, ctx.Err(), mismatchOrAll(mismatch)))
	}
	return last, diags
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
