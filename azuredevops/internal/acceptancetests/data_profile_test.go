//go:build (all || data_profile || resource_profile) && !exclude_data_profile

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
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const profileAccAddr = "data.betterado_profile.me"

func TestAccDataProfile(t *testing.T) {
	config := `data "betterado_profile" "me" { id = "me" }`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					// The configured id is kept, not replaced by the resolved GUID.
					resource.TestCheckResourceAttr(profileAccAddr, "id", "me"),
					resource.TestCheckResourceAttr(profileAccAddr, "details", "true"),
					resource.TestCheckResourceAttr(profileAccAddr, "core_attributes_filter", "Email,Avatar,DisplayName,ContactWithOffers"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "display_name"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "email_address"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "public_alias"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "avatar_url"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "core_revision"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "country_name"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "contact_with_offers"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "core_attributes.%"),
					resource.TestCheckResourceAttrPair(profileAccAddr, "core_attributes.DisplayName.value", profileAccAddr, "display_name"),
					resource.TestCheckResourceAttrPair(profileAccAddr, "core_attributes.EmailAddress.value", profileAccAddr, "email_address"),
					resource.TestCheckResourceAttrPair(profileAccAddr, "core_attributes.PublicAlias.value", profileAccAddr, "public_alias"),
					resource.TestCheckResourceAttrPair(profileAccAddr, "core_attributes.CountryName.value", profileAccAddr, "country_name"),
					resource.TestCheckResourceAttr(profileAccAddr, "core_attributes.DisplayName.descriptor.attribute_name", "DisplayName"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "core_attributes.DisplayName.descriptor.container_name"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "core_attributes.DisplayName.time_stamp"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "core_attributes.Avatar.value"),
					// accounts-profile-029/033/034: the resolved GUID, revision and time stamp.
					resource.TestMatchResourceAttr(profileAccAddr, "profile_id", regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)),
					resource.TestCheckResourceAttrSet(profileAccAddr, "revision"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "time_stamp"),
					// accounts-profile-056/057/058: core attributes the service returns.
					resource.TestCheckResourceAttrSet(profileAccAddr, "unconfirmed_email_address"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "terms_of_service_version"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "terms_of_service_accept_date"),
					// accounts-profile-060..063: the avatar split into its parts.
					resource.TestCheckResourceAttrPair(profileAccAddr, "avatar_base64", profileAccAddr, "avatar_url"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "avatar_base64"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "avatar_size"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "avatar_is_auto_generated"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "avatar_time_stamp"),
					profileAccCheckAgainstAPI(profileAccAddr),
					captureProfileEvidence(),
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

// TestAccDataProfile_options sets the request options to non-default values:
// details = false drops the core attribute bag, and a narrower
// core_attributes_filter drops contact_with_offers.
func TestAccDataProfile_options(t *testing.T) {
	noDetails := `
data "betterado_profile" "me" {
  id      = "me"
  details = false
}`
	filtered := `
data "betterado_profile" "me" {
  id                     = "me"
  core_attributes_filter = "Email"
}`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: noDetails,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileAccAddr, "details", "false"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "display_name"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "email_address"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "core_revision"),
					resource.TestCheckNoResourceAttr(profileAccAddr, "core_attributes.%"),
					resource.TestCheckNoResourceAttr(profileAccAddr, "country_name"),
					resource.TestCheckNoResourceAttr(profileAccAddr, "contact_with_offers"),
					resource.TestCheckResourceAttr(profileAccAddr, "avatar_url", ""),
				),
			},
			{
				Config:             noDetails,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: filtered,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileAccAddr, "details", "true"),
					resource.TestCheckResourceAttr(profileAccAddr, "core_attributes_filter", "Email"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "display_name"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "core_attributes.%"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "country_name"),
					resource.TestCheckNoResourceAttr(profileAccAddr, "contact_with_offers"),
				),
			},
			{
				Config:             filtered,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataProfile_queryOptions sets force_refresh, partition and
// with_attributes to non-default values and changes them in a second step. The
// service accepts them and returns the same core profile, so the checks are on
// the recorded options and on the profile still being read.
func TestAccDataProfile_queryOptions(t *testing.T) {
	first := `
data "betterado_profile" "me" {
  id              = "me"
  force_refresh   = true
  partition       = "Core"
  with_attributes = true
}`
	second := `
data "betterado_profile" "me" {
  id              = "me"
  force_refresh   = false
  with_attributes = false
}`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileAccAddr, "force_refresh", "true"),
					resource.TestCheckResourceAttr(profileAccAddr, "partition", "Core"),
					resource.TestCheckResourceAttr(profileAccAddr, "with_attributes", "true"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "profile_id"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "display_name"),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileAccAddr, "force_refresh", "false"),
					resource.TestCheckNoResourceAttr(profileAccAddr, "partition"),
					resource.TestCheckResourceAttr(profileAccAddr, "with_attributes", "false"),
					resource.TestCheckResourceAttrSet(profileAccAddr, "display_name"),
				),
			},
		},
	})
}

// TestAccDataProfile_invalidID asserts the id validator rejects a value that is
// neither "me" nor a GUID before any request is made.
func TestAccDataProfile_invalidID(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `data "betterado_profile" "bad" { id = "someone" }`,
				ExpectError: regexp.MustCompile(`must be "me" or a profile GUID`),
			},
		},
	})
}

// TestAccDataProfile_byProfileID looks the signed-in profile up by its GUID
// (read at run time, never written down) and by "me": both must agree.
func TestAccDataProfile_byProfileID(t *testing.T) {
	meID := profileAccMeID(t)
	config := fmt.Sprintf(`
data "betterado_profile" "me" {
  id = "me"
}

data "betterado_profile" "byid" {
  id = %q
}`, meID)
	byID := "data.betterado_profile.byid"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "id", meID),
					resource.TestCheckResourceAttr(byID, "profile_id", meID),
					resource.TestCheckResourceAttrPair(byID, "profile_id", profileAccAddr, "profile_id"),
					resource.TestCheckResourceAttrPair(byID, "display_name", profileAccAddr, "display_name"),
					resource.TestCheckResourceAttrPair(byID, "public_alias", profileAccAddr, "public_alias"),
					resource.TestCheckResourceAttrPair(byID, "email_address", profileAccAddr, "email_address"),
					resource.TestCheckResourceAttrPair(byID, "core_revision", profileAccAddr, "core_revision"),
					resource.TestCheckResourceAttrSet(byID, "avatar_url"),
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

// TestAccDataProfile_notFound asks for a well-formed id that names no profile:
// the data source reports a clear error, it does not fail with an opaque
// null-state error.
func TestAccDataProfile_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `data "betterado_profile" "missing" { id = "00000000-0000-0000-0000-000000000001" }`,
				ExpectError: regexp.MustCompile(`Profile not found`),
			},
		},
	})
}

// profileAccApplicationContainerEnv names a profile (id or "me") for which the
// service returns an application attribute container. The default profile
// request does not return one, so this test is opt-in.
const profileAccApplicationContainerEnv = "AZDO_TEST_PROFILE_APPLICATION_CONTAINER"

// profileAccAttributeRevisionEnv names a core attribute (for example
// DisplayName) for which the service returns a per-attribute revision. The
// live service omits it, so this test is opt-in.
const profileAccAttributeRevisionEnv = "AZDO_TEST_PROFILE_ATTRIBUTE_REVISION"

// TestAccDataProfile_applicationContainer reads a profile that has application
// attributes and asserts application_container is populated. It skips unless
// AZDO_TEST_PROFILE_APPLICATION_CONTAINER names such a profile; it asks for the
// container with with_attributes.
func TestAccDataProfile_applicationContainer(t *testing.T) {
	profileID := os.Getenv(profileAccApplicationContainerEnv)
	if profileID == "" {
		t.Skipf("Skip test due to %s not set", profileAccApplicationContainerEnv)
	}
	config := fmt.Sprintf(`
data "betterado_profile" "container" {
  id              = %q
  with_attributes = true
}`, profileID)
	addr := "data.betterado_profile.container"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(addr, "application_container.container_name"),
					resource.TestCheckResourceAttrSet(addr, "application_container.attributes.%"),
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

// TestAccDataProfile_coreAttributeRevision asserts the per-attribute revision
// of a core attribute. It skips unless AZDO_TEST_PROFILE_ATTRIBUTE_REVISION
// names a core attribute key for which the service returns a revision.
func TestAccDataProfile_coreAttributeRevision(t *testing.T) {
	key := os.Getenv(profileAccAttributeRevisionEnv)
	if key == "" {
		t.Skipf("Skip test due to %s not set", profileAccAttributeRevisionEnv)
	}
	config := `data "betterado_profile" "me" { id = "me" }`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(profileAccAddr, fmt.Sprintf("core_attributes.%s.revision", key)),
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

// profileAccProfileURL is the organisation-scoped profile URL for id.
func profileAccProfileURL(id string) (string, string) {
	orgName := extractOrgNameFromURL(os.Getenv("AZDO_ORG_SERVICE_URL"))
	if orgName == "" {
		return "", ""
	}
	return fmt.Sprintf("https://vssps.dev.azure.com/%s/_apis/profile/profiles/%s", orgName, id), "?api-version=7.1-preview.3&details=true&coreAttributes=Email,Avatar,DisplayName,ContactWithOffers"
}

// profileAccFetchMe reads the signed-in profile straight from the API (a GET).
func profileAccFetchMe() (map[string]interface{}, error) {
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	base, query := profileAccProfileURL("me")
	if pat == "" || base == "" {
		return nil, fmt.Errorf("AZDO_PERSONAL_ACCESS_TOKEN and a dev.azure.com AZDO_ORG_SERVICE_URL are required")
	}
	basicAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("_:"+pat))
	v := fetchProfileForEvidence(context.Background(), base+query, basicAuth)
	m, ok := v.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("profile read-back failed")
	}
	return m, nil
}

// profileAccMeID returns the signed-in profile's GUID, read at run time; the
// test is skipped when it cannot be read.
func profileAccMeID(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	m, err := profileAccFetchMe()
	if err != nil {
		t.Skipf("cannot read the signed-in profile: %v", err)
	}
	id, _ := m["id"].(string)
	if id == "" {
		t.Skip("the signed-in profile has no id")
	}
	return id
}

// profileAccCheckAgainstAPI compares the data source's state with the API's
// own answer, read at run time (no value is printed or stored).
func profileAccCheckAgainstAPI(addr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		m, err := profileAccFetchMe()
		if err != nil {
			return err
		}
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not in state", addr)
		}
		attrs := rs.Primary.Attributes
		if got, want := attrs["display_name"], fmt.Sprint(m["displayName"]); got != want {
			return fmt.Errorf("display_name in state does not match the API")
		}
		if got, want := attrs["core_revision"], fmt.Sprintf("%.0f", m["coreRevision"]); got != want {
			return fmt.Errorf("core_revision in state (%s) does not match the API (%s)", got, want)
		}
		core, _ := m["coreAttributes"].(map[string]interface{})
		country, _ := core["CountryName"].(map[string]interface{})
		if got, want := attrs["country_name"], fmt.Sprint(country["value"]); got != want {
			return fmt.Errorf("country_name in state does not match the API")
		}
		offers, _ := core["ContactWithOffers"].(map[string]interface{})
		if got, want := attrs["contact_with_offers"], fmt.Sprint(offers["value"]); got != want {
			return fmt.Errorf("contact_with_offers in state (%s) does not match the API (%s)", got, want)
		}
		return nil
	}
}

// captureProfileEvidence performs a real live API GET of the authenticated user's
// ADO profile and persists the response as forge demo live-evidence. Best-effort:
// a capture failure never fails the test.
//
// Uses direct HTTP (bypassing SDK location-service discovery) so that org-scoped
// PATs work. Tries the org-specific VSSPS URL first (works for org-scoped PATs),
// then falls back to the global VSSPS URL (works for global-scope PATs).
func captureProfileEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
		orgServiceURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		if pat == "" {
			return nil // best-effort
		}
		basicAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("_:"+pat))
		ctx := context.Background()

		orgName := extractOrgNameFromURL(orgServiceURL)

		// Build the profile URL. Use org-specific VSSPS for org-scoped PATs.
		var profileURL string
		if orgName != "" {
			profileURL = fmt.Sprintf(
				"https://vssps.dev.azure.com/%s/_apis/profile/profiles/me?api-version=7.1-preview.3&details=true&coreAttributes=Email,Avatar,DisplayName",
				orgName,
			)
		} else {
			profileURL = "https://app.vssps.visualstudio.com/_apis/profile/profiles/me?api-version=7.1-preview.3&details=true&coreAttributes=Email,Avatar,DisplayName"
		}

		profile := fetchProfileForEvidence(ctx, profileURL, basicAuth)
		if profile == nil && orgName != "" {
			// Fallback: try global VSSPS.
			globalURL := "https://app.vssps.visualstudio.com/_apis/profile/profiles/me?api-version=7.1-preview.3&details=true&coreAttributes=Email,Avatar,DisplayName"
			profile = fetchProfileForEvidence(ctx, globalURL, basicAuth)
			if profile != nil {
				profileURL = globalURL
			}
		}
		if profile == nil {
			return nil // nothing to capture
		}

		// Evidence URL must contain _apis/profile/profiles and vssps host.
		_ = testutils.CaptureLiveEvidence("acceptance-resource-profile", profileURL, profile)
		return nil
	}
}

// fetchProfileForEvidence calls the VSSPS profile endpoint directly (no SDK)
// and returns the parsed profile object on success, nil on any error.
func fetchProfileForEvidence(ctx context.Context, profileURL, basicAuth string) interface{} {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profileURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", basicAuth)
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil || len(body) == 0 {
		return nil
	}
	var v interface{}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil
	}
	return v
}
