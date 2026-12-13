//go:build all || cargo

package cargo

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type cargoTestRequest struct{ method, path, accept, body string }

// cargoTestServer answers every request with the given status and body and
// records what it received.
func cargoTestServer(t *testing.T, status int, reply string) (*ClientImpl, func() []cargoTestRequest) {
	t.Helper()
	var mu sync.Mutex
	var got []cargoTestRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading the request body: %v", err)
		}
		mu.Lock()
		got = append(got, cargoTestRequest{r.Method, r.URL.Path, r.Header.Get("Accept"), string(raw)})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if _, err := w.Write([]byte(reply)); err != nil {
			t.Errorf("writing the reply: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClientForURL(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)
	return c, func() []cargoTestRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]cargoTestRequest(nil), got...)
	}
}

func TestUpstreamingBehavior_GetAndSet(t *testing.T) {
	c, requests := cargoTestServer(t, http.StatusOK, `{"versionsFromExternalUpstreams":"allowExternalVersions"}`)
	ctx := context.Background()

	got, err := c.GetUpstreamingBehavior(ctx, PackageRef{Project: "proj", FeedID: "feed", Name: "serde"})
	require.NoError(t, err)
	assert.Equal(t, "allowExternalVersions", got)

	require.NoError(t, c.SetUpstreamingBehavior(ctx, PackageRef{FeedID: "feed", Name: "serde"}, "auto"))

	reqs := requests()
	require.Len(t, reqs, 2)
	assert.Equal(t, http.MethodGet, reqs[0].method)
	assert.Equal(t, "/proj/_apis/packaging/feeds/feed/cargo/packages/serde/upstreaming", reqs[0].path)
	assert.Contains(t, reqs[0].accept, "api-version=7.1-preview.1")
	assert.Equal(t, http.MethodPatch, reqs[1].method)
	assert.Equal(t, "/_apis/packaging/feeds/feed/cargo/packages/serde/upstreaming", reqs[1].path, "no project, no project segment")
	assert.JSONEq(t, `{"versionsFromExternalUpstreams":"auto"}`, reqs[1].body)
}

func TestUpstreamingBehavior_Errors(t *testing.T) {
	c, _ := cargoTestServer(t, http.StatusNotFound, `{"message":"no such feed","typeKey":"FeedNotFoundException"}`)
	_, err := c.GetUpstreamingBehavior(context.Background(), PackageRef{FeedID: "feed", Name: "serde"})
	require.Error(t, err)
	assert.True(t, utils.ResponseWasNotFound(err), "a 404 is recognised as not found: %v", err)
	assert.True(t, utils.ResponseWasStatusCode(err, http.StatusNotFound))

	c, _ = cargoTestServer(t, http.StatusInternalServerError, `{"message":"boom"}`)
	err = c.SetUpstreamingBehavior(context.Background(), PackageRef{FeedID: "feed", Name: "serde"}, "auto")
	require.Error(t, err)
	assert.False(t, utils.ResponseWasNotFound(err))
	assert.True(t, utils.ResponseWasStatusCode(err, http.StatusInternalServerError))

	c, _ = cargoTestServer(t, http.StatusOK, `not json`)
	_, err = c.GetUpstreamingBehavior(context.Background(), PackageRef{FeedID: "feed", Name: "serde"})
	assert.ErrorContains(t, err, "decoding")
}

func TestYankAndUnyank(t *testing.T) {
	c, requests := cargoTestServer(t, http.StatusOK, `{"ok":true}`)
	ctx := context.Background()
	v := VersionRef{PackageRef: PackageRef{Project: "proj", FeedID: "feed", Name: "my-crate"}, Version: "1.2.3"}

	require.NoError(t, c.Yank(ctx, v))
	require.NoError(t, c.Unyank(ctx, v))

	reqs := requests()
	require.Len(t, reqs, 2)
	assert.Equal(t, http.MethodDelete, reqs[0].method)
	assert.Equal(t, "/proj/_packaging/feed/cargo/api/v1/crates/my-crate/1.2.3/yank", reqs[0].path)
	assert.Equal(t, http.MethodPut, reqs[1].method)
	assert.Equal(t, "/proj/_packaging/feed/cargo/api/v1/crates/my-crate/1.2.3/unyank", reqs[1].path)
}

func TestYank_ErrorIsReturned(t *testing.T) {
	c, _ := cargoTestServer(t, http.StatusNotFound, `{"message":"crate not found"}`)
	err := c.Yank(context.Background(), VersionRef{PackageRef: PackageRef{FeedID: "feed", Name: "x"}, Version: "1.0.0"})
	require.Error(t, err)
	assert.True(t, utils.ResponseWasNotFound(err))
}

func TestIsYanked(t *testing.T) {
	index := strings.Join([]string{
		`{"name":"my-crate","vers":"1.0.0","yanked":false}`,
		``,
		`{"name":"my-crate","vers":"1.1.0","yanked":true}`,
	}, "\n")
	c, requests := cargoTestServer(t, http.StatusOK, index)
	ctx := context.Background()
	pkg := PackageRef{Project: "proj", FeedID: "feed", Name: "My-Crate"}

	yanked, found, err := c.IsYanked(ctx, VersionRef{PackageRef: pkg, Version: "1.1.0"})
	require.NoError(t, err)
	assert.True(t, found)
	assert.True(t, yanked)

	yanked, found, err = c.IsYanked(ctx, VersionRef{PackageRef: pkg, Version: "1.0.0"})
	require.NoError(t, err)
	assert.True(t, found)
	assert.False(t, yanked)

	_, found, err = c.IsYanked(ctx, VersionRef{PackageRef: pkg, Version: "9.9.9"})
	require.NoError(t, err)
	assert.False(t, found, "a version the index does not list is not found")

	assert.Equal(t, "/proj/_packaging/feed/cargo/index/my/-c/my-crate", requests()[0].path, "the index path is lower-cased")
}

func TestIsYanked_NotFoundAndMalformed(t *testing.T) {
	c, _ := cargoTestServer(t, http.StatusNotFound, `{"message":"gone"}`)
	_, found, err := c.IsYanked(context.Background(), VersionRef{PackageRef: PackageRef{FeedID: "f", Name: "x"}, Version: "1.0.0"})
	require.NoError(t, err, "a missing index file is a version that is not there")
	assert.False(t, found)

	c, _ = cargoTestServer(t, http.StatusInternalServerError, `{"message":"boom"}`)
	_, _, err = c.IsYanked(context.Background(), VersionRef{PackageRef: PackageRef{FeedID: "f", Name: "x"}, Version: "1.0.0"})
	assert.Error(t, err, "another status is an error, never read as not found")

	c, _ = cargoTestServer(t, http.StatusOK, "{not json}\n")
	_, _, err = c.IsYanked(context.Background(), VersionRef{PackageRef: PackageRef{FeedID: "f", Name: "x"}, Version: "1.0.0"})
	assert.ErrorContains(t, err, "sparse-index")
}

func TestIndexPath(t *testing.T) {
	for name, want := range map[string]string{
		"a": "1/a", "ab": "2/ab", "abc": "3/a/abc", "abcd": "ab/cd/abcd", "Serde-Json": "se/rd/serde-json",
	} {
		assert.Equal(t, want, indexPath(name), name)
	}
}

func TestValidation(t *testing.T) {
	c := NewClientForURL(azuredevops.NewAnonymousConnection("http://127.0.0.1:0"), "http://127.0.0.1:0")
	ctx := context.Background()
	_, err := c.GetUpstreamingBehavior(ctx, PackageRef{Name: "x"})
	assert.Error(t, err, "empty feed")
	assert.Error(t, c.SetUpstreamingBehavior(ctx, PackageRef{FeedID: "f"}, "auto"), "empty name")
	assert.Error(t, c.SetUpstreamingBehavior(ctx, PackageRef{FeedID: "f", Name: "x"}, " "), "empty behaviour")
	assert.Error(t, c.Yank(ctx, VersionRef{PackageRef: PackageRef{FeedID: "f", Name: "x"}}), "empty version")
}
