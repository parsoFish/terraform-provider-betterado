//go:build all || profileavatar

package profileavatar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// A cancelled apply (Ctrl-C) must stop the HTTP call: it fails with context.Canceled and no
// request reaches the server.
func TestProfileAvatarGet_ACancelledContextStopsTheHTTPCall(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte(`{"value":"aGk="}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &ClientImpl{BaseURL: srv.URL, AuthHeader: "Basic abc"}
	_, err := c.GetAvatar(ctx, GetAvatarArgs{Size: SizeSmall})

	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, requests.Load(), "no request is sent for a cancelled context")
}
