//go:build (all || resource_serviceendpoint_maven) && !exclude_resource_serviceendpoint_maven

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// serviceEndpointMavenAuthBlockIgnore lists the write-only secrets the API never returns, so the
// authentication blocks are empty after an import.
var serviceEndpointMavenAuthBlockIgnore = []string{"authentication_token", "authentication_basic"}

// TestAccServiceEndpointMaven_importAndDataSource covers import and the
// betterado_serviceendpoint_maven data source in the shared fixture project:
// apply, idempotency, update, the data source by ID and by name, then import
// by project ID and by project name (the token is write-only).
func TestAccServiceEndpointMaven_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_maven"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointMavenShared(name, "first", `authentication_token {
    token = "not-a-real-token"
  }`)
	updated := hclSvcEndpointMavenShared(updatedName, "second", `authentication_token {
    token = "not-a-real-token-2"
  }`) + hclSvcEndpointMavenDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://first.maven.example.com/repo"),
					resource.TestCheckResourceAttr(node, "repository_id", "first-repository"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					captureSvcEpEvidence("acceptance-resource-maven", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://second.maven.example.com/repo"),
					resource.TestCheckResourceAttr(node, "repository_id", "second-repository"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.maven.example.com/repo"),
					resource.TestCheckResourceAttr(dsByID, "repository_id", "second-repository"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "repository_id", "second-repository"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: serviceEndpointMavenAuthBlockIgnore,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: serviceEndpointMavenAuthBlockIgnore,
			},
		},
	})
}

// TestAccServiceEndpointMaven_importBasicAuth covers the username/password
// scheme: apply, idempotency, update of the credentials, import.
func TestAccServiceEndpointMaven_importBasicAuth(t *testing.T) {
	name := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_maven"
	node := resourceType + ".test"

	first := hclSvcEndpointMavenShared(name, "first", `authentication_basic {
    username = "first-user"
    password = "not-a-real-password"
  }`)
	updated := hclSvcEndpointMavenShared(name, "second", `authentication_basic {
    username = "second-user"
    password = "not-a-real-password-2"
  }`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttr(node, "authentication_basic.0.username", "first-user"),
					resource.TestCheckResourceAttr(node, "repository_id", "first-repository"),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "authentication_basic.0.username", "second-user"),
					resource.TestCheckResourceAttr(node, "url", "https://second.maven.example.com/repo"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: serviceEndpointMavenAuthBlockIgnore,
			},
		},
	})
}

// TestAccServiceEndpointMaven_authBlocksValidated asserts the configuration
// is rejected at validate time, before any API call, unless exactly one
// authentication block is set.
func TestAccServiceEndpointMaven_authBlocksValidated(t *testing.T) {
	both := `
  authentication_token {
    token = "t"
  }
  authentication_basic {
    username = "u"
    password = "p"
  }`
	cases := map[string]struct {
		blocks string
	}{
		"both":    {blocks: both},
		"neither": {blocks: ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: fmt.Sprintf(`
resource "betterado_serviceendpoint_maven" "test" {
  project_id            = "00000000-0000-0000-0000-000000000001"
  service_endpoint_name = "%s"
  url                   = "https://maven.example.com/repo"
  repository_id         = "r"
  %s
}
`, name, tc.blocks),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(`(?s)Exactly\s+one\s+authentication_token\s+or\s+authentication_basic`),
					},
				},
			})
		})
	}
}

// hclSvcEndpointMavenShared returns HCL for a Maven endpoint in the shared
// fixture project; prefix varies every value that can be updated, authBlock is
// the authentication block.
func hclSvcEndpointMavenShared(serviceEndpointName, prefix, authBlock string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_maven" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.maven.example.com/repo"
  repository_id         = "%[2]s-repository"
  %[4]s
}
`, serviceEndpointName, prefix, SharedFixtureProjectName, authBlock)
}

func hclSvcEndpointMavenDataSources() string {
	return `
data "betterado_serviceendpoint_maven" "by_id" {
  project_id          = betterado_serviceendpoint_maven.test.project_id
  service_endpoint_id = betterado_serviceendpoint_maven.test.id
}

data "betterado_serviceendpoint_maven" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_maven.test.service_endpoint_name
}
`
}
