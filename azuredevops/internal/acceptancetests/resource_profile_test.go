//go:build (all || resource_profile) && !exclude_resource_profile

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// profileAccWriteEnv opts in to the test that changes the signed-in person's
// own profile. The profile belongs to a real person and the service's write
// shape for it is not confirmed, so no run sets this unless an operator does.
const profileAccWriteEnv = "AZDO_TEST_ORG_WRITE_PROFILE"

const profileAccResourceAddr = "betterado_profile.me"

// profileAccSettings are profile settings read from the service.
type profileAccSettings struct {
	displayName string
	country     string
	offers      *bool
}

// profileAccReadSettings reads the signed-in profile's settings from the API
// (a GET); nothing read is printed or stored.
func profileAccReadSettings() (profileAccSettings, error) {
	m, err := profileAccFetchMe()
	if err != nil {
		return profileAccSettings{}, err
	}
	var s profileAccSettings
	s.displayName, _ = m["displayName"].(string)
	core, _ := m["coreAttributes"].(map[string]interface{})
	if c, ok := core["CountryName"].(map[string]interface{}); ok {
		s.country, _ = c["value"].(string)
	}
	if c, ok := core["ContactWithOffers"].(map[string]interface{}); ok {
		if v, ok := c["value"].(bool); ok {
			s.offers = &v
		}
	}
	return s, nil
}

// profileAccHCL renders a betterado_profile resource for the settings; a
// setting that is empty is null (not configured).
func profileAccHCL(s profileAccSettings) string {
	escape := strings.NewReplacer("${", "$${", "%{", "%%{")
	quote := func(v string) string {
		if v == "" {
			return "null"
		}
		return escape.Replace(fmt.Sprintf("%q", v))
	}
	offers := "null"
	if s.offers != nil {
		offers = fmt.Sprintf("%t", *s.offers)
	}
	return fmt.Sprintf(`
resource "betterado_profile" "me" {
  display_name        = %s
  country_name        = %s
  contact_with_offers = %s
}
`, quote(s.displayName), quote(s.country), offers)
}

// profileAccRestore writes the settings back straight to the API; it is the
// safety net of a test whose own restore step did not run.
func profileAccRestore(prior profileAccSettings) error {
	base, _ := profileAccProfileURL("me")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	if pat == "" || base == "" {
		return fmt.Errorf("cannot restore the profile: credentials are missing")
	}
	attr := func(key string, value interface{}) map[string]interface{} {
		return map[string]interface{}{
			"descriptor": map[string]string{"attributeName": key, "containerName": "Core"},
			"value":      value,
		}
	}
	core := map[string]interface{}{"DisplayName": attr("DisplayName", prior.displayName)}
	if prior.country != "" {
		core["CountryName"] = attr("CountryName", prior.country)
	}
	if prior.offers != nil {
		core["ContactWithOffers"] = attr("ContactWithOffers", *prior.offers)
	}
	body, err := json.Marshal(map[string]interface{}{"coreAttributes": core})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPatch, base+"?api-version=7.1-preview.3", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("_:"+pat)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("restoring the profile: HTTP %d", resp.StatusCode)
	}
	return nil
}

// profileAccCheckSettings compares the API's own answer with the settings.
func profileAccCheckSettings(want profileAccSettings) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		got, err := profileAccReadSettings()
		if err != nil {
			return err
		}
		if got.displayName != want.displayName {
			return fmt.Errorf("display name on the service does not match the expected value")
		}
		if want.country != "" && got.country != want.country {
			return fmt.Errorf("country on the service does not match the expected value")
		}
		if want.offers != nil && (got.offers == nil || *got.offers != *want.offers) {
			return fmt.Errorf("contact_with_offers on the service does not match the expected value")
		}
		return nil
	}
}

// TestAccProfile changes the signed-in person's display name (and country and
// offers preference where the profile has them), updates the name, imports the
// profile, then destroys the resource and reads the profile back from the service:
// destroy must have put back the values the profile had when the resource adopted
// it. The values read at the start are also written back when the test ends, as a
// safety net. It skips unless AZDO_TEST_ORG_WRITE_PROFILE is set.
func TestAccProfile(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv(profileAccWriteEnv) == "" {
		t.Skipf("Skip test due to %s not set: it changes the signed-in person's profile", profileAccWriteEnv)
	}
	prior, err := profileAccReadSettings()
	if err != nil {
		t.Skipf("cannot read the signed-in profile: %v", err)
	}
	if prior.displayName == "" {
		t.Skip("the signed-in profile has no display name to restore")
	}
	t.Cleanup(func() {
		if err := profileAccRestore(prior); err != nil {
			t.Errorf("the profile was not restored: %v", err)
		}
		if after, err := profileAccReadSettings(); err != nil || after.displayName != prior.displayName {
			t.Errorf("the restored profile could not be read back as it was")
		}
	})

	changed := func() profileAccSettings {
		s := profileAccSettings{displayName: prior.displayName + " " + testutils.GenerateResourceName()}
		if prior.country != "" {
			s.country = "AU"
			if prior.country == s.country {
				s.country = "NZ"
			}
		}
		if prior.offers != nil {
			v := !*prior.offers
			s.offers = &v
		}
		return s
	}
	first, second := changed(), changed()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// Destroy puts back the settings recorded at adoption: read them back through the API.
		CheckDestroy: func(_ *terraform.State) error {
			return testutils.EventuallyGone(func() error { return profileAccCheckSettings(prior)(nil) })
		},
		Steps: []resource.TestStep{
			{
				Config: profileAccHCL(first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileAccResourceAddr, "display_name", first.displayName),
					resource.TestCheckResourceAttrSet(profileAccResourceAddr, "id"),
					resource.TestCheckResourceAttrSet(profileAccResourceAddr, "public_alias"),
					resource.TestCheckResourceAttrSet(profileAccResourceAddr, "revision"),
					resource.TestCheckResourceAttrSet(profileAccResourceAddr, "email_address"),
					profileAccCheckSettings(first),
				),
			},
			{
				Config:             profileAccHCL(first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: profileAccHCL(second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileAccResourceAddr, "display_name", second.displayName),
					profileAccCheckSettings(second),
				),
			},
			{
				ResourceName:            profileAccResourceAddr,
				ImportState:             true,
				ImportStateId:           "me",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"language", "phone_number"},
			},
		},
	})
}

// TestAccProfile_invalidState checks that the profile_state validator rejects
// a value the service has no such state for. It only plans: nothing is applied.
func TestAccProfile_invalidState(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `resource "betterado_profile" "me" { profile_state = "bogus" }`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`customReadOnly`),
			},
		},
	})
}
