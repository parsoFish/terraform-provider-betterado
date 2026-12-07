package organizationpolicy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

func organizationPolicyTestClient(t *testing.T, handler http.HandlerFunc) Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient(&azuredevops.Connection{BaseUrl: server.URL + "/"})
}

func organizationPolicyString(v string) *string { return &v }

func TestGetPolicy_SendsDefaultValueAndDecodesStringValues(t *testing.T) {
	var gotPath, gotQuery, gotAccept string
	client := organizationPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotAccept = r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept")
		_, _ = w.Write([]byte(`{"name":"Policy.DisallowOAuthAuthentication","value":"True","effectiveValue":"True","parentPolicy":{"name":"Policy.DisallowOAuthAuthentication","value":"false","effectiveValue":"false","isValueUndefined":true}}`))
	})
	policy, err := client.GetPolicy(context.Background(), GetPolicyArgs{PolicyName: organizationPolicyString("Policy.DisallowOAuthAuthentication")})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/_apis/OrganizationPolicy/Policies/Policy.DisallowOAuthAuthentication" || gotQuery != "defaultValue=false" {
		t.Errorf("request %s?%s", gotPath, gotQuery)
	}
	if gotAccept != "application/json;api-version=7.1-preview.1" {
		t.Errorf("accept %q", gotAccept)
	}
	if v, ok := policy.Value.Bool(); !ok || !v {
		t.Errorf("value %v", policy.Value)
	}
	if v, ok := policy.ParentPolicy.EffectiveValue.Bool(); !ok || v {
		t.Errorf("parent effective value %v", policy.ParentPolicy.EffectiveValue)
	}
	if policy.ParentPolicy.IsValueUndefined == nil || !*policy.ParentPolicy.IsValueUndefined {
		t.Error("parent policy is flagged undefined")
	}
}

func TestGetPolicy_DefaultValueTrue(t *testing.T) {
	var gotQuery string
	client := organizationPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"name":"Policy.X","value":true}`))
	})
	yes := true
	policy, err := client.GetPolicy(context.Background(), GetPolicyArgs{PolicyName: organizationPolicyString("Policy.X"), DefaultValue: &yes})
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != "defaultValue=true" {
		t.Errorf("query %q", gotQuery)
	}
	if v, ok := policy.Value.Bool(); !ok || !v {
		t.Errorf("a boolean value must decode, got %v", policy.Value)
	}
}

func TestGetPolicy_Failures(t *testing.T) {
	client := organizationPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_apis/OrganizationPolicy/Policies/Policy.Null":
			_, _ = w.Write([]byte(`null`))
		case "/_apis/OrganizationPolicy/Policies/Policy.Bad":
			_, _ = w.Write([]byte(`{"value":[1]}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"no"}`))
		}
	})
	for _, name := range []string{"Policy.Null", "Policy.Bad", "Policy.Denied"} {
		if _, err := client.GetPolicy(context.Background(), GetPolicyArgs{PolicyName: organizationPolicyString(name)}); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := client.GetPolicy(context.Background(), GetPolicyArgs{}); err == nil {
		t.Error("a missing name must be rejected")
	}
	if _, err := client.GetPolicy(context.Background(), GetPolicyArgs{PolicyName: organizationPolicyString(" ")}); err == nil {
		t.Error("a blank name must be rejected")
	}
}

func TestGetPolicyInformation(t *testing.T) {
	client := organizationPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_apis/OrganizationPolicy/PolicyInformation/Policy.Known" {
			_, _ = w.Write([]byte(`{"name":"Policy.Known","description":"Third-party application access","moreInfoLink":"https://example.test/doc"}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"Policy.Unknown"}`))
	})
	info, err := client.GetPolicyInformation(context.Background(), GetPolicyInformationArgs{PolicyName: organizationPolicyString("Policy.Known")})
	if err != nil {
		t.Fatal(err)
	}
	if info.Description == nil || *info.Description != "Third-party application access" || *info.MoreInfoLink != "https://example.test/doc" {
		t.Errorf("information %+v", info)
	}
	unknown, err := client.GetPolicyInformation(context.Background(), GetPolicyInformationArgs{PolicyName: organizationPolicyString("Policy.Unknown")})
	if err != nil || unknown.Description != nil || unknown.MoreInfoLink != nil {
		t.Errorf("an unknown policy has no description: %+v %v", unknown, err)
	}
	if _, err := client.GetPolicyInformation(context.Background(), GetPolicyInformationArgs{}); err == nil {
		t.Error("a missing name must be rejected")
	}
}

func TestUpdatePolicy_PatchesTheNamedPolicy(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]map[string]interface{}
	client := organizationPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusNoContent)
	})
	no := false
	if err := client.UpdatePolicy(context.Background(), UpdatePolicyArgs{PolicyName: organizationPolicyString("Policy.X"), Value: &no}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/_apis/OrganizationPolicy/Policies/Policy.X" {
		t.Errorf("request %s %s", gotMethod, gotPath)
	}
	if gotBody["policy"]["name"] != "Policy.X" || gotBody["policy"]["value"] != false {
		t.Errorf("body %v", gotBody)
	}
	if err := client.UpdatePolicy(context.Background(), UpdatePolicyArgs{PolicyName: organizationPolicyString("Policy.X")}); err == nil {
		t.Error("a missing value must be rejected")
	}
	if err := client.UpdatePolicy(context.Background(), UpdatePolicyArgs{Value: &no}); err == nil {
		t.Error("a missing name must be rejected")
	}
}

func TestUpdatePolicy_ServiceErrorIsReturned(t *testing.T) {
	client := organizationPolicyTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad"}`))
	})
	yes := true
	err := client.UpdatePolicy(context.Background(), UpdatePolicyArgs{PolicyName: organizationPolicyString("Policy.X"), Value: &yes})
	if azuredevops.StatusCodeOf(err) != http.StatusBadRequest {
		t.Errorf("error %v", err)
	}
}

func TestPolicyValue_RoundTrip(t *testing.T) {
	cases := map[string]string{`"True"`: `true`, `"false"`: `false`, `true`: `true`, `"text"`: `"text"`, `3`: `"3"`}
	for in, want := range cases {
		var v PolicyValue
		if err := json.Unmarshal([]byte(in), &v); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		out, err := json.Marshal(v)
		if err != nil || string(out) != want {
			t.Errorf("%s -> %s (%v), want %s", in, out, err, want)
		}
	}
	var v PolicyValue
	if err := json.Unmarshal([]byte(`null`), &v); err != nil || v != "" {
		t.Errorf("null: %q %v", v, err)
	}
	if err := json.Unmarshal([]byte(`[1]`), &v); err == nil {
		t.Error("an array is not a policy value")
	}
	if _, ok := PolicyValue("maybe").Bool(); ok {
		t.Error("maybe is not a boolean")
	}
}
