//go:build all || agentpackages

package agentpackages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const agentPackagesLocationsBody = `{"count":1,"value":[{"id":"8ffcd551-079c-493a-9c02-54346299d144","area":"distributedtask","resourceName":"packages","routeTemplate":"_apis/{area}/{resource}/{packageType}/{platform}/{version}","resourceVersion":2,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`

const agentPackagesOne = `{"type":"agent","platform":"linux-x64","createdOn":"2026-11-16T05:11:26.747Z","version":{"major":5,"minor":282,"patch":0},"downloadUrl":"https://example.invalid/vsts-agent-linux-x64-5.282.0.tar.gz","hashValue":"abc","infoUrl":"https://example.invalid/info","filename":"vsts-agent-linux-x64-5.282.0.tar.gz"}`

// agentPackagesRecorder records the GET requests that reach the fake service.
type agentPackagesRecorder struct {
	mu    sync.Mutex
	paths []string
	query []string
}

func (r *agentPackagesRecorder) add(req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.paths = append(r.paths, req.URL.Path)
	r.query = append(r.query, req.URL.RawQuery)
}

func agentPackagesTestClient(t *testing.T, status int, body string) (Client, *agentPackagesRecorder) {
	t.Helper()
	rec := &agentPackagesRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(agentPackagesLocationsBody))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/_apis/distributedtask/packages/"):
			rec.add(r)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), rec
}

func agentPackagesStr(s string) *string { return &s }

func TestUnitAgentPackages_GetPackage(t *testing.T) {
	c, rec := agentPackagesTestClient(t, http.StatusOK, agentPackagesOne)
	got, err := c.GetPackage(context.Background(), GetPackageArgs{
		PackageType: agentPackagesStr("agent"), Platform: agentPackagesStr("linux-x64"), Version: agentPackagesStr("5.282.0"),
	})
	require.NoError(t, err)
	assert.Equal(t, "linux-x64", *got.Platform)
	assert.Equal(t, 282, *got.Version.Minor)
	assert.Equal(t, "abc", *got.HashValue)
	require.Len(t, rec.paths, 1)
	assert.True(t, strings.HasSuffix(rec.paths[0], "/_apis/distributedtask/packages/agent/linux-x64/5.282.0"), rec.paths[0])
}

func TestUnitAgentPackages_GetPackageNotFoundIsAnError(t *testing.T) {
	c, _ := agentPackagesTestClient(t, http.StatusNotFound, `{"message":"A package with type agent, platform nope, version 1.0.0 was not found."}`)
	_, err := c.GetPackage(context.Background(), GetPackageArgs{
		PackageType: agentPackagesStr("agent"), Platform: agentPackagesStr("nope"), Version: agentPackagesStr("1.0.0"),
	})
	require.Error(t, err)
}

func TestUnitAgentPackages_GetPackageRequiresAllSegments(t *testing.T) {
	c, _ := agentPackagesTestClient(t, http.StatusOK, agentPackagesOne)
	for name, args := range map[string]GetPackageArgs{
		"no type":     {Platform: agentPackagesStr("p"), Version: agentPackagesStr("1.0.0")},
		"no platform": {PackageType: agentPackagesStr("agent"), Version: agentPackagesStr("1.0.0")},
		"no version":  {PackageType: agentPackagesStr("agent"), Platform: agentPackagesStr("p")},
		"empty":       {PackageType: agentPackagesStr(""), Platform: agentPackagesStr("p"), Version: agentPackagesStr("1.0.0")},
	} {
		_, err := c.GetPackage(context.Background(), args)
		assert.Error(t, err, name)
	}
}

func TestUnitAgentPackages_GetPackagesAllPlatforms(t *testing.T) {
	c, rec := agentPackagesTestClient(t, http.StatusOK, `{"count":2,"value":[`+agentPackagesOne+`,`+agentPackagesOne+`]}`)
	got, err := c.GetPackages(context.Background(), GetPackagesArgs{PackageType: agentPackagesStr("agent")})
	require.NoError(t, err)
	assert.Len(t, *got, 2)
	require.Len(t, rec.paths, 1)
	assert.True(t, strings.HasSuffix(rec.paths[0], "/_apis/distributedtask/packages/agent"), rec.paths[0])
	assert.Empty(t, rec.query[0])
}

func TestUnitAgentPackages_GetPackagesFiltersByPlatform(t *testing.T) {
	c, rec := agentPackagesTestClient(t, http.StatusOK, `{"count":1,"value":[`+agentPackagesOne+`]}`)
	got, err := c.GetPackages(context.Background(), GetPackagesArgs{PackageType: agentPackagesStr("agent"), Platform: agentPackagesStr("linux-x64")})
	require.NoError(t, err)
	assert.Len(t, *got, 1)
	require.Len(t, rec.query, 1)
	assert.Contains(t, rec.query[0], "platform=linux-x64")
}

func TestUnitAgentPackages_GetPackagesEmpty(t *testing.T) {
	c, _ := agentPackagesTestClient(t, http.StatusOK, `{"count":0,"value":[]}`)
	got, err := c.GetPackages(context.Background(), GetPackagesArgs{PackageType: agentPackagesStr("nonsense")})
	require.NoError(t, err)
	assert.Empty(t, *got)
}

func TestUnitAgentPackages_GetPackagesErrorsAndArgs(t *testing.T) {
	c, _ := agentPackagesTestClient(t, http.StatusInternalServerError, `{"message":"boom"}`)
	_, err := c.GetPackages(context.Background(), GetPackagesArgs{PackageType: agentPackagesStr("agent")})
	require.Error(t, err)
	_, err = c.GetPackages(context.Background(), GetPackagesArgs{})
	require.Error(t, err)
}
