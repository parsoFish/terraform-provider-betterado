//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeSettleTestConfig() writeSettleConfig {
	return writeSettleConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 3}
}

func TestSettleAfterWrite_NeedsStableReadsInARow(t *testing.T) {
	t.Parallel()
	// match, flip back to stale, then three matches: the early match is not proof.
	answers := []string{"", "stale", "", "", ""}
	calls := 0
	err := settleAfterWrite(context.Background(), "the list", writeSettleTestConfig(), func(context.Context) (string, error) {
		answer := answers[calls]
		calls++
		return answer, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 5, calls)
}

func TestSettleAfterWrite_TimesOutNamingTheLastDifference(t *testing.T) {
	t.Parallel()
	cfg := writeSettleConfig{timeout: 30 * time.Millisecond, interval: 5 * time.Millisecond, stableReads: 2}
	err := settleAfterWrite(context.Background(), "the list", cfg, func(context.Context) (string, error) {
		return "name is old", nil
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the list did not show the write")
	assert.Contains(t, err.Error(), "name is old")
}

func TestSettleAfterWrite_ReadErrorEndsTheWait(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	calls := 0
	err := settleAfterWrite(context.Background(), "the list", writeSettleTestConfig(), func(context.Context) (string, error) {
		calls++
		return "", boom
	})
	require.ErrorIs(t, err, boom)
	assert.Equal(t, 1, calls)
}

func TestSettleAfterWrite_StopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cfg := writeSettleConfig{timeout: time.Minute, interval: 10 * time.Millisecond, stableReads: 2}
	err := settleAfterWrite(ctx, "the list", cfg, func(context.Context) (string, error) {
		cancel()
		return "stale", nil
	})
	require.ErrorIs(t, err, context.Canceled)
}
