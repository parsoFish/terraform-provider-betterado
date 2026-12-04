//go:build all || feed

package feedpackages

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type feedPackagesFakeTransport struct {
	root   string
	method string
	url    string
	body   string
	reply  string
	err    error
}

func (f *feedPackagesFakeTransport) areaURL(context.Context) (string, error) { return f.root, nil }

func (f *feedPackagesFakeTransport) do(_ context.Context, method, fullURL string, body []byte) ([]byte, error) {
	f.method, f.url, f.body = method, fullURL, string(body)
	return []byte(f.reply), f.err
}

func feedPackagesClientWith(t *feedPackagesFakeTransport) *ClientImpl {
	return &ClientImpl{distTags: t}
}

func TestUnitFeedPackages_RegistryPath(t *testing.T) {
	cases := map[string]struct {
		args    DistTagArgs
		withTag bool
		want    string
		wantErr bool
	}{
		"org feed, list": {
			args: DistTagArgs{FeedID: "f1", PackageName: "left-pad"},
			want: "_packaging/f1/npm/registry/-/package/left-pad/dist-tags",
		},
		"project feed, tag": {
			args: DistTagArgs{Project: "p1", FeedID: "f1", PackageName: "left-pad", Tag: "beta"}, withTag: true,
			want: "p1/_packaging/f1/npm/registry/-/package/left-pad/dist-tags/beta",
		},
		"scoped package keeps its scope in one segment": {
			args: DistTagArgs{FeedID: "f1", PackageName: "@scope/name", Tag: "next"}, withTag: true,
			want: "_packaging/f1/npm/registry/-/package/@scope%2Fname/dist-tags/next",
		},
		"empty feed":    {args: DistTagArgs{PackageName: "x", Tag: "t"}, withTag: true, wantErr: true},
		"empty package": {args: DistTagArgs{FeedID: "f", Tag: "t"}, withTag: true, wantErr: true},
		"empty tag":     {args: DistTagArgs{FeedID: "f", PackageName: "x"}, withTag: true, wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := registryPath(tc.args, tc.withTag)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestUnitFeedPackages_SplitNpmScope(t *testing.T) {
	scope, name, scoped := SplitNpmScope("@scope/name")
	assert.True(t, scoped)
	assert.Equal(t, "scope", scope)
	assert.Equal(t, "name", name)

	for _, in := range []string{"plain", "@scope", "@/name", "@scope/", "@a/b/c"} {
		_, got, scoped := SplitNpmScope(in)
		assert.False(t, scoped, in)
		assert.Equal(t, in, got, in)
	}
}

func TestUnitFeedPackages_SetDistTag_PutsTheVersionAsABareJSONString(t *testing.T) {
	f := &feedPackagesFakeTransport{root: "https://pkgs.example/org/"}
	err := feedPackagesClientWith(f).SetNpmDistTag(context.Background(),
		DistTagArgs{Project: "p", FeedID: "f", PackageName: "@s/n", Tag: "beta"}, "1.2.3")
	require.NoError(t, err)
	assert.Equal(t, http.MethodPut, f.method)
	assert.Equal(t, "https://pkgs.example/org/p/_packaging/f/npm/registry/-/package/@s%2Fn/dist-tags/beta", f.url)
	assert.Equal(t, `"1.2.3"`, f.body)
}

func TestUnitFeedPackages_SetDistTag_RejectsAnEmptyVersion(t *testing.T) {
	f := &feedPackagesFakeTransport{root: "https://pkgs.example/org"}
	err := feedPackagesClientWith(f).SetNpmDistTag(context.Background(), DistTagArgs{FeedID: "f", PackageName: "n", Tag: "t"}, " ")
	require.Error(t, err)
	assert.Empty(t, f.method, "nothing may be sent")
}

func TestUnitFeedPackages_GetDistTags_DecodesTheTagMap(t *testing.T) {
	f := &feedPackagesFakeTransport{root: "https://pkgs.example/org", reply: `{"latest":"1.0.0","beta":"2.0.0-rc1"}`}
	tags, err := feedPackagesClientWith(f).GetNpmDistTags(context.Background(), DistTagArgs{FeedID: "f", PackageName: "n"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"latest": "1.0.0", "beta": "2.0.0-rc1"}, tags)
	assert.Equal(t, http.MethodGet, f.method)
	assert.Equal(t, "https://pkgs.example/org/_packaging/f/npm/registry/-/package/n/dist-tags", f.url)
}

func TestUnitFeedPackages_GetDistTags_EmptyReplyIsNoTags(t *testing.T) {
	f := &feedPackagesFakeTransport{root: "https://pkgs.example/org"}
	tags, err := feedPackagesClientWith(f).GetNpmDistTags(context.Background(), DistTagArgs{FeedID: "f", PackageName: "n"})
	require.NoError(t, err)
	assert.Empty(t, tags)
}

func TestUnitFeedPackages_GetDistTags_MalformedReplyIsAnError(t *testing.T) {
	f := &feedPackagesFakeTransport{root: "https://pkgs.example/org", reply: `[1,2]`}
	_, err := feedPackagesClientWith(f).GetNpmDistTags(context.Background(), DistTagArgs{FeedID: "f", PackageName: "n"})
	require.Error(t, err)
}

func TestUnitFeedPackages_DeleteDistTag_SendsDelete(t *testing.T) {
	f := &feedPackagesFakeTransport{root: "https://pkgs.example/org"}
	require.NoError(t, feedPackagesClientWith(f).DeleteNpmDistTag(context.Background(), DistTagArgs{FeedID: "f", PackageName: "n", Tag: "beta"}))
	assert.Equal(t, http.MethodDelete, f.method)
	assert.Equal(t, "https://pkgs.example/org/_packaging/f/npm/registry/-/package/n/dist-tags/beta", f.url)
}

func TestUnitFeedPackages_Transport_KeepsTheStatusOfAReplyThatIsNotAnAzureDevOpsError(t *testing.T) {
	// A registry route answers an unknown tag with a bare 404 and a body the SDK
	// cannot decode as an error document; the caller still needs the 404.
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		if r.Method == http.MethodDelete {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<html>not here</html>"))
			return
		}
		_, _ = w.Write([]byte(`{"latest":"1.0.0"}`))
	}))
	defer srv.Close()

	conn := azuredevops.NewPatConnection(srv.URL, "pat")
	tr := &sdkDistTagTransport{connection: conn, client: conn.GetClientByUrl(srv.URL)}

	out, err := tr.do(context.Background(), http.MethodPut, srv.URL+"/x", []byte(`"1.0.0"`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"latest":"1.0.0"}`, string(out))
	assert.NotEmpty(t, gotAuth, "the request must be signed")
	assert.Equal(t, `"1.0.0"`, gotBody)

	_, err = tr.do(context.Background(), http.MethodDelete, srv.URL+"/x", nil)
	require.Error(t, err)
	assert.True(t, utils.ResponseWasNotFound(err), "%T %v", err, err)
}

func TestUnitFeedPackages_AsWrappedErrorValue_NormalisesThePointerForm(t *testing.T) {
	status := http.StatusNotFound
	assert.True(t, utils.ResponseWasNotFound(asWrappedErrorValue(&azuredevops.WrappedError{StatusCode: &status})))
	assert.Nil(t, asWrappedErrorValue(nil))
	plain := errors.New("boom")
	assert.Equal(t, plain, asWrappedErrorValue(plain))
}
