//go:build (all || data_client_config) && !exclude_data_client_config

package acceptancetests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const clientConfigNode = "data.betterado_client_config.test"

// TestAccClientConfig_LoadsCorrectProperties is a read-only test: the data
// source only reads the organization collection. Every attribute is compared
// with a fresh GET of the same collection made by the test, so no organization
// value is hard-coded or printed.
func TestAccClientConfig_LoadsCorrectProperties(t *testing.T) {
	config := `data "betterado_client_config" "test" {}`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(clientConfigNode, "name"),
					resource.TestCheckResourceAttrSet(clientConfigNode, "organization_url"),
					resource.TestMatchResourceAttr(clientConfigNode, "id", regexp.MustCompile(`^[0-9a-f]{8}-([0-9a-f]{4}-){3}[0-9a-f]{12}$`)),
					resource.TestCheckResourceAttrSet(clientConfigNode, "status"),
					resource.TestCheckResourceAttrSet(clientConfigNode, "date_created"),
					resource.TestCheckResourceAttrSet(clientConfigNode, "last_updated"),
					resource.TestCheckResourceAttrSet(clientConfigNode, "preferred_region"),
					resource.TestCheckResourceAttrSet(clientConfigNode, "preferred_geography"),
					resource.TestCheckResourceAttrSet(clientConfigNode, "properties.%"),
					resource.TestCheckResourceAttrSet(clientConfigNode, "data.%"),
					clientConfigMatchesAPI(),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// clientConfigGetCollection reads Organization/Collections/Me directly, independent of the provider.
func clientConfigGetCollection(orgURL string) (string, map[string]interface{}, error) {
	u, err := url.Parse(orgURL)
	if err != nil || u.Host == "" {
		return "", nil, fmt.Errorf("unusable organization url")
	}
	orgName := strings.SplitN(strings.Trim(u.Path, "/"), "/", 2)[0]
	apiURL := fmt.Sprintf("https://vssps.dev.azure.com/%s/_apis/Organization/Collections/Me?api-version=7.1-preview", url.PathEscape(orgName))
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return "", nil, err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("collections/me answered HTTP %d", resp.StatusCode)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", nil, err
	}
	return apiURL, out, nil
}

// clientConfigMatchesAPI compares every attribute with a live read of the
// collection and captures the evidence with the person and tenant fields removed.
func clientConfigMatchesAPI() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[clientConfigNode]
		if !ok {
			return fmt.Errorf("%s not in state", clientConfigNode)
		}
		attrs := rs.Primary.Attributes
		apiURL, coll, err := clientConfigGetCollection(attrs["organization_url"])
		if err != nil {
			return fmt.Errorf("reading the organization collection: %w", err)
		}

		for attr, field := range map[string]string{
			"id": "id", "name": "name", "status": "status", "owner_id": "owner", "tenant_id": "tenantId",
			"date_created": "dateCreated", "last_updated": "lastUpdated",
			"preferred_region": "preferredRegion", "preferred_geography": "preferredGeography",
		} {
			want, present := coll[field].(string)
			got, inState := attrs[attr]
			if !present {
				if inState {
					return fmt.Errorf("%s is set in state but the service returned no %s", attr, field)
				}
				continue
			}
			if !inState || got != want {
				return fmt.Errorf("%s does not match the service's %s", attr, field)
			}
		}
		for attr, field := range map[string]string{"properties": "properties", "data": "data"} {
			bag, _ := coll[field].(map[string]interface{})
			if got := attrs[attr+".%"]; got != fmt.Sprint(len(bag)) {
				return fmt.Errorf("%s holds %s entries, the service returned %d", attr, got, len(bag))
			}
		}

		redacted := map[string]interface{}{}
		for k, v := range coll {
			switch k {
			case "id", "name", "owner", "tenantId", "properties", "data":
				continue
			}
			redacted[k] = v
		}
		_ = testutils.CaptureLiveEvidence("data-client-config", apiURL, redacted)
		return nil
	}
}
