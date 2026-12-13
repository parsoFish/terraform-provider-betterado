package oauthwhitelist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

func oauthWhitelistTestClient(t *testing.T, handler http.HandlerFunc) Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	connection := &azuredevops.Connection{BaseUrl: server.URL}
	return &ClientImpl{Client: *connection.GetClientByUrl(server.URL), BaseUrl: server.URL}
}

func TestListEntries(t *testing.T) {
	var gotPath, gotAccept string
	body := `{"count":0,"value":[]}`
	client := oauthWhitelistTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAccept = r.URL.Path, r.Header.Get("Accept")
		_, _ = w.Write([]byte(body))
	})
	entries, err := client.ListEntries(context.Background())
	if err != nil || entries == nil || len(*entries) != 0 {
		t.Fatalf("empty list: %v %v", entries, err)
	}
	if gotPath != "/_apis/OAuthWhitelist/OAuthWhitelistEntries" || gotAccept != "application/json;api-version=7.1-preview.1" {
		t.Errorf("request %s %s", gotPath, gotAccept)
	}
	body = `{"count":2,"value":[{"registrationId":"a"},{"registrationId":"b","note":1}]}`
	entries, err = client.ListEntries(context.Background())
	if err != nil || len(*entries) != 2 || (*entries)[1]["note"] != float64(1) {
		t.Errorf("two entries: %v %v", entries, err)
	}
	body = ``
	entries, err = client.ListEntries(context.Background())
	if err != nil || len(*entries) != 0 {
		t.Errorf("an empty body is an empty list: %v %v", entries, err)
	}
	body = `{"count":1,"value":"nope"}`
	if _, err := client.ListEntries(context.Background()); err == nil {
		t.Error("a malformed list must be an error")
	}
}
