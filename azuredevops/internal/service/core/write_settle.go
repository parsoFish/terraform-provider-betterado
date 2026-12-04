package core

import (
	"context"
	"fmt"
	"time"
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
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	lastDifference := ""
	for {
		difference, err := check(ctx)
		if err != nil {
			return fmt.Errorf("reading %s after the write: %w", what, err)
		}
		if difference == "" {
			stable++
			if stable >= cfg.stableReads {
				return nil
			}
		} else {
			stable = 0
			lastDifference = difference
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			if lastDifference == "" {
				lastDifference = "reads kept flipping between the old and the new value"
			}
			return fmt.Errorf("%s did not show the write within %s: %s", what, cfg.timeout, lastDifference)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s to show the write: %w", what, ctx.Err())
		case <-time.After(cfg.interval):
		}
	}
}
