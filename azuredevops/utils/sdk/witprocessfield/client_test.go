//go:build all || witprocessfield

package witprocessfield

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testProcess   = "adcc42ab-9882-485e-a3ed-7678f01f66bc"
	locationsBody = `{"count":1,"value":[{"id":"7a0e7a1a-0b34-4ae0-9744-0aaffb7d0ed1","area":"processes","resourceName":"fields","routeTemplate":"_apis/work/{area}/{processId}/{resource}/{field}","resourceVersion":1,"minVersion":"2.1","maxVersion":"7.2","releasedVersion":"7.1"}]}`
	fieldsBody    = `{"count":3,"value":[
	  {"id":"System.Id","name":"Id","type":"integer","description":null,"isIdentity":false,"isLocked":false,"url":"u/System.Id"},
	  {"id":"System.Title","name":"Title","type":"string","description":"Stories affected and how","isIdentity":false,"isLocked":false,"url":"u/System.Title"},
	  {"name":"no reference name","type":"string"}
	]}`
)

// newTestClient serves the resource-location document plus a fixed fields
// body; seenQuery receives the Accept header (which carries the api-version) of the last fields request.
func newTestClient(t *testing.T, status int, body string, seenQuery *string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(locationsBody))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/processes/"+testProcess+"/fields"):
			if seenQuery != nil {
				*seenQuery = r.Header.Get("Accept")
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func processID() *uuid.UUID {
	id := uuid.MustParse(testProcess)
	return &id
}

func refName(s string) *string { return &s }

func TestListProcessFields_SendsPreviewVersion(t *testing.T) {
	var version string
	c := newTestClient(t, http.StatusOK, fieldsBody, &version)
	got, err := c.ListProcessFields(context.Background(), &ListProcessFieldsArgs{ProcessId: processID()})
	require.NoError(t, err)
	assert.Len(t, *got, 3)
	assert.Contains(t, version, "api-version=7.1-preview.1", "the route is preview-only")
}

func TestGetProcessField_MatchesReferenceNameCaseInsensitively(t *testing.T) {
	c := newTestClient(t, http.StatusOK, fieldsBody, nil)
	got, err := c.GetProcessField(context.Background(), &GetProcessFieldArgs{ProcessId: processID(), FieldRefName: refName("system.title")})
	require.NoError(t, err)
	assert.Equal(t, "Title", *got.Name)
	assert.Equal(t, "string", string(*got.Type))
}

func TestGetProcessField_NotFound(t *testing.T) {
	c := newTestClient(t, http.StatusOK, fieldsBody, nil)
	got, err := c.GetProcessField(context.Background(), &GetProcessFieldArgs{ProcessId: processID(), FieldRefName: refName("Custom.Missing")})
	assert.Nil(t, got)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrFieldNotFound)
}

func TestGetProcessField_ServerErrorIsReturned(t *testing.T) {
	c := newTestClient(t, http.StatusNotFound, `{"message":"VS402362: No process template"}`, nil)
	got, err := c.GetProcessField(context.Background(), &GetProcessFieldArgs{ProcessId: processID(), FieldRefName: refName("System.Title")})
	assert.Nil(t, got)
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrFieldNotFound, "an unknown process is not an unknown field")
}

func TestGetProcessField_RejectsMissingArguments(t *testing.T) {
	c := newTestClient(t, http.StatusOK, fieldsBody, nil)
	for name, args := range map[string]*GetProcessFieldArgs{
		"nil args":    nil,
		"no process":  {FieldRefName: refName("System.Title")},
		"no field":    {ProcessId: processID()},
		"empty field": {ProcessId: processID(), FieldRefName: refName("")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := c.GetProcessField(context.Background(), args)
			assert.Error(t, err)
		})
	}
}
