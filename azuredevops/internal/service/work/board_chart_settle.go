package work

import (
	"context"
	"fmt"
	"time"
)

// boardChartSettleConfig bounds the wait for a read to show what was written. The
// service is eventually consistent after a write.
type boardChartSettleConfig struct {
	timeout  time.Duration
	interval time.Duration
	// stableReads is how many reads in a row must show the written value. Replicas of the
	// service catch up one at a time, so a single matching read can be followed by a stale one.
	stableReads int
}

var boardChartDefaultSettle = boardChartSettleConfig{timeout: 60 * time.Second, interval: time.Second, stableReads: 3}

// boardChartPoll calls check until it has reported done stableReads times in a row (once when
// stableReads is not set), returns its error at once, or gives up when the timeout passes or the
// context ends. what names the thing waited for.
func boardChartPoll(ctx context.Context, cfg boardChartSettleConfig, what string, check func(context.Context) (bool, error)) error {
	deadline := time.NewTimer(cfg.timeout)
	defer deadline.Stop()
	tick := time.NewTicker(cfg.interval)
	defer tick.Stop()
	needed := max(cfg.stableReads, 1)
	streak := 0
	for {
		done, err := check(ctx)
		if err != nil {
			return err
		}
		if done {
			streak++
			if streak >= needed {
				return nil
			}
		} else {
			streak = 0
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("stopped while waiting for %s: %w", what, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("timed out after %s waiting for %s", cfg.timeout, what)
		case <-tick.C:
		}
	}
}
