package taskagent

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// orgExtrasClientFrom unwraps the provider data every data source and resource
// of the organisation-scope task agent objects is configured with.
func orgExtrasClientFrom(providerData any) (*client.AggregatedClient, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", providerData),
		)
		return nil, diags
	}
	return agg, diags
}

func orgExtrasString(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

func orgExtrasBool(p *bool) types.Bool {
	if p == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*p)
}

func orgExtrasInt64(p *int) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*p))
}

func orgExtrasUUID(p *uuid.UUID) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(p.String())
}

// The service is eventually consistent after a write, so a resource of the
// organisation-scope objects reads back until the read reflects the write.
const ()

// orgExtrasSettle calls check until it reports done, the timeout passes or ctx
// ends. check returns done, a short account of what is still stale, and an
// error that stops the wait at once. A zero interval or timeout is the retry
// package's default.
func orgExtrasSettle(ctx context.Context, interval, timeout time.Duration, check func() (bool, string, error)) error {
	err := retry.UntilDiff(ctx, retry.Options{
		What:     "the service to reflect the write",
		Timeout:  retry.Or(timeout, orgExtrasSettleTimeout),
		Interval: interval,
	}, func(context.Context) (string, error) {
		done, stale, err := check()
		if err != nil || done {
			return "", err
		}
		if stale == "" {
			stale = "the read still shows the old state"
		}
		return stale, nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("the service did not reflect the write within %s: %s", t.Timeout, t.LastState)
	})
}

// orgExtrasSettleTimeout bounds the wait for an organisation-scope object to reflect a write.
const orgExtrasSettleTimeout = 2 * time.Minute
