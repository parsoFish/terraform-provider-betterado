//go:build (all || resource_serviceendpoint_nuget) && !exclude_resource_serviceendpoint_nuget

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpNuGetResourceType  = "betterado_serviceendpoint_nuget"
	svcEpNuGetEvidenceLabel = "acceptance-resource-serviceendpoint-nuget"
	svcEpNuGetFirstFeedURL  = "https://api.nuget.org/v3/index.json"
	svcEpNuGetSecondFeedURL = "https://pkgs.example.com/nuget/v3/index.json"
)

// svcEpNuGetImportVerifyIgnore lists the write-only attributes: the API never
// returns a key, token or password, so they cannot be compared after import.
var svcEpNuGetImportVerifyIgnore = []string{"api_key", "personal_access_token", "password"}

func TestAccServiceEndpointNuGet_ApiKey(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := svcEpNuGetResourceType + ".test"
	config := hclSvcEndpointNuGetResourceApiKey(name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpNuGetResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "api_key", "apikey"),
					resource.TestCheckResourceAttr(node, "feed_url", svcEpNuGetFirstFeedURL),
					resource.TestCheckResourceAttr(node, "description", name+"-description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "None"),
					captureSvcEpEvidence(svcEpNuGetEvidenceLabel, node),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: svcEpNuGetImportVerifyIgnore,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: svcEpNuGetImportVerifyIgnore,
			},
		},
	})
}

func TestAccServiceEndpointNuGet_PersonalAccessToken(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := svcEpNuGetResourceType + ".test"
	config := hclSvcEndpointNuGetResourcePersonalAccessToken(name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpNuGetResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttr(node, "personal_access_token", "pat"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: svcEpNuGetImportVerifyIgnore,
			},
		},
	})
}

func TestAccServiceEndpointNuGet_UnamePwd(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := svcEpNuGetResourceType + ".test"
	config := hclSvcEndpointNuGetResourceUnamePwd(name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpNuGetResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttr(node, "username", "uname"),
					resource.TestCheckResourceAttr(node, "password", "pwd"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: svcEpNuGetImportVerifyIgnore,
			},
		},
	})
}

// TestAccServiceEndpointNuGet_Update changes the authentication method, the
// feed URL, the description and the name in place, asserting each on read-back.
func TestAccServiceEndpointNuGet_Update(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"
	node := svcEpNuGetResourceType + ".test"
	first := hclSvcEndpointNuGetResourceApiKey(name)
	updated := hclSvcEndpointNuGetResourceUpdated(updatedName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpNuGetResourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttr(node, "api_key", "apikey"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "None"),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, updatedName),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "feed_url", svcEpNuGetSecondFeedURL),
					resource.TestCheckResourceAttr(node, "description", "updated description"),
					resource.TestCheckResourceAttr(node, "personal_access_token", "pat"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccServiceEndpointNuGet_RequiresImportErrorStep checks that creating a
// second endpoint with the name of an existing one is refused by the service.
func TestAccServiceEndpointNuGet_RequiresImportErrorStep(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := svcEpNuGetResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpNuGetResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointNuGetResourceApiKey(name),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
				),
			},
			{
				Config:      hclSvcEndpointNugGetResourceRequiresImport(name),
				ExpectError: regexp.MustCompile(`(?s)Error creating service endpoint.*already exists`),
			},
		},
	})
}

// TestAccServiceEndpointNuGet_AuthenticationRequired checks the config
// validators: no authentication, or two methods at once, is rejected at plan.
func TestAccServiceEndpointNuGet_AuthenticationRequired(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpNuGetResourceType),
		Steps: []resource.TestStep{
			{
				Config:      hclSvcEndpointNuGetResourceAuth(name, ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Missing Attribute Configuration.*Exactly one of these attributes`),
			},
			{
				Config:      hclSvcEndpointNuGetResourceAuth(name, "api_key = \"k\"\npersonal_access_token = \"t\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config:      hclSvcEndpointNuGetResourceAuth(name, "username = \"u\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)(Missing Attribute Configuration|Invalid Attribute Combination).*password`),
			},
		},
	})
}

// TestAccServiceEndpointNuGet_dataSource reads the endpoint by ID and by name.
func TestAccServiceEndpointNuGet_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := svcEpNuGetResourceType + ".test"
	dsByID := "data." + svcEpNuGetResourceType + ".by_id"
	dsByName := "data." + svcEpNuGetResourceType + ".by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpNuGetResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointNuGetResourceUnamePwd(name) + hclSvcEndpointNuGetDataSources(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "feed_url", svcEpNuGetFirstFeedURL),
					resource.TestCheckResourceAttr(dsByID, "description", name+"-description"),
					resource.TestCheckResourceAttr(dsByID, "username", "uname"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "feed_url", svcEpNuGetFirstFeedURL),
					resource.TestCheckResourceAttr(dsByName, "username", "uname"),
					resource.TestCheckResourceAttr(dsByName, "description", name+"-description"),
				),
			},
		},
	})
}

func hclSvcEndpointNuGetProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// hclSvcEndpointNuGetResourceAuth returns an endpoint in the shared project with
// the given authentication lines.
func hclSvcEndpointNuGetResourceAuth(name, authLines string) string {
	return hclSvcEndpointNuGetProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_nuget" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  feed_url              = %[3]q
  description           = "%[1]s-description"
  %[2]s
}
`, name, authLines, svcEpNuGetFirstFeedURL)
}

func hclSvcEndpointNuGetResourceApiKey(name string) string {
	return hclSvcEndpointNuGetResourceAuth(name, `api_key = "apikey"`)
}

func hclSvcEndpointNuGetResourcePersonalAccessToken(name string) string {
	return hclSvcEndpointNuGetResourceAuth(name, `personal_access_token = "pat"`)
}

func hclSvcEndpointNuGetResourceUnamePwd(name string) string {
	return hclSvcEndpointNuGetResourceAuth(name, "username = \"uname\"\n  password = \"pwd\"")
}

func hclSvcEndpointNuGetResourceUpdated(name string) string {
	return hclSvcEndpointNuGetProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_nuget" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  feed_url              = %[2]q
  description           = "updated description"
  personal_access_token = "pat"
}
`, name, svcEpNuGetSecondFeedURL)
}

func hclSvcEndpointNugGetResourceRequiresImport(name string) string {
	return hclSvcEndpointNuGetResourceApiKey(name) + `
resource "betterado_serviceendpoint_nuget" "import" {
  project_id            = betterado_serviceendpoint_nuget.test.project_id
  service_endpoint_name = betterado_serviceendpoint_nuget.test.service_endpoint_name
  description           = betterado_serviceendpoint_nuget.test.description
  api_key               = betterado_serviceendpoint_nuget.test.api_key
  feed_url              = betterado_serviceendpoint_nuget.test.feed_url
}
`
}

func hclSvcEndpointNuGetDataSources() string {
	return `
data "betterado_serviceendpoint_nuget" "by_id" {
  project_id          = betterado_serviceendpoint_nuget.test.project_id
  service_endpoint_id = betterado_serviceendpoint_nuget.test.id
}

data "betterado_serviceendpoint_nuget" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_nuget.test.service_endpoint_name
}
`
}
