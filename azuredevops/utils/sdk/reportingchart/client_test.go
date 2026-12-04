//go:build all || reportingchart

package reportingchart

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	reportingChartProject = "11111111-1111-1111-1111-111111111111"
	reportingChartID      = "22222222-2222-2222-2222-222222222222"

	reportingChartLocations = `{"count":1,"value":[
	  {"id":"50fbd84e-398e-41da-8688-9a3a7b0e602b","area":"Reporting","resourceName":"ChartConfiguration","routeTemplate":"{project}/_apis/{area}/{resource}/{id}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}
	]}`

	// The service wraps the stored chart and names its identifier chartId.
	reportingChartBody = `{"chartConfiguration":{"chartId":"` + reportingChartID + `","scope":"WorkItemTracking.Queries","groupKey":"g","title":"t","userColors":null,"chartType":"pieChart","transformOptions":{"transformId":"tid","filter":"g","historyRange":"","groupBy":"System.State","series":"","orderBy":{"direction":"ascending","propertyName":"System.State"},"measure":{"propertyName":"","aggregation":"count"}}},"uri":"https://example.invalid/x"}`
)

type reportingChartRequest struct {
	method, path, accept, query string
	body                        string
}

// reportingChartServer serves the location document and answers every chart
// request with status and body; it records the last chart request.
func reportingChartServer(t *testing.T, status int, body string, last *reportingChartRequest) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(reportingChartLocations))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*last = reportingChartRequest{method: r.Method, path: r.URL.Path, accept: r.Header.Get("Accept"), query: r.URL.RawQuery, body: string(raw)}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func reportingChartArgs() GetArgs {
	project, id := reportingChartProject, uuid.MustParse(reportingChartID)
	return GetArgs{Project: &project, ID: &id}
}

func reportingChartWrite(withID bool) WriteArgs {
	project, scope, key, title, kind := reportingChartProject, "WorkItemTracking.Queries", "g", "t", "pieChart"
	chart := &ChartConfiguration{Scope: &scope, GroupKey: &key, Title: &title, ChartType: &kind}
	if withID {
		id := uuid.MustParse(reportingChartID)
		chart.ID = &id
	}
	return WriteArgs{Project: &project, Chart: chart}
}

func TestReportingChart_GetUnwrapsTheStoredChart(t *testing.T) {
	var last reportingChartRequest
	c := reportingChartServer(t, http.StatusOK, reportingChartBody, &last)
	chart, err := c.GetChartConfiguration(context.Background(), reportingChartArgs())
	require.NoError(t, err)

	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/"+reportingChartProject+"/_apis/Reporting/ChartConfiguration/"+reportingChartID, last.path)
	assert.Contains(t, last.accept, "api-version=7.1-preview.1")
	assert.Equal(t, reportingChartID, chart.ID.String())
	assert.Equal(t, "pieChart", *chart.ChartType)
	assert.Equal(t, "tid", *chart.TransformOptions.TransformID)
	assert.Equal(t, "System.State", *chart.TransformOptions.OrderBy.PropertyName)
	assert.Equal(t, "count", *chart.TransformOptions.Measure.Aggregation)
}

func TestReportingChart_CreatePostsWithoutAnIDAndReturnsTheStoredChart(t *testing.T) {
	var last reportingChartRequest
	c := reportingChartServer(t, http.StatusOK, reportingChartBody, &last)
	chart, err := c.CreateChartConfiguration(context.Background(), reportingChartWrite(false))
	require.NoError(t, err)

	assert.Equal(t, http.MethodPost, last.method)
	assert.Equal(t, "/"+reportingChartProject+"/_apis/Reporting/ChartConfiguration", last.path)
	assert.JSONEq(t, `{"scope":"WorkItemTracking.Queries","groupKey":"g","title":"t","chartType":"pieChart"}`, last.body)
	assert.Equal(t, reportingChartID, chart.ID.String())
}

func TestReportingChart_UpdatePutsToTheChartRoute(t *testing.T) {
	var last reportingChartRequest
	c := reportingChartServer(t, http.StatusOK, reportingChartBody, &last)
	_, err := c.UpdateChartConfiguration(context.Background(), reportingChartWrite(true))
	require.NoError(t, err)

	assert.Equal(t, http.MethodPut, last.method)
	assert.Equal(t, "/"+reportingChartProject+"/_apis/Reporting/ChartConfiguration/"+reportingChartID, last.path)
	assert.Contains(t, last.body, `"chartId":"`+reportingChartID+`"`)
}

func TestReportingChart_DeleteSendsDelete(t *testing.T) {
	var last reportingChartRequest
	c := reportingChartServer(t, http.StatusOK, `{}`, &last)
	require.NoError(t, c.DeleteChartConfiguration(context.Background(), reportingChartArgs()))
	assert.Equal(t, http.MethodDelete, last.method)
	assert.Equal(t, "/"+reportingChartProject+"/_apis/Reporting/ChartConfiguration/"+reportingChartID, last.path)
}

func TestReportingChart_AnAnswerWithoutAChartIsErrChartNotFound(t *testing.T) {
	var last reportingChartRequest
	c := reportingChartServer(t, http.StatusOK, `null`, &last)
	_, err := c.GetChartConfiguration(context.Background(), reportingChartArgs())
	require.ErrorIs(t, err, ErrChartNotFound)
}

func TestReportingChart_ServiceErrorsAreReturned(t *testing.T) {
	var last reportingChartRequest
	c := reportingChartServer(t, http.StatusNotFound, `{"message":"TF401204: The selected chart does not exist"}`, &last)
	_, err := c.GetChartConfiguration(context.Background(), reportingChartArgs())
	require.Error(t, err)
	var wrapped azuredevops.WrappedError
	require.ErrorAs(t, err, &wrapped)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
}

func TestReportingChart_ArgumentsAreValidatedBeforeAnyRequest(t *testing.T) {
	var last reportingChartRequest
	c := reportingChartServer(t, http.StatusOK, reportingChartBody, &last)
	ctx := context.Background()

	_, err := c.GetChartConfiguration(ctx, GetArgs{})
	require.Error(t, err)
	_, err = c.CreateChartConfiguration(ctx, WriteArgs{})
	require.Error(t, err)
	_, err = c.UpdateChartConfiguration(ctx, reportingChartWrite(false))
	require.Error(t, err, "an update needs the chart ID")
	require.Error(t, c.DeleteChartConfiguration(ctx, GetArgs{}))
	assert.Empty(t, last.method, "nothing was sent")
}
