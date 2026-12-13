package utils

import (
	"context"
	"net/http"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// RetryOnCondition executes f and retries if isRetryable returns true for the error,
// until timeout passes or ctx ends. Any other error is returned at once.
func RetryOnCondition(ctx context.Context, timeout time.Duration, f func() error, isRetryable func(error) bool) error {
	return retry.Retry(ctx, retry.Options{What: "the call to succeed", Timeout: timeout, Retryable: isRetryable}, func(context.Context) error {
		return f()
	})
}

// RetryOnUnexpectedException retries the given function when Azure DevOps returns
// an "UnexpectedException" (TF401349) error. This error typically occurs due to
// eventual consistency issues where a resource cannot be modified yet because
// dependent resources haven't been fully processed.
func RetryOnUnexpectedException(ctx context.Context, timeout time.Duration, f func() error) error {
	return RetryOnCondition(ctx, timeout, f, func(err error) bool {
		return ResponseWasTypeKey(err, "UnexpectedException")
	})
}

// RetryOnNotFound retries the given function when Azure DevOps returns
// a 404 Not Found status code. This handles eventual consistency where
// a newly created resource may not immediately be visible.
func RetryOnNotFound(ctx context.Context, timeout time.Duration, f func() error) error {
	return RetryOnCondition(ctx, timeout, f, func(err error) bool {
		return ResponseWasStatusCode(err, http.StatusNotFound)
	})
}

// RetryOnContributionNotFound retries the given function when Azure DevOps returns
// a VS403120 error ("Contribution does not exist"). This handles eventual consistency
// where a newly installed extension's contributions may not be immediately available.
func RetryOnContributionNotFound(ctx context.Context, timeout time.Duration, f func() error) error {
	return RetryOnCondition(ctx, timeout, f, func(err error) bool {
		return ResponseContainsStatusMessage(err, "VS403120")
	})
}
