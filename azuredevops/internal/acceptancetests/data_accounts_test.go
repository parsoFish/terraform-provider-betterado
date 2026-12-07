//go:build (all || data_accounts) && !exclude_data_accounts

package acceptancetests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const accountsAccDefaultConfig = `data "betterado_accounts" "test" {}`

// TestAccDataAccounts reads the accounts of the signed-in identity, with and
// without the member_id filter, and checks the account of the organization under
// test against values read at run time (the organization name from the
// configured URL, its id from the connection data of the organization host).
// Nothing about the signed-in person is asserted except that it round-trips.
func TestAccDataAccounts(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC")
	}
	facts := accountsAccReadFacts(t)
	filteredConfig := fmt.Sprintf(`data "betterado_accounts" "filtered" { member_id = %q }`, facts.memberID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				// First, so the destroy at the end runs against a valid config: a malformed
				// member_id is refused at plan time, before any API call.
				Config:      `data "betterado_accounts" "bad" { member_id = "not-a-guid" }`,
				ExpectError: regexp.MustCompile(`(?s)Invalid\s+member_id`),
			},
			{
				// A graph subject descriptor is not an identity ID.
				Config:      `data "betterado_accounts" "bad" { member_id = "aad.OTk5OTk5OTktMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAw" }`,
				ExpectError: regexp.MustCompile(`(?s)Invalid\s+member_id`),
			},
			{
				Config: accountsAccDefaultConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_accounts.test", "id", "accounts"),
					resource.TestCheckNoResourceAttr("data.betterado_accounts.test", "member_id"),
					resource.TestCheckResourceAttrSet("data.betterado_accounts.test", "accounts.#"),
					accountsAccCheckOrganizationAccount("data.betterado_accounts.test", facts),
					accountsAccCaptureEvidence(facts),
				),
			},
			{
				Config:             accountsAccDefaultConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The member_id filter path: the signed-in member, read at run time.
				Config: filteredConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_accounts.filtered", "member_id", facts.memberID),
					resource.TestCheckResourceAttr("data.betterado_accounts.filtered", "id", "accounts"),
					accountsAccCheckOrganizationAccount("data.betterado_accounts.filtered", facts),
				),
			},
			{
				Config:             filteredConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// accountsAccFacts are values the acceptance test reads at run time, never
// committed and never printed.
type accountsAccFacts struct {
	orgURL   string
	orgName  string
	orgID    string
	memberID string
	auth     string
}

// accountsAccReadFacts reads the organization name, its id and the signed-in
// member's id with GET requests; the test fails when they cannot be read.
func accountsAccReadFacts(t *testing.T) accountsAccFacts {
	t.Helper()
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	if pat == "" || orgURL == "" {
		t.Skip("AZDO_PERSONAL_ACCESS_TOKEN and AZDO_ORG_SERVICE_URL are needed")
	}
	orgName := extractOrgNameFromURL(orgURL)
	if orgName == "" {
		t.Skip("the organization URL is not of the form https://dev.azure.com/<organization>")
	}
	facts := accountsAccFacts{
		orgURL:  orgURL,
		orgName: orgName,
		auth:    "Basic " + base64.StdEncoding.EncodeToString([]byte("_:"+pat)),
	}

	var conn struct {
		InstanceID string `json:"instanceId"`
	}
	if err := accountsAccGet(facts.auth, orgURL+"/_apis/connectionData", &conn); err != nil || conn.InstanceID == "" {
		t.Fatalf("reading the organization id from connection data: %v", err)
	}
	facts.orgID = conn.InstanceID

	var prof struct {
		ID string `json:"id"`
	}
	profileURL := fmt.Sprintf("https://vssps.dev.azure.com/%s/_apis/profile/profiles/me?api-version=7.1-preview.3", orgName)
	if err := accountsAccGet(facts.auth, profileURL, &prof); err != nil || prof.ID == "" {
		t.Fatalf("reading the signed-in member id from the profile: %v", err)
	}
	facts.memberID = prof.ID
	return facts
}

// accountsAccGet issues one GET and decodes the JSON body into out.
func accountsAccGet(auth, url string, out interface{}) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

// accountsAccCheckOrganizationAccount finds, in the accounts list of the data
// source, the account of the organization under test and checks every attribute
// of it against the values read at run time.
func accountsAccCheckOrganizationAccount(address string, facts accountsAccFacts) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s not found in state", address)
		}
		attrs := rs.Primary.Attributes
		count, err := strconv.Atoi(attrs["accounts.#"])
		if err != nil {
			return fmt.Errorf("accounts.# is not a number: %q", attrs["accounts.#"])
		}
		if count < 1 {
			return fmt.Errorf("the accounts list is empty; expected the organization under test")
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("accounts.%d.", i)
			if !strings.EqualFold(attrs[prefix+"account_name"], facts.orgName) {
				continue
			}
			if got := attrs[prefix+"account_id"]; !strings.EqualFold(got, facts.orgID) {
				return fmt.Errorf("%saccount_id does not match the organization id read from connection data", prefix)
			}
			if got := attrs[prefix+"account_type"]; got != "organization" {
				return fmt.Errorf("%saccount_type = %q, want organization", prefix, got)
			}
			if got := attrs[prefix+"account_uri"]; !strings.Contains(strings.ToLower(got), strings.ToLower(facts.orgName)) {
				return fmt.Errorf("%saccount_uri does not name the organization", prefix)
			}
			if attrs[prefix+"organization_name"] == "" {
				return fmt.Errorf("%sorganization_name is empty", prefix)
			}
			return nil
		}
		return fmt.Errorf("none of the %d accounts is the organization under test", count)
	}
}

// accountsAccCaptureEvidence persists a real GET of the organization record as
// forge demo live-evidence (id, name and status only). Best-effort: a capture
// failure never fails the test.
func accountsAccCaptureEvidence(facts accountsAccFacts) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		url := fmt.Sprintf("https://vssps.dev.azure.com/%s/_apis/Organization/Collections/Me?api-version=7.1-preview", facts.orgName)
		var coll struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Status string `json:"status"`
		}
		if err := accountsAccGet(facts.auth, url, &coll); err != nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-accounts", url, coll)
		return nil
	}
}

// extractOrgNameFromURL extracts the org name from a URL like
// https://dev.azure.com/<orgname>[/...]. Returns "" for non-matching URLs.
func extractOrgNameFromURL(orgURL string) string {
	s := strings.ToLower(strings.TrimRight(orgURL, "/"))
	const prefix = "https://dev.azure.com/"
	if !strings.HasPrefix(s, prefix) {
		return ""
	}
	rest := s[len(prefix):]
	if idx := strings.Index(rest, "/"); idx >= 0 {
		return rest[:idx]
	}
	return rest
}
