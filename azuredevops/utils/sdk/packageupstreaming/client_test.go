//go:build all || packageupstreaming

package packageupstreaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/cargo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// location templates, one per protocol route, keyed by the SDK's location id.
var upstreamingTestLocations = []struct{ id, area, template string }{
	{"e27a45d3-711b-41cb-a47a-ae669b6e9076", "npm", "{project}/_apis/npm/{feedId}/packages/{packageName}/upstreaming"},
	{"9859c187-f6ec-41b0-862d-8003b3b404e0", "npm", "{project}/_apis/npm/{feedId}/scopes/{packageScope}/{unscopedPackageName}/upstreaming"},
	{"b41eec47-6472-4efa-bcd5-a2c5607b66ec", "nuget", "{project}/_apis/nuget/{feedId}/packages/{packageName}/upstreaming"},
	{"fba7ba8c-d1f5-4aeb-8f5d-f017a7d5e719", "maven", "{project}/_apis/maven/{feed}/groups/{groupId}/artifacts/{artifactId}/upstreaming"},
	{"21b8c9a7-7080-45be-a5ba-e50bb4c18130", "pypi", "{project}/_apis/pypi/{feedId}/packages/{packageName}/upstreaming"},
}

var upstreamingTestAreas = map[string]string{
	"npm":   "4c83cfc1-f33a-477e-a789-29d38ffca52e",
	"nuget": "b3be7473-68ea-4a81-bfc7-9530baaa19ad",
	"maven": "6f7f8c07-ff36-473c-bcf3-bd6cc9b6c066",
	"pypi":  "92f0314b-06c5-46e0-abe7-15fd9d13276a",
}

type upstreamingTestRequest struct{ method, path, body string }

// upstreamingTestServer serves the resource areas and locations of the four SDK
// protocols and records every upstreaming request. Reads answer with the last
// behaviour written to the same path, "auto" before any write.
func upstreamingTestServer(t *testing.T) (*httptest.Server, func() []upstreamingTestRequest) {
	t.Helper()
	var mu sync.Mutex
	var requests []upstreamingTestRequest
	stored := map[string]string{}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.EqualFold(r.URL.Path, "/_apis/resourceAreas"):
			var areas []string
			for _, id := range upstreamingTestAreas {
				areas = append(areas, fmt.Sprintf(`{"id":%q,"name":"x","locationUrl":%q}`, id, srv.URL))
			}
			_, _ = fmt.Fprintf(w, `{"count":%d,"value":[%s]}`, len(areas), strings.Join(areas, ","))
		case r.Method == http.MethodOptions:
			locs := []string{`{"id":"e81700f7-3be2-46de-8624-2eb35882fcaa","area":"Location","resourceName":"ResourceAreas","routeTemplate":"_apis/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}`}
			for _, l := range upstreamingTestLocations {
				locs = append(locs, fmt.Sprintf(`{"id":%q,"area":%q,"resourceName":"upstreaming","routeTemplate":%q,"resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}`, l.id, l.area, l.template))
			}
			_, _ = fmt.Fprintf(w, `{"count":%d,"value":[%s]}`, len(locs), strings.Join(locs, ","))
		case strings.HasSuffix(r.URL.Path, "/upstreaming"):
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("reading the request body: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			requests = append(requests, upstreamingTestRequest{r.Method, r.URL.Path, string(raw)})
			if r.Method == http.MethodPatch {
				var b struct {
					V string `json:"versionsFromExternalUpstreams"`
				}
				if err := json.Unmarshal(raw, &b); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				stored[r.URL.Path] = b.V
				w.WriteHeader(http.StatusOK)
				return
			}
			v, ok := stored[r.URL.Path]
			if !ok {
				v = "auto"
			}
			_, _ = fmt.Fprintf(w, `{"versionsFromExternalUpstreams":%q}`, v)
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []upstreamingTestRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]upstreamingTestRequest(nil), requests...)
	}
}

type upstreamingFakeCargo struct {
	got      cargo.PackageRef
	behavior string
	err      error
}

func (f *upstreamingFakeCargo) GetUpstreamingBehavior(_ context.Context, p cargo.PackageRef) (string, error) {
	f.got = p
	return f.behavior, f.err
}

func (f *upstreamingFakeCargo) SetUpstreamingBehavior(_ context.Context, p cargo.PackageRef, b string) error {
	f.got, f.behavior = p, b
	return f.err
}
func (f *upstreamingFakeCargo) Yank(context.Context, cargo.VersionRef) error   { return nil }
func (f *upstreamingFakeCargo) Unyank(context.Context, cargo.VersionRef) error { return nil }
func (f *upstreamingFakeCargo) IsYanked(context.Context, cargo.VersionRef) (bool, bool, error) {
	return false, false, nil
}

func TestPackageUpstreamingClient_RoundTripPerProtocol(t *testing.T) {
	srv, requests := upstreamingTestServer(t)
	c := NewClient(azuredevops.NewAnonymousConnection(srv.URL), &upstreamingFakeCargo{})

	cases := []struct {
		name, protocol, pkg, wantPath string
	}{
		{"npm", "npm", "left-pad", "/proj/_apis/npm/feed/packages/left-pad/upstreaming"},
		{"npm scoped", "npm", "@scope/name", "/proj/_apis/npm/feed/scopes/scope/name/upstreaming"},
		{"nuget", "nuget", "Some.Package", "/proj/_apis/nuget/feed/packages/Some.Package/upstreaming"},
		{"maven", "maven", "org.example:artifact", "/proj/_apis/maven/feed/groups/org.example/artifacts/artifact/upstreaming"},
		{"pypi", "pypi", "requests", "/proj/_apis/pypi/feed/packages/requests/upstreaming"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := PackageArgs{Protocol: Protocol(tc.protocol), Project: "proj", FeedID: "feed", PackageName: tc.pkg}
			ctx := context.Background()

			got, err := c.Get(ctx, args)
			require.NoError(t, err)
			assert.Equal(t, BehaviorAuto, got, "a package with no setting reads as auto")

			require.NoError(t, c.Set(ctx, args, BehaviorAllowExternalVersions))
			got, err = c.Get(ctx, args)
			require.NoError(t, err)
			assert.Equal(t, BehaviorAllowExternalVersions, got)

			var patch *upstreamingTestRequest
			for _, r := range requests() {
				if r.method == http.MethodPatch && r.path == tc.wantPath {
					r := r
					patch = &r
				}
			}
			require.NotNil(t, patch, "no PATCH reached %s; requests: %v", tc.wantPath, requests())
			assert.JSONEq(t, `{"versionsFromExternalUpstreams":"allowExternalVersions"}`, patch.body)
		})
	}
}

func TestPackageUpstreamingClient_CargoDelegates(t *testing.T) {
	fake := &upstreamingFakeCargo{behavior: "auto"}
	c := NewClient(azuredevops.NewAnonymousConnection("http://127.0.0.1:0"), fake)
	args := PackageArgs{Protocol: ProtocolCargo, Project: "proj", FeedID: "feed", PackageName: "serde"}

	require.NoError(t, c.Set(context.Background(), args, BehaviorAllowExternalVersions))
	assert.Equal(t, cargo.PackageRef{Project: "proj", FeedID: "feed", Name: "serde"}, fake.got)
	assert.Equal(t, BehaviorAllowExternalVersions, fake.behavior)

	got, err := c.Get(context.Background(), args)
	require.NoError(t, err)
	assert.Equal(t, BehaviorAllowExternalVersions, got)

	fake.err = errors.New("boom")
	_, err = c.Get(context.Background(), args)
	assert.ErrorContains(t, err, "boom")
}

func TestPackageUpstreamingClient_RejectsBadArguments(t *testing.T) {
	c := NewClient(azuredevops.NewAnonymousConnection("http://127.0.0.1:0"), &upstreamingFakeCargo{})
	ctx := context.Background()
	for name, args := range map[string]PackageArgs{
		"unknown protocol":      {Protocol: "rubygems", FeedID: "f", PackageName: "x"},
		"empty feed":            {Protocol: ProtocolNpm, PackageName: "x"},
		"empty package":         {Protocol: ProtocolNpm, FeedID: "f"},
		"maven without colon":   {Protocol: ProtocolMaven, FeedID: "f", PackageName: "artifact"},
		"maven three parts":     {Protocol: ProtocolMaven, FeedID: "f", PackageName: "a:b:c"},
		"scoped npm no name":    {Protocol: ProtocolNpm, FeedID: "f", PackageName: "@scope"},
		"scoped npm empty name": {Protocol: ProtocolNpm, FeedID: "f", PackageName: "@scope/"},
	} {
		_, err := c.Get(ctx, args)
		assert.Error(t, err, name)
		assert.Error(t, c.Set(ctx, args, BehaviorAuto), name)
	}
	good := PackageArgs{Protocol: ProtocolCargo, FeedID: "f", PackageName: "x"}
	assert.Error(t, c.Set(ctx, good, "block"), "only the two service behaviours are sent")
}

func TestSplitNames(t *testing.T) {
	scope, name, ok := SplitNpmScope("@types/node")
	assert.True(t, ok)
	assert.Equal(t, "types", scope)
	assert.Equal(t, "node", name)
	_, name, ok = SplitNpmScope("left-pad")
	assert.False(t, ok)
	assert.Equal(t, "left-pad", name)

	group, artifact, ok := SplitMavenName("org.x:y")
	assert.True(t, ok)
	assert.Equal(t, "org.x", group)
	assert.Equal(t, "y", artifact)
}
