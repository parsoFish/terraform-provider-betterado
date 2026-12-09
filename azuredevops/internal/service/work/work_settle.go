package work

import (
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// workSettleConfig bounds how long a write waits for the service's reads to show
// it. The service is eventually consistent after a write: a read issued straight
// after can still answer as it did before. A zero timeout or interval is the retry
// package's default.
type workSettleConfig struct {
	timeout  time.Duration
	interval time.Duration
	// stableReads is how many reads in a row must show the write: replicas of the
	// service catch up one at a time, so a single matching read can be followed by a stale one.
	stableReads int
}

// options is the retry wait this configuration bounds; what completes "waiting for ...".
func (c workSettleConfig) options(what string) retry.Options {
	return retry.Options{What: what, Timeout: c.timeout, Interval: c.interval, Stable: c.stableReads}
}

// Each settling resource has its own name for the same configuration.
type (
	boardChartSettleConfig      = workSettleConfig
	teamFieldValuesSettleConfig = workSettleConfig
	teamSettingsSettleConfig    = workSettleConfig
	teamIterationSettleConfig   = workSettleConfig
)
