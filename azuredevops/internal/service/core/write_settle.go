package core

import (
	"context"
	"fmt"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// writeSettleTimeout bounds how long a write waits for the service's reads to show it.
	writeSettleTimeout = 60 * time.Second
	// writeSettleInterval is the pause between those reads.
	writeSettleInterval = time.Second
	// writeSettleStableReads is how many reads in a row must show the write: reads served
	// by different replicas can flip between the old and the new value for a short while.
	writeSettleStableReads = 2
)

// writeSettleConfig bounds how a write waits for the service's reads to show it.
type writeSettleConfig struct {
	timeout     time.Duration
	interval    time.Duration
	stableReads int
}

// options is the retry wait this configuration bounds; what completes "waiting for ...".
func (c writeSettleConfig) options(what string) retry.Options {
	return retry.Options{What: what, Timeout: c.timeout, Interval: c.interval, Stable: c.stableReads}
}

// defaultWriteSettle is the configuration the proxy and tag definition resources use.
var defaultWriteSettle = writeSettleConfig{
	timeout:     writeSettleTimeout,
	interval:    writeSettleInterval,
	stableReads: writeSettleStableReads,
}

// settleAfterWrite calls check until cfg.stableReads calls in a row report that the read
// shows the write, so that the next refresh does not see the object as it was before the
// write. check returns what is still different (empty when the read matches) or an error,
// which ends the wait. It fails when the service has not shown the write within
// cfg.timeout, naming the last difference, or when ctx ends first.
func settleAfterWrite(ctx context.Context, what string, cfg writeSettleConfig, check func(ctx context.Context) (string, error)) error {
	err := retry.UntilDiff(ctx, cfg.options(what+" to show the write"), func(ctx context.Context) (string, error) {
		difference, err := check(ctx)
		if err != nil {
			return "", fmt.Errorf("reading %s after the write: %w", what, err)
		}
		return difference, nil
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		difference := timeout.LastState
		if difference == "" {
			difference = "reads kept flipping between the old and the new value"
		}
		return fmt.Sprintf("%s did not show the write within %s: %s", what, cfg.timeout, difference)
	})
}
