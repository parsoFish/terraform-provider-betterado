package utils

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRetryOnCondition_retriesWhileTheConditionHolds(t *testing.T) {
	busy := errors.New("busy")
	calls := 0

	err := RetryOnCondition(context.Background(), time.Minute, func() error {
		calls++
		if calls < 2 {
			return busy
		}
		return nil
	}, func(err error) bool { return errors.Is(err, busy) })

	require.NoError(t, err)
	require.Equal(t, 2, calls)
}

func TestRetryOnCondition_stopsAtAnErrorTheConditionRejects(t *testing.T) {
	fatal := errors.New("fatal")
	calls := 0

	err := RetryOnCondition(context.Background(), time.Minute, func() error {
		calls++
		return fatal
	}, func(error) bool { return false })

	require.ErrorIs(t, err, fatal)
	require.Equal(t, 1, calls)
}

func TestRetryOnCondition_givesUpAtTheTimeoutWithTheLastError(t *testing.T) {
	busy := errors.New("busy")

	err := RetryOnCondition(context.Background(), 30*time.Millisecond, func() error { return busy },
		func(error) bool { return true })

	require.ErrorIs(t, err, busy)
}
