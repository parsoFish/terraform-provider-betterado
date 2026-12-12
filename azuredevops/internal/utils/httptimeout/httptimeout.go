// Package httptimeout is the one place that bounds a single HTTP request the provider
// sends. Without it a call made on a context with no deadline (a Read of a resource
// without a timeouts block) waits for ever on a connection that stops answering.
package httptimeout

import (
	"net/http"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// RequestTimeout bounds one HTTP request, from the first byte sent to the last byte of
// the response body read. It is generous on purpose: the service answers a single
// request with a very large body (the ACL of a large project, the log of a long
// pipeline run, a package or an attachment of tens or hundreds of megabytes) and a
// slow link takes minutes to read it, so a legitimate response must never be cut off.
// Ten minutes is far above the slowest such response seen and far below "for ever";
// anything that needs longer is a wait the resource polls for with its own timeout, not
// one request. A context deadline shorter than this still wins.
const RequestTimeout = 10 * time.Minute

// Apply bounds every request made on connection (and so on every SDK client taken from
// it) by RequestTimeout. A bound the connection already carries is kept.
func Apply(connection *azuredevops.Connection) {
	ApplyBound(connection, RequestTimeout)
}

// ApplyBound is Apply with an explicit bound; tests pass a short one.
func ApplyBound(connection *azuredevops.Connection, bound time.Duration) {
	if connection.Timeout != nil {
		return
	}
	connection.Timeout = &bound
}

// NewHTTPClient returns an *http.Client whose every request is bounded by RequestTimeout,
// for the hand-written clients that send their own requests.
func NewHTTPClient() *http.Client {
	return NewHTTPClientBound(RequestTimeout)
}

// NewHTTPClientBound is NewHTTPClient with an explicit bound; tests pass a short one.
func NewHTTPClientBound(bound time.Duration) *http.Client {
	return &http.Client{Timeout: bound}
}
