//go:build (all || resource_securityrole_assignment) && !exclude_resource_securityrole_assignment

package acceptancetests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const sraSecureFileAPIVersion = "7.1-preview.1"

// sraSecureFileRequest sends an authenticated request to the secure-files route
// of the fixture project. Secure files have no Terraform resource, so the
// fixture is created and removed straight through the REST API.
func sraSecureFileRequest(method, projectID, suffix string, query url.Values, body []byte) ([]byte, int, error) {
	org := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	query.Set("api-version", sraSecureFileAPIVersion)
	u := fmt.Sprintf("%s/%s/_apis/distributedtask/securefiles%s?%s", org, projectID, suffix, query.Encode())
	req, err := http.NewRequest(method, u, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	httpClient := &http.Client{Timeout: time.Minute}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return out, resp.StatusCode, err
}

// sraCreateSecureFile uploads a throwaway secure file into the fixture project
// and removes it when the test ends.
func sraCreateSecureFile(t *testing.T, projectID string) string {
	t.Helper()
	name := testutils.GenerateResourceName()
	out, status, err := sraSecureFileRequest(http.MethodPost, projectID, "", url.Values{"name": {name}}, []byte("securityrole assignment acceptance fixture"))
	if err != nil {
		t.Fatalf("uploading secure file: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("uploading secure file: HTTP %d", status)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &created); err != nil || created.ID == "" {
		t.Fatalf("uploading secure file: no id in the response (%v)", err)
	}
	t.Cleanup(func() {
		if _, status, err := sraSecureFileRequest(http.MethodDelete, projectID, "/"+created.ID, url.Values{}, nil); err != nil || status >= 300 {
			t.Logf("removing secure file %s: status %d err %v", name, status, err)
		}
	})
	return created.ID
}

// TestAccSecurityRoleAssignmentResource_secureFileRole assigns a throwaway group
// a role on a secure file uploaded by the test.
func TestAccSecurityRoleAssignmentResource_secureFileRole(t *testing.T) {
	testutils.PreCheck(t, nil)
	clients, err := sraDirectClient()
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	projectID := resolveSecurityRoleFixtureProject(t, clients)
	fileID := sraCreateSecureFile(t, projectID)

	runSraScopeTest(t, sraScopeCase{
		scope:          "distributedtask.securefile",
		resourceIDExpr: fmt.Sprintf("%q", projectID+"$"+fileID),
		roleA:          "Reader",
		roleB:          "User",
	}, false)
}
