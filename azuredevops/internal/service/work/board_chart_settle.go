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
}

var boardChartDefaultSettle = boardChartSettleConfig{timeout: 60 * time.Second, interval: 2 * time.Second}

// boardChartPoll calls check until it reports done, returns its error at once, or gives
// up when the timeout passes or the context ends. what names the thing waited for.
func boardChartPoll(ctx context.Context, cfg boardChartSettleConfig, what string, check func(context.Context) (bool, error)) error {
	deadline := time.NewTimer(cfg.timeout)
	defer deadline.Stop()
	tick := time.NewTicker(cfg.interval)
	defer tick.Stop()
	for {
		done, err := check(ctx)
		if err != nil {
			return err
		}
		if done {
			return nil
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
