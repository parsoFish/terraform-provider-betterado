package tenantpolicy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// tenantPolicyTestClient serves handler on a vssps-shaped address
// (the legacy form maps to a vssps host, so the client is built by hand).
func tenantPolicyTestClient(t *testing.T, handler http.HandlerFunc) Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	connection := &azuredevops.Connection{BaseUrl: server.URL}
	return &ClientImpl{Client: *connection.GetClientByUrl(server.URL), BaseUrl: server.URL}
}

func tenantPolicyString(v string) *string { return &v }

func TestGetPolicy_NullIsNoPolicy(t *testing.T) {
	client := tenantPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_apis/TenantPolicy/Policies/Policy.Set" {
			_, _ = w.Write([]byte(`{"name":"Policy.Set","value":"true","effectiveValue":"true"}`))
			return
		}
		_, _ = w.Write([]byte(`null`))
	})
	policy, err := client.GetPolicy(context.Background(), GetPolicyArgs{PolicyName: tenantPolicyString("Policy.Set")})
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := policy.Value.Bool(); !ok || !value {
		t.Errorf("policy %+v", policy)
	}
	none, err := client.GetPolicy(context.Background(), GetPolicyArgs{PolicyName: tenantPolicyString("Policy.Unset")})
	if err != nil || none != nil {
		t.Errorf("a null body is no policy, got %+v %v", none, err)
	}
	if _, err := client.GetPolicy(context.Background(), GetPolicyArgs{}); err == nil {
		t.Error("a missing name must be rejected")
	}
}

func TestGetPolicyInformation_UnknownNameIsAServiceError(t *testing.T) {
	client := tenantPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_apis/TenantPolicy/PolicyInformation/Policy.Known" {
			_, _ = w.Write([]byte(`{"name":"Policy.Known","description":"d","moreInfoLink":"https://example.test"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"Tenant Policy does not exist."}`))
	})
	info, err := client.GetPolicyInformation(context.Background(), GetPolicyInformationArgs{PolicyName: tenantPolicyString("Policy.Known")})
	if err != nil || info.Description == nil || *info.Description != "d" {
		t.Fatalf("information %+v %v", info, err)
	}
	_, err = client.GetPolicyInformation(context.Background(), GetPolicyInformationArgs{PolicyName: tenantPolicyString("Policy.Nope")})
	if azuredevops.StatusCodeOf(err) != http.StatusBadRequest {
		t.Errorf("error %v", err)
	}
	if _, err := client.GetPolicyInformation(context.Background(), GetPolicyInformationArgs{}); err == nil {
		t.Error("a missing name must be rejected")
	}
}

func TestUpdatePolicy_PatchesTheNamedPolicy(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]map[string]interface{}
	client := tenantPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusNoContent)
	})
	yes := true
	if err := client.UpdatePolicy(context.Background(), UpdatePolicyArgs{PolicyName: tenantPolicyString("Policy.X"), Value: &yes}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/_apis/TenantPolicy/Policies/Policy.X" || gotBody["policy"]["value"] != true {
		t.Errorf("request %s %s %v", gotMethod, gotPath, gotBody)
	}
	if err := client.UpdatePolicy(context.Background(), UpdatePolicyArgs{PolicyName: tenantPolicyString("Policy.X")}); err == nil {
		t.Error("a missing value must be rejected")
	}
	if err := client.UpdatePolicy(context.Background(), UpdatePolicyArgs{Value: &yes}); err == nil {
		t.Error("a missing name must be rejected")
	}
}

func TestNewClient_BindsTheVsspsHost(t *testing.T) {
	impl, ok := NewClient(&azuredevops.Connection{BaseUrl: "https://dev.azure.com/contoso"}).(*ClientImpl)
	if !ok || impl.BaseUrl != "https://vssps.dev.azure.com/contoso" {
		t.Fatalf("client %+v", impl)
	}
}
