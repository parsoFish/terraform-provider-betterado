//go:build (all || data_personal_access_tokens) && !exclude_data_personal_access_tokens

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tokenadmin"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const personalAccessTokensEvidenceLabel = "acceptance-data-personal-access-tokens"

// personalAccessTokensOwnDescriptor reads the descriptor of the identity the
// test credentials authenticate as. The data source only reads, and it is only
// ever pointed at that identity.
func personalAccessTokensOwnDescriptor(t *testing.T) string {
	t.Helper()
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	if orgURL == "" || pat == "" {
		t.Skip("personal access tokens acceptance test: AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN must be set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, orgURL+"/_apis/connectionData", nil)
	if err != nil {
		t.Fatalf("building the connectionData request: %v", err)
	}
	req.SetBasicAuth("", pat)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("reading connectionData: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reading connectionData: HTTP %d", resp.StatusCode)
	}
	var data struct {
		AuthenticatedUser struct {
			SubjectDescriptor string `json:"subjectDescriptor"`
		} `json:"authenticatedUser"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		t.Fatalf("decoding connectionData: %v", err)
	}
	if data.AuthenticatedUser.SubjectDescriptor == "" {
		t.Skip("personal access tokens acceptance test: the credentials' identity has no subject descriptor")
	}
	return data.AuthenticatedUser.SubjectDescriptor
}

// personalAccessTokensFromAPI lists every token of the descriptor straight
// from the service, following the continuation token.
func personalAccessTokensFromAPI(descriptor string, isPublic *bool) ([]string, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	var ids []string
	var continuation *string
	for page := 0; page < 100; page++ {
		res, err := clients.TokenAdminClient.ListPersonalAccessTokens(context.Background(), tokenadmin.ListPersonalAccessTokensArgs{
			SubjectDescriptor: &descriptor, IsPublic: isPublic, ContinuationToken: continuation,
		})
		if err != nil {
			return nil, fmt.Errorf("listing personal access tokens: %w", err)
		}
		if res.Value != nil {
			for _, tok := range *res.Value {
				if tok.AuthorizationId == nil {
					return nil, fmt.Errorf("the service returned a token without an authorization ID")
				}
				ids = append(ids, tok.AuthorizationId.String())
			}
		}
		if res.ContinuationToken == nil || *res.ContinuationToken == uuid.Nil {
			return ids, nil
		}
		next := res.ContinuationToken.String()
		continuation = &next
	}
	return nil, fmt.Errorf("the service kept returning continuation tokens")
}

func personalAccessTokensStateIDs(node string, attrs map[string]string) ([]string, error) {
	count, err := strconv.Atoi(attrs["tokens.#"])
	if err != nil {
		return nil, fmt.Errorf("%s has no tokens.# in state: %w", node, err)
	}
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		ids = append(ids, attrs[fmt.Sprintf("tokens.%d.authorization_id", i)])
	}
	return ids, nil
}

// personalAccessTokensCheckMatchesTheAPI compares the data source with a
// direct listing: the same authorization IDs, in the same (sorted) order, and
// every reported field populated. It never prints or records a value read from
// the service; the evidence it captures carries counts and field names only.
func personalAccessTokensCheckMatchesTheAPI(node, descriptor string, isPublic *bool, wantPublic *bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if attrs["id"] != descriptor {
			return fmt.Errorf("%s has an id that is not the descriptor it was read for", node)
		}
		want, err := personalAccessTokensFromAPI(descriptor, isPublic)
		if err != nil {
			return err
		}
		got, err := personalAccessTokensStateIDs(node, attrs)
		if err != nil {
			return err
		}
		if len(got) != len(want) {
			return fmt.Errorf("%s lists %d tokens, the API returns %d", node, len(got), len(want))
		}
		wantSet := map[string]bool{}
		for _, id := range want {
			wantSet[id] = true
		}
		for i, id := range got {
			if !wantSet[id] {
				return fmt.Errorf("%s token %d is not one the API returns", node, i)
			}
			if i > 0 && got[i-1] > id {
				return fmt.Errorf("%s tokens are not ordered by authorization_id", node)
			}
			for _, field := range []string{"access_id", "authorization_id", "display_name", "scope", "valid_from", "valid_to", "is_valid", "is_public", "user_id", "client_id", "host_authorization_id", "target_accounts.#", "claims.%"} {
				if _, set := attrs[fmt.Sprintf("tokens.%d.%s", i, field)]; !set {
					return fmt.Errorf("%s token %d has no %s", node, i, field)
				}
			}
			if wantPublic != nil && attrs[fmt.Sprintf("tokens.%d.is_public", i)] != strconv.FormatBool(*wantPublic) {
				return fmt.Errorf("%s token %d does not match the is_public_filter", node, i)
			}
		}
		_ = testutils.CaptureLiveEvidence(personalAccessTokensEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://vssps.dev.azure.com/", 1)+"/_apis/TokenAdmin/PersonalAccessTokens/{subjectDescriptor}?api-version=7.1-preview.1",
			map[string]any{"tokenCount": len(want), "fieldsPerToken": []string{"accessId", "authorizationId", "displayName", "scope", "validFrom", "validTo", "isValid", "isPublic", "userId", "clientId", "hostAuthorizationId", "targetAccounts", "claims"}})
		return nil
	}
}

func personalAccessTokensHCL(descriptor string) string {
	return fmt.Sprintf(`
data "betterado_personal_access_tokens" "test" {
  subject_descriptor = "%s"
}
`, descriptor)
}

func personalAccessTokensPagedHCL(descriptor string) string {
	return fmt.Sprintf(`
data "betterado_personal_access_tokens" "test" {
  subject_descriptor = "%s"
  page_size          = 1
  is_public_filter   = false
}
`, descriptor)
}

func personalAccessTokensSSHHCL(descriptor string) string {
	return fmt.Sprintf(`
data "betterado_personal_access_tokens" "test" {
  subject_descriptor = "%s"
  is_public_filter   = true
}
`, descriptor)
}

// TestAccDataPersonalAccessTokens_list reads the token metadata of the
// credentials' own identity, with and without a page size small enough to force
// the continuation token, and compares each with the service. It changes nothing.
func TestAccDataPersonalAccessTokens_list(t *testing.T) {
	descriptor := personalAccessTokensOwnDescriptor(t)
	node := "data.betterado_personal_access_tokens.test"
	patsOnly := false

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: personalAccessTokensHCL(descriptor),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "tokens.#"),
					personalAccessTokensCheckMatchesTheAPI(node, descriptor, nil, nil),
				),
			},
			{
				Config:             personalAccessTokensHCL(descriptor),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// page_size = 1 makes the data source follow the continuation token once per token
				Config: personalAccessTokensPagedHCL(descriptor),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "page_size", "1"),
					resource.TestCheckResourceAttr(node, "is_public_filter", "false"),
					personalAccessTokensCheckMatchesTheAPI(node, descriptor, &patsOnly, &patsOnly),
				),
			},
		},
	})
}

// TestAccDataPersonalAccessTokens_sshKeyFilter reads the SSH keys of the
// credentials' own identity (is_public_filter = true), which may be none.
func TestAccDataPersonalAccessTokens_sshKeyFilter(t *testing.T) {
	descriptor := personalAccessTokensOwnDescriptor(t)
	node := "data.betterado_personal_access_tokens.test"
	sshOnly := true

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: personalAccessTokensSSHHCL(descriptor),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_public_filter", "true"),
					resource.TestCheckResourceAttrSet(node, "tokens.#"),
					personalAccessTokensCheckMatchesTheAPI(node, descriptor, &sshOnly, &sshOnly),
				),
			},
		},
	})
}
