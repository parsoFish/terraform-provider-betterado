package utils

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCleanupContext_SurvivesACancelledRequestButIsBounded(t *testing.T) {
	type key struct{}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), key{}, "v"))
	cancel()

	cleanup, done := CleanupContext(ctx)
	defer done()

	require.NoError(t, cleanup.Err(), "a cancelled request does not cancel its cleanup")
	assert.Equal(t, "v", cleanup.Value(key{}))
	deadline, ok := cleanup.Deadline()
	require.True(t, ok)
	assert.LessOrEqual(t, time.Until(deadline), CleanupTimeout)
}
