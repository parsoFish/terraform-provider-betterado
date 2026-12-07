package azuredevops

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVsspsBaseUrl(t *testing.T) {
	cases := map[string]string{
		"https://dev.azure.com/contoso":          "https://vssps.dev.azure.com/contoso",
		"https://dev.azure.com/Contoso/":         "https://vssps.dev.azure.com/contoso",
		"https://contoso.visualstudio.com":       "https://contoso.vssps.visualstudio.com",
		"https://tfs.fabrikam.example/tfs/Coll/": "https://tfs.fabrikam.example/tfs/Coll",
		"https://a.b.visualstudio.com":           "https://a.b.visualstudio.com",
		"https://vssps.dev.azure.com/adventure":  "https://vssps.dev.azure.com/adventure",
		"":                                       "",
	}
	for in, want := range cases {
		if got := VsspsBaseUrl(in); got != want {
			t.Errorf("VsspsBaseUrl(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConnection_GetVsspsClient(t *testing.T) {
	conn := &Connection{BaseUrl: "https://dev.azure.com/contoso"}
	client, base := conn.GetVsspsClient()
	if client == nil || base != "https://vssps.dev.azure.com/contoso" || client.baseUrl != base {
		t.Fatalf("unexpected client %v base %q", client, base)
	}
}

func TestClient_SendJson(t *testing.T) {
	var gotMethod, gotAccept, gotType, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotAccept = r.Header.Get("Accept")
		gotType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte("\xef\xbb\xbf {\"ok\":true} \n"))
	}))
	defer server.Close()

	client := NewClient(&Connection{}, server.URL)
	raw, err := client.SendJson(context.Background(), http.MethodPost, server.URL+"/x", "7.1-preview.1", map[string]string{"a": "b"})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"ok":true}` {
		t.Errorf("body = %q", raw)
	}
	if gotMethod != http.MethodPost || gotBody != `{"a":"b"}` {
		t.Errorf("method %q body %q", gotMethod, gotBody)
	}
	if gotAccept != "application/json;api-version=7.1-preview.1" {
		t.Errorf("accept = %q", gotAccept)
	}
	if gotType != "application/json;charset=utf-8" {
		t.Errorf("content type = %q", gotType)
	}

	if _, err := client.SendJson(context.Background(), http.MethodGet, server.URL+"/x", "7.1", nil); err != nil {
		t.Fatal(err)
	}
	if gotType != "" || gotBody != "" {
		t.Errorf("a nil body must send no content type and no body, got %q %q", gotType, gotBody)
	}
	if _, err := client.SendJson(context.Background(), http.MethodPost, server.URL+"/x", "7.1", func() {}); err == nil {
		t.Error("an unencodable body must be an error")
	}
}

func TestClient_SendJson_ServiceError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"gone"}`))
	}))
	defer server.Close()

	client := NewClient(&Connection{}, server.URL)
	_, err := client.SendJson(context.Background(), http.MethodGet, server.URL+"/x", "7.1", nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !IsNotFound(err) || StatusCodeOf(err) != http.StatusNotFound {
		t.Errorf("status of %v = %d", err, StatusCodeOf(err))
	}
	if IsNotFound(nil) || StatusCodeOf(io.EOF) != 0 {
		t.Error("a non-service error carries no status")
	}
}

func TestClient_SendRaw_KeepsBinaryBodyUntouched(t *testing.T) {
	image := []byte{0x00, 0x20, 0x89, 'P', 'N', 'G', 0x0a, 0x20}
	var gotType, gotAccept string
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotType, gotAccept = r.Header.Get("Content-Type"), r.Header.Get("Accept")
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write(image)
	}))
	defer server.Close()

	client := NewClient(&Connection{}, server.URL)
	raw, err := client.SendRaw(context.Background(), http.MethodPut, server.URL+"/x", "7.1-preview.1", bytes.NewReader(image), "image/png", "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, image) || !bytes.Equal(gotBody, image) {
		t.Errorf("response %v request %v", raw, gotBody)
	}
	if gotType != "image/png;charset=utf-8" || gotAccept != "image/png;api-version=7.1-preview.1" {
		t.Errorf("headers %q %q", gotType, gotAccept)
	}
}
