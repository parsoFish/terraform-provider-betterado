package taskagent

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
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
const (
	orgExtrasSettleInterval = 2 * time.Second
	orgExtrasSettleTimeout  = 2 * time.Minute
)

// orgExtrasSettle calls check until it reports done, the timeout passes or ctx
// ends. check returns done, a short account of what is still stale, and an
// error that stops the wait at once.
func orgExtrasSettle(ctx context.Context, interval, timeout time.Duration, check func() (bool, string, error)) error {
	if interval <= 0 {
		interval = orgExtrasSettleInterval
	}
	if timeout <= 0 {
		timeout = orgExtrasSettleTimeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		done, stale, err := check()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("stopped while waiting for the service to reflect the write (%s): %w", stale, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("the service did not reflect the write within %s: %s", timeout, stale)
		case <-ticker.C:
		}
	}
}
