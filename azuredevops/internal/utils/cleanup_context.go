package utils

import (
	"context"
	"time"
)

// CleanupTimeout bounds a cleanup that runs after a failed or cancelled create.
const CleanupTimeout = 30 * time.Second

// CleanupContext returns the context a rollback or cleanup runs on: it keeps the values of ctx
// but not its cancellation, so a Ctrl-C that stopped the create still lets the half-made object
// be removed, and it is bounded by CleanupTimeout so the cleanup cannot hang the stop.
// The caller must call the returned cancel function.
func CleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), CleanupTimeout)
}
