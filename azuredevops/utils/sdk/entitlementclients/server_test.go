//go:build all || entitlementclients

package entitlementclients

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// entitlementClientsLocation is one entry of the resource-location document the SDK asks for
// (OPTIONS /_apis) before it can build a URL.
type entitlementClientsLocation struct {
	id, area, resource, template, maxVersion string
	resourceVersion                          int
}

func (l entitlementClientsLocation) json() string {
	return fmt.Sprintf(`{"id":%q,"area":%q,"resourceName":%q,"routeTemplate":%q,"resourceVersion":%d,"minVersion":"1.0","maxVersion":%q,"releasedVersion":"0.0"}`,
		l.id, l.area, l.resource, l.template, l.resourceVersion, l.maxVersion)
}

// entitlementClientsRecorded is the last non-OPTIONS request the server saw.
type entitlementClientsRecorded struct {
	method, path, query, body, accept string
}

// newEntitlementClientsServer serves the given location entries and answers every other request
// with the given status and body, recording the last one. The location document is the same
// whatever the area, as the SDK only looks the location id up in it.
func newEntitlementClientsServer(t *testing.T, locations []entitlementClientsLocation, status int, reply string) (*httptest.Server, *entitlementClientsRecorded) {
	t.Helper()
	parts := make([]string, 0, len(locations))
	for _, l := range locations {
		parts = append(parts, l.json())
	}
	doc := fmt.Sprintf(`{"count":%d,"value":[%s]}`, len(locations), strings.Join(parts, ","))
	last := &entitlementClientsRecorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(doc))
			return
		}
		body, _ := io.ReadAll(r.Body)
		*last = entitlementClientsRecorded{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(body), accept: r.Header.Get("Accept")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return srv, last
}
