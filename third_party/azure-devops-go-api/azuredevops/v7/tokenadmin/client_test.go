package tokenadmin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

type tokenAdminRecordedRequest struct {
	Method string
	Path   string
	Query  string
	Body   []byte
}

// tokenAdminTestClient answers the location lookup (OPTIONS) with the two
// routes under test and every other request with status and body.
func tokenAdminTestClient(t *testing.T, status int, body string, got *tokenAdminRecordedRequest) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"count": 2, "value": []map[string]interface{}{
				{"id": "11e3d37f-fa7e-4721-ab2d-2d931bd944c4", "area": "TokenAdmin", "resourceName": "TokenGetPersonalAccessToken", "routeTemplate": "_apis/{area}/{resource}", "resourceVersion": 1, "minVersion": "5.0", "maxVersion": "7.2", "releasedVersion": "0.0"},
				{"id": "55687c95-c811-41e7-889f-25afb03eda19", "area": "TokenAdmin", "resourceName": "TokenRevokePersonalAccessToken", "routeTemplate": "_apis/{area}/{resource}", "resourceVersion": 1, "minVersion": "5.0", "maxVersion": "7.2", "releasedVersion": "0.0"},
			}})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*got = tokenAdminRecordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: raw}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	connection := &azuredevops.Connection{BaseUrl: server.URL}
	return &ClientImpl{Client: *connection.GetClientByUrl(server.URL)}
}

func TestGetPersonalAccessToken_PostsTheKeyAsAJsonStringWithIsPublic(t *testing.T) {
	var got tokenAdminRecordedRequest
	key := "7e6a1c2b-0000-4000-8000-000000000001"
	client := tokenAdminTestClient(t, http.StatusOK, `{"sessionToken":{"accessId":"7e6a1c2b-0000-4000-8000-000000000001","displayName":"ci","scope":"vso.code","isValid":true,"isPublic":false},"hasError":false}`, &got)
	result, err := client.GetPersonalAccessToken(context.Background(), GetPersonalAccessTokenArgs{AccessTokenKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodPost || got.Path != "/_apis/TokenAdmin/TokenGetPersonalAccessToken" || got.Query != "isPublic=false" {
		t.Errorf("request %s %s?%s", got.Method, got.Path, got.Query)
	}
	if string(got.Body) != `"7e6a1c2b-0000-4000-8000-000000000001"` {
		t.Errorf("the key is the whole body, got %s", got.Body)
	}
	token := result.SessionToken
	if token == nil || token.DisplayName == nil || *token.DisplayName != "ci" || token.IsValid == nil || !*token.IsValid {
		t.Errorf("result %+v", result)
	}

	public := true
	if _, err := client.GetPersonalAccessToken(context.Background(), GetPersonalAccessTokenArgs{AccessTokenKey: &key, IsPublic: &public}); err != nil {
		t.Fatal(err)
	}
	if got.Query != "isPublic=true" {
		t.Errorf("query %q", got.Query)
	}
}

func TestGetPersonalAccessToken_UnknownKeyIsAnAnswerWithHasError(t *testing.T) {
	var got tokenAdminRecordedRequest
	client := tokenAdminTestClient(t, http.StatusOK, `{"sessionToken":null,"sessionTokenError":"authorizationNotFound","sessionTokenErrorMessage":null,"hasError":true}`, &got)
	key := "7e6a1c2b-0000-4000-8000-000000000009"
	result, err := client.GetPersonalAccessToken(context.Background(), GetPersonalAccessTokenArgs{AccessTokenKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionToken != nil || result.HasError == nil || !*result.HasError || *result.SessionTokenError != "authorizationNotFound" {
		t.Errorf("result %+v", result)
	}
}

func TestGetPersonalAccessToken_Failures(t *testing.T) {
	var got tokenAdminRecordedRequest
	client := tokenAdminTestClient(t, http.StatusBadRequest, `{"message":"Parameter 'accessTokenKey' cannot be omitted"}`, &got)
	key := "k"
	_, err := client.GetPersonalAccessToken(context.Background(), GetPersonalAccessTokenArgs{AccessTokenKey: &key})
	if azuredevops.StatusCodeOf(err) != http.StatusBadRequest {
		t.Errorf("error %v", err)
	}
	blank := ""
	for _, args := range []GetPersonalAccessTokenArgs{{}, {AccessTokenKey: &blank}} {
		if _, err := client.GetPersonalAccessToken(context.Background(), args); err == nil {
			t.Error("a missing key must be rejected")
		}
	}
}

func TestRevokePersonalAccessToken_PostsTheKeyAsAJsonStringWithIsPublic(t *testing.T) {
	var got tokenAdminRecordedRequest
	client := tokenAdminTestClient(t, http.StatusNoContent, ``, &got)
	key := "7e6a1c2b-0000-4000-8000-000000000002"
	if err := client.RevokePersonalAccessToken(context.Background(), RevokePersonalAccessTokenArgs{AccessTokenKey: &key}); err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodPost || got.Path != "/_apis/TokenAdmin/TokenRevokePersonalAccessToken" || got.Query != "isPublic=false" {
		t.Errorf("request %s %s?%s", got.Method, got.Path, got.Query)
	}
	if string(got.Body) != `"7e6a1c2b-0000-4000-8000-000000000002"` {
		t.Errorf("body %s", got.Body)
	}
	if err := client.RevokePersonalAccessToken(context.Background(), RevokePersonalAccessTokenArgs{}); err == nil {
		t.Error("a missing key must be rejected")
	}
}

func TestRevokePersonalAccessToken_ReportedErrorAndServiceError(t *testing.T) {
	var got tokenAdminRecordedRequest
	client := tokenAdminTestClient(t, http.StatusOK, `{"sessionToken":null,"sessionTokenError":"authorizationNotFound","hasError":true}`, &got)
	key := "k"
	err := client.RevokePersonalAccessToken(context.Background(), RevokePersonalAccessTokenArgs{AccessTokenKey: &key})
	if err == nil || !strings.Contains(err.Error(), "authorizationNotFound") {
		t.Errorf("an answer with hasError is an error, got %v", err)
	}

	denied := tokenAdminTestClient(t, http.StatusForbidden, `{"message":"denied"}`, &got)
	if err := denied.RevokePersonalAccessToken(context.Background(), RevokePersonalAccessTokenArgs{AccessTokenKey: &key}); azuredevops.StatusCodeOf(err) != http.StatusForbidden {
		t.Errorf("error %v", err)
	}
}

func TestListRevocationRules(t *testing.T) {
	var got tokenAdminRecordedRequest
	status := http.StatusOK
	body := `{"count":0,"value":[]}`
	client := tokenAdminRevocationTestClient(t, &status, &body, &got)
	rules, err := client.ListRevocationRules(context.Background())
	if err != nil || rules == nil || len(*rules) != 0 {
		t.Fatalf("empty list: %v %v", rules, err)
	}
	if got.Method != http.MethodGet || got.Path != "/_apis/TokenRevocation/Rules" {
		t.Errorf("request %s %s", got.Method, got.Path)
	}

	body = `{"count":3,"value":[{"ruleId":"r-1","scopes":"vso.code","createdBefore":"2026-01-02T03:04:05Z"},{"id":42,"scopes":"vso.work"},{"scopes":null}]}`
	rules, err = client.ListRevocationRules(context.Background())
	if err != nil || len(*rules) != 3 {
		t.Fatalf("three rules: %v %v", rules, err)
	}
	if *(*rules)[0].RuleId != "r-1" || *(*rules)[0].Scopes != "vso.code" || (*rules)[0].CreatedBefore == nil {
		t.Errorf("first rule %+v", (*rules)[0])
	}
	if *(*rules)[1].Id != "42" {
		t.Errorf("a numeric id is kept as text: %+v", (*rules)[1])
	}

	body = `{"count":1,"value":[{"ruleId":[1]}]}`
	if _, err := client.ListRevocationRules(context.Background()); err == nil {
		t.Error("an id that is neither string nor number is an error")
	}
	status = http.StatusForbidden
	body = `{"message":"denied"}`
	if _, err := client.ListRevocationRules(context.Background()); azuredevops.StatusCodeOf(err) != http.StatusForbidden {
		t.Errorf("error %v", err)
	}
}

func TestDeleteRevocationRule(t *testing.T) {
	var got tokenAdminRecordedRequest
	status := http.StatusNoContent
	body := ``
	client := tokenAdminRevocationTestClient(t, &status, &body, &got)
	rule := "r-1"
	if err := client.DeleteRevocationRule(context.Background(), DeleteRevocationRuleArgs{RuleId: &rule}); err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodDelete || got.Path != "/_apis/TokenRevocation/Rules/r-1" {
		t.Errorf("request %s %s", got.Method, got.Path)
	}
	blank := ""
	for _, args := range []DeleteRevocationRuleArgs{{}, {RuleId: &blank}} {
		if err := client.DeleteRevocationRule(context.Background(), args); err == nil {
			t.Error("a missing rule id must be rejected")
		}
	}
	status = http.StatusNotFound
	body = `{"message":"no such rule"}`
	if err := client.DeleteRevocationRule(context.Background(), DeleteRevocationRuleArgs{RuleId: &rule}); !azuredevops.IsNotFound(err) {
		t.Errorf("error %v", err)
	}
}

// tokenAdminRevocationTestClient answers the location lookup with the
// TokenRevocation/Rules route and every other request with *status and *body.
func tokenAdminRevocationTestClient(t *testing.T, status *int, body *string, got *tokenAdminRecordedRequest) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"count": 1, "value": []map[string]interface{}{
				{"id": "03923358-d412-40ba-a63f-36a1836c7706", "area": "TokenRevocation", "resourceName": "Rules", "routeTemplate": "_apis/{area}/{resource}/{ruleId}", "resourceVersion": 1, "minVersion": "3.1", "maxVersion": "7.2", "releasedVersion": "0.0"},
			}})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*got = tokenAdminRecordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: raw}
		w.WriteHeader(*status)
		_, _ = w.Write([]byte(*body))
	}))
	t.Cleanup(server.Close)
	connection := &azuredevops.Connection{BaseUrl: server.URL}
	return &ClientImpl{Client: *connection.GetClientByUrl(server.URL)}
}
