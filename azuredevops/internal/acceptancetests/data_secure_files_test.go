//go:build (all || data_secure_files) && !exclude_data_secure_files

package acceptancetests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const secureFilesDataSourceHTTPTimeout = time.Minute

// secureFilesDataSourceList reads the secure files of a project straight from the REST API (a GET,
// outside Terraform and the provider), so the check does not depend on the code under test.
func secureFilesDataSourceList(projectID string) ([]map[string]interface{}, error) {
	url := fmt.Sprintf("%s/%s/_apis/distributedtask/securefiles?api-version=7.1-preview.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	resp, err := (&http.Client{Timeout: secureFilesDataSourceHTTPTimeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	var parsed struct {
		Value []map[string]interface{} `json:"value"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	return parsed.Value, nil
}

// TestAccSecureFilesDataSource_basic lists the secure files of the shared fixture project and checks
// the list against the REST API. Secure files can only be uploaded through the REST API (the
// betterado_secure_file resource is not part of this change), so the test does not create one: it
// checks that the list matches whatever the project holds, that every listed file carries what the
// API reports for it, and that a filter that matches nothing returns an empty list.
func TestAccSecureFilesDataSource_basic(t *testing.T) {
	missingName := testutils.GenerateResourceName()
	all := "data.betterado_secure_files.all"
	usable := "data.betterado_secure_files.usable"
	missing := "data.betterado_secure_files.missing"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclSecureFilesDataSource(missingName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(all, "id"),
					resource.TestCheckResourceAttrSet(all, "project_id"),
					secureFilesDataSourceMatchesAPI(all),
					secureFilesDataSourceMatchesAPI(usable),
					resource.TestCheckResourceAttr(missing, "secure_files.#", "0"),
				),
			},
			{
				Config:             hclSecureFilesDataSource(missingName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclSecureFilesDataSource(missingName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

data "betterado_secure_files" "all" {
  project_id = data.betterado_project.fixture.id
}

data "betterado_secure_files" "usable" {
  project_id    = data.betterado_project.fixture.id
  action_filter = "use"
}

data "betterado_secure_files" "missing" {
  project_id = data.betterado_project.fixture.id
  names      = [%[1]q]
}
`, missingName, SharedFixtureProjectName)
}

// secureFilesDataSourceMatchesAPI checks the data source lists the same files, by id and name, as the API.
func secureFilesDataSourceMatchesAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		listed, err := secureFilesDataSourceList(res.Primary.Attributes["project_id"])
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-secure-files",
			fmt.Sprintf("%s/%s/_apis/distributedtask/securefiles?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), res.Primary.Attributes["project_id"]), listed)

		got, err := strconv.Atoi(res.Primary.Attributes["secure_files.#"])
		if err != nil {
			return fmt.Errorf("secure_files.# of %s: %v", node, err)
		}
		if got != len(listed) {
			return fmt.Errorf("%s lists %d secure files, the API lists %d", node, got, len(listed))
		}
		ids := map[string]string{}
		for key, value := range res.Primary.Attributes {
			if strings.HasPrefix(key, "secure_files.") && strings.HasSuffix(key, ".id") {
				ids[value] = res.Primary.Attributes[strings.TrimSuffix(key, ".id")+".name"]
			}
		}
		for _, file := range listed {
			id, _ := file["id"].(string)
			name, _ := file["name"].(string)
			if ids[id] != name {
				return fmt.Errorf("the API lists secure file %s (%s) that %s does not", id, name, node)
			}
		}
		return nil
	}
}
