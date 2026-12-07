package delegatedauthorization

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

type delegatedAuthRecorded struct {
	method, path, query, accept string
	body                        map[string]interface{}
}

func delegatedAuthTestClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (Client, *[]delegatedAuthRecorded) {
	t.Helper()
	recorded := []delegatedAuthRecorded{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]interface{}
		_ = json.Unmarshal(raw, &body)
		recorded = append(recorded, delegatedAuthRecorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept"), body})
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	connection := &azuredevops.Connection{BaseUrl: server.URL}
	return &ClientImpl{Client: *connection.GetClientByUrl(server.URL), BaseUrl: server.URL}, &recorded
}

func delegatedAuthString(value string) *string { return &value }

func TestGetRegistrations_DecodesTheListAndAnEmptyAnswer(t *testing.T) {
	body := `{"count":0,"value":[]}`
	client, recorded := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) })
	list, err := client.GetRegistrations(context.Background())
	if err != nil || list == nil || len(*list) != 0 {
		t.Fatalf("empty list: %v %v", list, err)
	}
	got := (*recorded)[0]
	if got.method != http.MethodGet || got.path != "/_apis/DelegatedAuth/Registration" || got.accept != "application/json;api-version=7.1" {
		t.Errorf("request %+v", got)
	}
	body = `{"count":1,"value":[{"registrationId":"` + uuid.NewString() + `","registrationName":"app","redirectUris":["https://example.com/cb"]}]}`
	list, err = client.GetRegistrations(context.Background())
	if err != nil || len(*list) != 1 || *(*list)[0].RegistrationName != "app" || (*(*list)[0].RedirectUris)[0] != "https://example.com/cb" {
		t.Errorf("one registration: %v %v", list, err)
	}
	body = ``
	if list, err = client.GetRegistrations(context.Background()); err != nil || len(*list) != 0 {
		t.Errorf("an empty body is an empty list: %v %v", list, err)
	}
	body = `{"count":1,"value":"nope"}`
	if _, err = client.GetRegistrations(context.Background()); err == nil {
		t.Error("a malformed list must be an error")
	}
}

func TestRegistrationCrud_SendsTheRegistrationAsJson(t *testing.T) {
	id := uuid.New()
	client, recorded := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"registrationId":"` + id.String() + `","registrationName":"answered"}`))
	})
	ctx := context.Background()
	registration := &Registration{RegistrationName: delegatedAuthString("app"), RegistrationId: &id}

	got, err := client.GetRegistration(ctx, GetRegistrationArgs{RegistrationId: &id})
	if err != nil || *got.RegistrationName != "answered" {
		t.Fatalf("get: %v %v", got, err)
	}
	if _, err = client.CreateRegistration(ctx, CreateRegistrationArgs{Registration: registration}); err != nil {
		t.Fatal(err)
	}
	if got, err = client.UpdateRegistration(ctx, UpdateRegistrationArgs{Registration: registration}); err != nil || *got.RegistrationId != id {
		t.Fatalf("update: %v %v", got, err)
	}
	if err = client.DeleteRegistration(ctx, DeleteRegistrationArgs{RegistrationId: &id}); err != nil {
		t.Fatal(err)
	}

	want := []struct{ method, path string }{
		{http.MethodGet, "/_apis/DelegatedAuth/Registration/" + id.String()},
		{http.MethodPost, "/_apis/DelegatedAuth/Registration"},
		{http.MethodPut, "/_apis/DelegatedAuth/Registration"},
		{http.MethodDelete, "/_apis/DelegatedAuth/Registration/" + id.String()},
	}
	if len(*recorded) != len(want) {
		t.Fatalf("requests %+v", *recorded)
	}
	for i, w := range want {
		if (*recorded)[i].method != w.method || (*recorded)[i].path != w.path {
			t.Errorf("request %d: %s %s, want %s %s", i, (*recorded)[i].method, (*recorded)[i].path, w.method, w.path)
		}
	}
	for _, i := range []int{1, 2} {
		if (*recorded)[i].body["registrationName"] != "app" {
			t.Errorf("request %d body %v", i, (*recorded)[i].body)
		}
	}
}

func TestRegistrationCalls_RejectMissingArguments(t *testing.T) {
	client, recorded := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) {})
	ctx := context.Background()
	if _, err := client.GetRegistration(ctx, GetRegistrationArgs{}); err == nil {
		t.Error("get without an id")
	}
	if _, err := client.CreateRegistration(ctx, CreateRegistrationArgs{}); err == nil {
		t.Error("create without a registration")
	}
	if _, err := client.UpdateRegistration(ctx, UpdateRegistrationArgs{}); err == nil {
		t.Error("update without a registration")
	}
	if _, err := client.UpdateRegistration(ctx, UpdateRegistrationArgs{Registration: &Registration{}}); err == nil {
		t.Error("update without a registration id")
	}
	if err := client.DeleteRegistration(ctx, DeleteRegistrationArgs{}); err == nil {
		t.Error("delete without an id")
	}
	if _, err := client.GetAuthorizations(ctx, GetAuthorizationsArgs{}); err == nil {
		t.Error("authorizations without a user")
	}
	if _, err := client.GetHostAuthorization(ctx, GetHostAuthorizationArgs{}); err == nil {
		t.Error("host authorization without a host")
	}
	if _, err := client.AuthorizeHost(ctx, AuthorizeHostArgs{HostId: &uuid.UUID{}}); err == nil {
		t.Error("authorize without a registration")
	}
	if _, err := client.AuthorizeHost(ctx, AuthorizeHostArgs{RegistrationId: &uuid.UUID{}}); err == nil {
		t.Error("authorize without a host")
	}
	if err := client.DeleteHostAuthorization(ctx, DeleteHostAuthorizationArgs{HostId: &uuid.UUID{}}); err == nil {
		t.Error("delete host authorization without a registration")
	}
	if err := client.DeleteHostAuthorization(ctx, DeleteHostAuthorizationArgs{RegistrationId: &uuid.UUID{}}); err == nil {
		t.Error("delete host authorization without a host")
	}
	if len(*recorded) != 0 {
		t.Errorf("a rejected call must not reach the service: %+v", *recorded)
	}
}

func TestGetRegistration_NotFoundIsAnError(t *testing.T) {
	client, _ := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Client registration not found"}`))
	})
	id := uuid.New()
	if _, err := client.GetRegistration(context.Background(), GetRegistrationArgs{RegistrationId: &id}); !azuredevops.IsNotFound(err) {
		t.Errorf("error %v", err)
	}
}

func TestGetAuthorizations_ReadsTheUsersAuthorizations(t *testing.T) {
	user := uuid.New()
	body := `{"count":1,"value":[{"authorization":{"isValid":true,"scopes":"vso.work"},"clientRegistration":{"registrationName":"app"}}]}`
	client, recorded := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) })
	list, err := client.GetAuthorizations(context.Background(), GetAuthorizationsArgs{UserId: &user})
	if err != nil || len(*list) != 1 || *(*list)[0].Authorization.Scopes != "vso.work" || *(*list)[0].ClientRegistration.RegistrationName != "app" {
		t.Fatalf("list: %v %v", list, err)
	}
	if got := (*recorded)[0]; got.method != http.MethodGet || got.path != "/_apis/DelegatedAuth/Authorizations/"+user.String() {
		t.Errorf("request %+v", got)
	}
	body = `{"count":0,"value":[]}`
	if list, err = client.GetAuthorizations(context.Background(), GetAuthorizationsArgs{UserId: &user}); err != nil || len(*list) != 0 {
		t.Errorf("empty: %v %v", list, err)
	}
}

func TestHostAuthorization_ReadAuthorizeAndDelete(t *testing.T) {
	registration, host := uuid.New(), uuid.New()
	client, recorded := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"hostId":"` + host.String() + `","registrationId":"` + registration.String() + `","isValid":true}`))
		case http.MethodPost:
			_, _ = w.Write([]byte(`{"hostAuthorizationId":"` + uuid.NewString() + `","registrationName":"app","hasError":false}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	ctx := context.Background()
	authorization, err := client.GetHostAuthorization(ctx, GetHostAuthorizationArgs{HostId: &host, RegistrationId: &registration})
	if err != nil || !*authorization.IsValid || *authorization.HostId != host {
		t.Fatalf("get: %v %v", authorization, err)
	}
	decision, err := client.AuthorizeHost(ctx, AuthorizeHostArgs{RegistrationId: &registration, HostId: &host})
	if err != nil || *decision.RegistrationName != "app" || *decision.HasError {
		t.Fatalf("authorize: %v %v", decision, err)
	}
	if err = client.DeleteHostAuthorization(ctx, DeleteHostAuthorizationArgs{RegistrationId: &registration, HostId: &host}); err != nil {
		t.Fatal(err)
	}
	for i, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		got := (*recorded)[i]
		if got.method != method || got.path != "/_apis/DelegatedAuth/HostAuthorization" || got.accept != "application/json;api-version=7.1-preview.1" {
			t.Errorf("request %d %+v", i, got)
		}
	}
	if (*recorded)[0].query != "hostId="+host.String()+"&registrationId="+registration.String() {
		t.Errorf("get query %q", (*recorded)[0].query)
	}
	if (*recorded)[1].query != "clientId="+registration.String()+"&hostId="+host.String() {
		t.Errorf("authorize query %q", (*recorded)[1].query)
	}
}

func TestGetHostAuthorization_NoRegistrationAndEmptyAnswer(t *testing.T) {
	host := uuid.New()
	client, recorded := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`null`)) })
	authorization, err := client.GetHostAuthorization(context.Background(), GetHostAuthorizationArgs{HostId: &host})
	if err != nil || authorization != nil {
		t.Errorf("null is no authorization: %v %v", authorization, err)
	}
	if (*recorded)[0].query != "hostId="+host.String() {
		t.Errorf("query %q", (*recorded)[0].query)
	}
}

func TestGetEntraAppInfo_UntypedAnswerAndNotFound(t *testing.T) {
	status := http.StatusOK
	client, recorded := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"Message":"No HTTP resource was found"}`))
			return
		}
		_, _ = w.Write([]byte(`{"appId":"a1"}`))
	})
	info, err := client.GetEntraAppInfo(context.Background())
	if err != nil || (*info)["appId"] != "a1" {
		t.Fatalf("info: %v %v", info, err)
	}
	if got := (*recorded)[0]; got.path != "/_apis/DelegatedAuth/EntraAppInfo" || got.accept != "application/json;api-version=7.2-preview.1" {
		t.Errorf("request %+v", got)
	}
	status = http.StatusNotFound
	if _, err = client.GetEntraAppInfo(context.Background()); !azuredevops.IsNotFound(err) {
		t.Errorf("a 404 is an error the caller can tell: %v", err)
	}
}

func TestDecodeFailures_AreErrors(t *testing.T) {
	client, _ := delegatedAuthTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[1,2]`)) })
	id := uuid.New()
	ctx := context.Background()
	if _, err := client.GetRegistration(ctx, GetRegistrationArgs{RegistrationId: &id}); err == nil {
		t.Error("registration")
	}
	if _, err := client.GetHostAuthorization(ctx, GetHostAuthorizationArgs{HostId: &id}); err == nil {
		t.Error("host authorization")
	}
	if _, err := client.AuthorizeHost(ctx, AuthorizeHostArgs{RegistrationId: &id, HostId: &id}); err == nil {
		t.Error("decision")
	}
	if _, err := client.GetEntraAppInfo(ctx); err == nil {
		t.Error("entra app info")
	}
}
