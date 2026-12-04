//go:build (all || resource_serviceendpoint_bitbucket) && !exclude_resource_serviceendpoint_bitbucket

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpBitBucketType          = "betterado_serviceendpoint_bitbucket"
	svcEpBitBucketEvidenceLabel = "acceptance-resource-serviceendpoint-bitbucket"
	svcEpBitBucketOAuthEnv      = "AZDO_TEST_BITBUCKET_OAUTH_CONFIGURATION_ID"
)

// TestAccServiceEndpointBitBucket_tokenImportAndDataSource covers the Token
// scheme (Atlassian email and API token): apply with non-default values,
// idempotency, an update, the data source by ID and by name, then import by
// project ID and by project name (the API token is write-only, so it is ignored
// when comparing the imported state). The endpoint lives in the shared fixture
// project.
func TestAccServiceEndpointBitBucket_tokenImportAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"
	node := svcEpBitBucketType + ".test"
	dsByID := "data." + svcEpBitBucketType + ".by_id"
	dsByName := "data." + svcEpBitBucketType + ".by_name"

	first := hclSvcEndpointBitBucketToken(name, "first@example.com", "first-token", "first description")
	updated := hclSvcEndpointBitBucketToken(updatedName, "second@example.com", "second-token", "second description") +
		hclSvcEndpointBitBucketDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpBitBucketType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "email", "first@example.com"),
					resource.TestCheckResourceAttr(node, "api_token", "first-token"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					resource.TestCheckNoResourceAttr(node, "username"),
					resource.TestCheckNoResourceAttr(node, "password"),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrWith(node, "display_name", func(string) error { return nil }),
					resource.TestCheckResourceAttrWith(node, "avatar_url", func(string) error { return nil }),
					captureSvcEpEvidence(svcEpBitBucketEvidenceLabel, node),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "email", "second@example.com"),
					resource.TestCheckResourceAttr(node, "api_token", "second-token"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "username", ""),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "description", "second description"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"api_token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"api_token"},
			},
		},
	})
}

// TestAccServiceEndpointBitBucket_legacyToToken moves an endpoint from the
// legacy username and password scheme to the Token scheme in place, and checks
// that the legacy credential is gone from the state and the data source.
func TestAccServiceEndpointBitBucket_legacyToToken(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := svcEpBitBucketType + ".test"
	dsByID := "data." + svcEpBitBucketType + ".by_id"

	legacy := hclSvcEndpointBitBucketLegacy(name, "legacy-user", "legacy-password") + hclSvcEndpointBitBucketDataSources()
	token := hclSvcEndpointBitBucketToken(name, "moved@example.com", "moved-token", "moved description") +
		hclSvcEndpointBitBucketDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpBitBucketType),
		Steps: []resource.TestStep{
			{
				Config: legacy,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "username", "legacy-user"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttr(dsByID, "username", "legacy-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "Managed by Terraform"),
				),
			},
			{
				Config: token,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "email", "moved@example.com"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					resource.TestCheckNoResourceAttr(node, "username"),
					resource.TestCheckResourceAttr(dsByID, "username", ""),
					resource.TestCheckResourceAttr(dsByID, "description", "moved description"),
				),
			},
			{
				Config:             token,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccServiceEndpointBitBucket_credentialValidation proves the plan rejects
// a missing, an incomplete, a mixed and a malformed credential set before any
// API call.
func TestAccServiceEndpointBitBucket_credentialValidation(t *testing.T) {
	name := testutils.GenerateResourceName()
	body := func(attrs string) string {
		return fmt.Sprintf(`
resource "betterado_serviceendpoint_bitbucket" "test" {
  project_id            = "11111111-1111-1111-1111-111111111111"
  service_endpoint_name = %q
%s
}
`, name, attrs)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: body(""), PlanOnly: true, ExpectError: regexp.MustCompile(`Missing\s+credentials`)},
			{Config: body(`  email = "a@example.com"`), PlanOnly: true, ExpectError: regexp.MustCompile(`Incomplete\s+credentials`)},
			{
				Config: body(`  username  = "u"
  password  = "p"
  email     = "a@example.com"
  api_token = "t"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Conflicting\s+credentials`),
			},
			{
				Config:      body(`  oauth_configuration_id = "not-a-uuid"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid\s+OAuth\s+configuration\s+ID`),
			},
		},
	})
}

// TestAccServiceEndpointBitBucket_oauth covers the OAuth2 scheme. It needs a
// Bitbucket OAuth configuration (a service connection OAuth app) in the
// organisation, which the tests never create: it runs only when
// AZDO_TEST_BITBUCKET_OAUTH_CONFIGURATION_ID names one.
func TestAccServiceEndpointBitBucket_oauth(t *testing.T) {
	configurationID := os.Getenv(svcEpBitBucketOAuthEnv)
	if configurationID == "" {
		t.Skipf("Bitbucket OAuth configuration needed: %s not set", svcEpBitBucketOAuthEnv)
	}
	name := testutils.GenerateResourceName()
	node := svcEpBitBucketType + ".test"

	config := hclSvcEndpointBitBucketOAuth(name, configurationID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpBitBucketType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "oauth_configuration_id", configurationID),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "OAuth2"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: svcEpImportID(node),
			},
		},
	})
}

func hclSvcEndpointBitBucketProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

func hclSvcEndpointBitBucketToken(name, email, apiToken, description string) string {
	return hclSvcEndpointBitBucketProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_bitbucket" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  email                 = %q
  api_token             = %q
  description           = %q
}
`, name, email, apiToken, description)
}

func hclSvcEndpointBitBucketLegacy(name, username, password string) string {
	return hclSvcEndpointBitBucketProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_bitbucket" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  username              = %q
  password              = %q
}
`, name, username, password)
}

func hclSvcEndpointBitBucketOAuth(name, configurationID string) string {
	return hclSvcEndpointBitBucketProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_bitbucket" "test" {
  project_id             = data.betterado_project.test.id
  service_endpoint_name  = %q
  oauth_configuration_id = %q
}
`, name, configurationID)
}

func hclSvcEndpointBitBucketDataSources() string {
	return `
data "betterado_serviceendpoint_bitbucket" "by_id" {
  project_id          = betterado_serviceendpoint_bitbucket.test.project_id
  service_endpoint_id = betterado_serviceendpoint_bitbucket.test.id
}

data "betterado_serviceendpoint_bitbucket" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_bitbucket.test.service_endpoint_name
}
`
}
