package oauthwhitelist

import (
	"context"
	"encoding/json"
	"io"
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

func TestCreateAndDeleteEntry_SendTheEntryAsJson(t *testing.T) {
	var methods []string
	var bodies []map[string]interface{}
	client := oauthWhitelistTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		raw, _ := io.ReadAll(r.Body)
		var entry map[string]interface{}
		_ = json.Unmarshal(raw, &entry)
		bodies = append(bodies, entry)
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"registrationId":"r1","id":"e1"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	entry := Entry{"registrationId": "r1"}
	created, err := client.CreateEntry(context.Background(), CreateEntryArgs{Entry: &entry})
	if err != nil || (*created)["id"] != "e1" {
		t.Fatalf("created %v %v", created, err)
	}
	if err := client.DeleteEntry(context.Background(), DeleteEntryArgs{Entry: &entry}); err != nil {
		t.Fatal(err)
	}
	if len(methods) != 2 || methods[0] != http.MethodPost || methods[1] != http.MethodDelete {
		t.Errorf("methods %v", methods)
	}
	for _, body := range bodies {
		if body["registrationId"] != "r1" {
			t.Errorf("body %v", body)
		}
	}
	if _, err := client.CreateEntry(context.Background(), CreateEntryArgs{}); err == nil {
		t.Error("a missing entry must be rejected")
	}
	if err := client.DeleteEntry(context.Background(), DeleteEntryArgs{}); err == nil {
		t.Error("a missing entry must be rejected")
	}
}

func TestCreateEntry_EmptyAnswerAndServiceError(t *testing.T) {
	status := http.StatusNoContent
	client := oauthWhitelistTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusNoContent {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"refused"}`))
			return
		}
		w.WriteHeader(status)
	})
	entry := Entry{"registrationId": "r1"}
	created, err := client.CreateEntry(context.Background(), CreateEntryArgs{Entry: &entry})
	if err != nil || created != nil {
		t.Errorf("an empty answer is no entry: %v %v", created, err)
	}
	status = http.StatusForbidden
	if _, err := client.CreateEntry(context.Background(), CreateEntryArgs{Entry: &entry}); azuredevops.StatusCodeOf(err) != http.StatusForbidden {
		t.Errorf("error %v", err)
	}
}
