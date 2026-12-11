package httptimeout

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testBound is the shortened bound the tests use in place of RequestTimeout.
const testBound = 150 * time.Millisecond

// testMaxElapsed is how long a call may take before the bound is considered not to hold.
const testMaxElapsed = 10 * time.Second

// silentServer accepts requests and never answers them until the test ends.
func silentServer(t *testing.T) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})
	return srv
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout())
}

func TestRequestTimeoutIsGenerousButFinite(t *testing.T) {
	assert.GreaterOrEqual(t, RequestTimeout, 5*time.Minute, "a large ACL or a pipeline log must fit")
	assert.LessOrEqual(t, RequestTimeout, time.Hour)
	assert.Equal(t, RequestTimeout, NewHTTPClient().Timeout)
}

func TestNewHTTPClientBound_ACallToAServerThatNeverAnswersTimesOut(t *testing.T) {
	srv := silentServer(t)
	start := time.Now()
	_, err := NewHTTPClientBound(testBound).Get(srv.URL) //nolint:noctx // the call has no context deadline on purpose
	require.Error(t, err)
	assert.True(t, isTimeout(err), "got %v", err)
	assert.Less(t, time.Since(start), testMaxElapsed)
}

func TestApplyBound_ACallOnAnSDKClientToAServerThatNeverAnswersTimesOut(t *testing.T) {
	srv := silentServer(t)
	connection := &azuredevops.Connection{BaseUrl: srv.URL, SuppressFedAuthRedirect: true}
	ApplyBound(connection, testBound)

	start := time.Now()
	// no deadline on the context: only the bound on the connection ends the call
	_, err := connection.GetClientByUrl(srv.URL).GetResourceAreas(context.Background())
	require.Error(t, err)
	assert.True(t, isTimeout(err), "got %v", err)
	assert.Less(t, time.Since(start), testMaxElapsed)
}

func TestApply_SetsTheDefaultBoundAndKeepsOneAlreadySet(t *testing.T) {
	fresh := &azuredevops.Connection{}
	Apply(fresh)
	require.NotNil(t, fresh.Timeout)
	assert.Equal(t, RequestTimeout, *fresh.Timeout)

	custom := testBound
	set := &azuredevops.Connection{Timeout: &custom}
	Apply(set)
	assert.Equal(t, testBound, *set.Timeout)
}
