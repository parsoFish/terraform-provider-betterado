//go:build (all || resource_check_securefile) && !exclude_resource_check_securefile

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

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const checkSecureFileAPIVersion = "7.1-preview.1"

// checkSecureFileRequest sends an authenticated request to the secure-files route of the
// project. Secure files have no Terraform resource, so the fixture is uploaded and removed
// straight through the REST API by the test, and nothing else is touched.
func checkSecureFileRequest(method, projectID, suffix string, query url.Values, body []byte) ([]byte, int, error) {
	org := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	query.Set("api-version", checkSecureFileAPIVersion)
	u := fmt.Sprintf("%s/%s/_apis/distributedtask/securefiles%s?%s", org, projectID, suffix, query.Encode())
	req, err := http.NewRequest(method, u, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return out, resp.StatusCode, err
}

// checkSecureFileUpload uploads a throwaway secure file and removes it when the test ends.
func checkSecureFileUpload(t *testing.T, projectID string) string {
	t.Helper()
	name := testutils.GenerateResourceName()
	out, status, err := checkSecureFileRequest(http.MethodPost, projectID, "", url.Values{"name": {name}}, []byte("check securefile acceptance fixture"))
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
		if _, status, err := checkSecureFileRequest(http.MethodDelete, projectID, "/"+created.ID, url.Values{}, nil); err != nil || status >= 300 {
			t.Logf("removing secure file %s: status %d err %v", name, status, err)
		}
	})
	return created.ID
}

func hclCheckSecureFile(projectID, secureFileID, checkName string) string {
	return fmt.Sprintf(`
resource "betterado_check_branch_control" "test" {
  project_id           = %[1]q
  display_name         = %[3]q
  target_resource_id   = %[2]q
  target_resource_type = "securefile"
  allowed_branches     = "refs/heads/main"
}

data "betterado_check_configurations" "test" {
  project_id           = %[1]q
  target_resource_id   = %[2]q
  target_resource_type = "securefile"
  depends_on           = [betterado_check_branch_control.test]
}

data "betterado_check_configuration" "test" {
  project_id = %[1]q
  id         = betterado_check_branch_control.test.id
}
`, projectID, secureFileID, checkName)
}

// TestAccCheckSecureFileTarget configures a check on a secure file (target_resource_type
// "securefile", the one type the other check acceptance tests do not cover) and reads it back
// through the check data sources.
func TestAccCheckSecureFileTarget(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	secureFileID := checkSecureFileUpload(t, projectID)
	checkName := testutils.GenerateResourceName()
	config := hclCheckSecureFile(projectID, secureFileID, checkName)

	resourceType := "betterado_check_branch_control"
	node := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkConfigAccCheckDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckPipelineCheckExistsWithName(node, checkName),
					resource.TestCheckResourceAttr(node, "target_resource_type", "securefile"),
					resource.TestCheckResourceAttr(node, "target_resource_id", secureFileID),
					resource.TestCheckResourceAttr("data.betterado_check_configuration.test", "target_resource_type", "securefile"),
					resource.TestCheckResourceAttr("data.betterado_check_configuration.test", "target_resource_id", secureFileID),
					resource.TestCheckResourceAttr("data.betterado_check_configuration.test", "display_name", checkName),
					resource.TestCheckResourceAttr("data.betterado_check_configurations.test", "checks.#", "1"),
					resource.TestCheckResourceAttrPair("data.betterado_check_configurations.test", "checks.0.id", node, "id"),
					checkConfigAccEvidence("acceptance-resource-check-securefile", node),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[node]
					if !ok {
						return "", fmt.Errorf("%s not in state", node)
					}
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
				},
			},
		},
	})
}
