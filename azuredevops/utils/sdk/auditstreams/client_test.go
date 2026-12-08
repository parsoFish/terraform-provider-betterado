//go:build all || auditstreams

package auditstreams

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type auditStreamsSeen struct {
	method string
	path   string
	query  string
	accept string
	body   string
}

func auditStreamsTestClient(t *testing.T, status int, response string, seen *auditStreamsSeen) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*seen = auditStreamsSeen{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, accept: r.Header.Get("Accept"), body: string(raw)}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	return NewClient(&azuredevops.Connection{BaseUrl: server.URL, SuppressFedAuthRedirect: true})
}

func TestAuditStreams_DecodesNamedStatusAndRFC3339(t *testing.T) {
	var seen auditStreamsSeen
	c := auditStreamsTestClient(t, http.StatusOK, `{"id":2,"status":"disabledByUser","statusReason":"by hand","createdTime":"2026-01-02T03:04:05.678+01:00"}`, &seen)
	got, err := c.GetStream(context.Background(), 2)
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, seen.method)
	assert.Equal(t, "/_apis/audit/streams/2", seen.path)
	assert.Equal(t, StatusDisabledByUser, got.Status)
	assert.Equal(t, "by hand", got.StatusReason)
	assert.Equal(t, "2026-01-02T02:04:05Z", got.CreatedTime)
}

func TestAuditStreams_RejectsUndecodableStatus(t *testing.T) {
	var seen auditStreamsSeen
	c := auditStreamsTestClient(t, http.StatusOK, `{"id":2,"status":{"x":1}}`, &seen)
	_, err := c.GetStream(context.Background(), 2)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status")
}

func TestAuditStreams_GetNotFoundIsA404(t *testing.T) {
	var seen auditStreamsSeen
	c := auditStreamsTestClient(t, http.StatusNotFound, `{"message":"VS403697: A stream with an Id of 9 cannot be found","typeKey":"StreamNotFoundException"}`, &seen)
	_, err := c.GetStream(context.Background(), 9)
	require.Error(t, err)
	wrapped, ok := err.(azuredevops.WrappedError)
	require.True(t, ok, "a service error is an azuredevops.WrappedError value, as utils.ResponseWasNotFound expects")
	require.NotNil(t, wrapped.StatusCode)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
}

func TestAuditStreams_GetDecodesNumericStatusAndLegacyDate(t *testing.T) {
	var seen auditStreamsSeen
	c := auditStreamsTestClient(t, http.StatusOK, `{"id":7,"consumerType":"Splunk","displayName":"d",
		"consumerInputs":{"SplunkUrl":"https://splunk.example.com","SplunkEventCollectorToken":"****"},
		"status":1,"statusReason":null,"updatedTime":"/Date(1565715592526)/"}`, &seen)
	got, err := c.GetStream(context.Background(), 7)
	require.NoError(t, err)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
	assert.Equal(t, 7, got.ID)
	assert.Equal(t, StatusEnabled, got.Status)
	assert.Equal(t, "2019-08-13T16:59:52Z", got.UpdatedTime)
	assert.Empty(t, got.CreatedTime)
	assert.Equal(t, "****", got.ConsumerInputs["SplunkEventCollectorToken"])
}

func TestAuditStreams_GetRefusesANonPositiveID(t *testing.T) {
	var seen auditStreamsSeen
	c := auditStreamsTestClient(t, http.StatusOK, `{}`, &seen)
	_, err := c.GetStream(context.Background(), 0)
	require.Error(t, err)
	assert.Empty(t, seen.method)
}

func TestAuditStreams_UnavailableClientReportsItsReason(t *testing.T) {
	c := UnavailableClient{Err: assert.AnError}
	_, err := c.GetStream(context.Background(), 1)
	require.ErrorIs(t, err, assert.AnError)
	_, err = UnavailableClient{}.GetStream(context.Background(), 1)
	require.Error(t, err)
}
