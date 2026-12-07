//go:build all || buildrunextras

package buildrunextras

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

const buildRunExtrasLocations = `{"count":3,"value":[
 {"id":"9f094d42-b41c-4920-95aa-597581a79821","area":"Build","resourceName":"Details","routeTemplate":"{project}/_apis/build/Builds/{buildId}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"dd8b4d2a-9097-4aea-8ed7-9cc8246e6fbc","area":"build","resourceName":"pipelineAnalyzer","routeTemplate":"{project}/_apis/{area}/{resource}/{buildId}","resourceVersion":1,"minVersion":"7.2","maxVersion":"7.2","releasedVersion":"0.0"},
 {"id":"f9d48c63-a193-4595-9b17-e4158558b2e4","area":"build","resourceName":"pipelineAnalyzer","routeTemplate":"{project}/_apis/{area}/{resource}/analysisresult/{buildId}","resourceVersion":1,"minVersion":"7.2","maxVersion":"7.2","releasedVersion":"0.0"}
]}`

type buildRunExtrasServer struct {
	mu     sync.Mutex
	gets   []string
	status map[string]int
}

// buildRunExtrasNewClient serves the resource-location document and fixed bodies and returns a
// Client talking to it together with the recorder.
func buildRunExtrasNewClient(t *testing.T, status map[string]int) (Client, *buildRunExtrasServer) {
	t.Helper()
	rec := &buildRunExtrasServer{status: status}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(buildRunExtrasLocations))
			return
		}
		rec.mu.Lock()
		rec.gets = append(rec.gets, r.URL.Path+" "+r.Header.Get("Accept"))
		rec.mu.Unlock()
		if code, ok := rec.status[r.URL.Path]; ok {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"message":"The feature is disabled."}`))
			return
		}
		switch {
		case strings.Contains(r.URL.Path, "/Details"):
			_, _ = w.Write([]byte(`{"count":2,"value":[{"nodeId":1,"type":"CustomSummaryInformation","fields":{}},{"nodeId":2,"parentId":1,"type":"CustomSummaryInformation","fields":{"SectionName":"x"}}]}`))
		case strings.Contains(r.URL.Path, "analysisresult"):
			_, _ = w.Write([]byte(`{"result":true}`))
		case strings.Contains(r.URL.Path, "pipelineAnalyzer"):
			_, _ = w.Write([]byte(`{"analysis":1}`))
		default:
			http.Error(w, "unexpected "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), rec
}

func buildRunExtrasStr(s string) *string { return &s }

func buildRunExtrasInt(i int) *int { return &i }

func TestBuildRunExtras_GetInformationNodes(t *testing.T) {
	c, rec := buildRunExtrasNewClient(t, nil)
	nodes, err := c.GetInformationNodes(context.Background(), GetInformationNodesArgs{Project: buildRunExtrasStr("proj"), BuildID: buildRunExtrasInt(129)})
	require.NoError(t, err)
	require.Len(t, *nodes, 2)
	assert.Equal(t, 2, *(*nodes)[1].NodeId)
	assert.Equal(t, 1, *(*nodes)[1].ParentId)
	assert.Equal(t, "x", (*(*nodes)[1].Fields)["SectionName"])
	assert.Equal(t, []string{"/proj/_apis/build/Builds/129/Details application/json;api-version=7.1"}, rec.gets)
}

func TestBuildRunExtras_PipelineAnalysisReturnsBodiesAndUsesPreviewVersion(t *testing.T) {
	c, rec := buildRunExtrasNewClient(t, nil)
	args := GetPipelineAnalysisArgs{Project: buildRunExtrasStr("proj"), BuildID: buildRunExtrasInt(7)}
	body, err := c.GetPipelineAnalysis(context.Background(), args)
	require.NoError(t, err)
	assert.JSONEq(t, `{"analysis":1}`, body)
	result, err := c.GetPipelineAnalysisResult(context.Background(), args)
	require.NoError(t, err)
	assert.JSONEq(t, `{"result":true}`, result)
	assert.Equal(t, []string{
		"/proj/_apis/build/pipelineAnalyzer/7 application/json;api-version=7.2-preview.1",
		"/proj/_apis/build/pipelineAnalyzer/analysisresult/7 application/json;api-version=7.2-preview.1",
	}, rec.gets)
}

func TestBuildRunExtras_ServiceErrorsAreReturned(t *testing.T) {
	c, _ := buildRunExtrasNewClient(t, map[string]int{"/proj/_apis/build/pipelineAnalyzer/7": http.StatusNotFound})
	_, err := c.GetPipelineAnalysis(context.Background(), GetPipelineAnalysisArgs{Project: buildRunExtrasStr("proj"), BuildID: buildRunExtrasInt(7)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "feature is disabled")
}

func TestBuildRunExtras_RejectsMissingArguments(t *testing.T) {
	c, rec := buildRunExtrasNewClient(t, nil)
	ctx := context.Background()
	_, err := c.GetInformationNodes(ctx, GetInformationNodesArgs{BuildID: buildRunExtrasInt(1)})
	require.Error(t, err)
	_, err = c.GetInformationNodes(ctx, GetInformationNodesArgs{Project: buildRunExtrasStr("p")})
	require.Error(t, err)
	_, err = c.GetPipelineAnalysis(ctx, GetPipelineAnalysisArgs{Project: buildRunExtrasStr(""), BuildID: buildRunExtrasInt(1)})
	require.Error(t, err)
	_, err = c.GetPipelineAnalysisResult(ctx, GetPipelineAnalysisArgs{Project: buildRunExtrasStr("p")})
	require.Error(t, err)
	assert.Empty(t, rec.gets)
}
