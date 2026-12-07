//go:build all || permissionsreport

package permissionsreport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const permissionsReportLocationsBody = `{"count":2,"value":[{"id":"4599291a-3810-4a31-ab22-5c4211cfaf05","area":"PermissionsReport","resourceName":"PermissionsReport","routeTemplate":"_apis/{area}/{id}","resourceVersion":1,"minVersion":"5.1","maxVersion":"7.2","releasedVersion":"7.1"}]}`

const permissionsReportJSON = `{"id":"11111111-2222-3333-4444-555555555555","reportName":"Permissions report for Fabrikam","reportStatus":"completedSuccessfully","reportStatusLastUpdatedTime":"2026-12-01T10:00:00Z","requestedTime":"2026-12-01T09:59:00Z","requestor":"Fabrikam Admin","error":""}`

func permissionsReportServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(permissionsReportLocationsBody))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func TestListPermissionsReports_DecodesEveryReportAndUsesTheListRoute(t *testing.T) {
	var gotPath, gotAccept string
	c := permissionsReportServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAccept = r.URL.Path, r.Header.Get("Accept")
		_, _ = w.Write([]byte(`{"count":1,"value":[` + permissionsReportJSON + `]}`))
	})

	reports, err := c.ListPermissionsReports(context.Background())
	require.NoError(t, err)
	require.Len(t, reports, 1)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", reports[0].ID.String())
	assert.Equal(t, "completedSuccessfully", *reports[0].ReportStatus)
	assert.Equal(t, "Fabrikam Admin", *reports[0].Requestor)
	assert.Equal(t, "2026-12-01T09:59:00Z", *reports[0].RequestedTime)
	assert.Equal(t, "/_apis/PermissionsReport", gotPath)
	assert.Contains(t, gotAccept, "api-version=7.1-preview.1")
}

func TestListPermissionsReports_EmptyListIsNotAnError(t *testing.T) {
	c := permissionsReportServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"count":0,"value":[]}`))
	})
	reports, err := c.ListPermissionsReports(context.Background())
	require.NoError(t, err)
	assert.Empty(t, reports)
}

func TestGetPermissionsReport_SendsTheIDInTheRoute(t *testing.T) {
	var gotPath string
	c := permissionsReportServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(permissionsReportJSON))
	})
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	report, err := c.GetPermissionsReport(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, "/_apis/PermissionsReport/"+id.String(), gotPath)
	assert.Equal(t, "Permissions report for Fabrikam", *report.ReportName)
}

func TestPermissionsReportClient_ErrorsAreReturned(t *testing.T) {
	c := permissionsReportServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no such report"}`))
	})
	_, err := c.GetPermissionsReport(context.Background(), uuid.New())
	require.Error(t, err)
	_, err = c.ListPermissionsReports(context.Background())
	require.Error(t, err)
}
