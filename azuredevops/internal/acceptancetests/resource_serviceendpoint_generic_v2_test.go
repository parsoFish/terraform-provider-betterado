//go:build (all || resource_serviceendpoint_generic_v2) && !exclude_resource_serviceendpoint_generic_v2

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpGenericV2Type     = "betterado_serviceendpoint_generic_v2"
	svcEpGenericV2Node     = svcEpGenericV2Type + ".test"
	svcEpGenericV2Evidence = "acceptance-resource-serviceendpoint-generic-v2"
)

// checkSvcEpGenericV2Envelope asserts the server-computed fields every endpoint carries.
func checkSvcEpGenericV2Envelope(node string, shared bool) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(node, "owner", "library"),
		resource.TestCheckResourceAttr(node, "is_shared", fmt.Sprintf("%t", shared)),
		resource.TestCheckResourceAttrSet(node, "is_ready"),
		resource.TestCheckResourceAttrSet(node, "created_by.id"),
		resource.TestCheckResourceAttrSet(node, "created_by.display_name"),
	)
}

// Tests basic functionality of the Generic Service Endpoint V2 resource: apply with a non-default
// description and the server-computed fields, idempotency, and import.
func TestAccServiceEndpointGenericV2_Basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	serviceEndpointType := "github"
	config := hclSvcEpGenericV2Token(name, serviceEndpointType, "https://github.com", "Basic description")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(svcEpGenericV2Node, "project_id"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "name", name),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "description", "Basic description"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "type", serviceEndpointType),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "server_url", "https://github.com"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "authorization_parameters.AccessToken", "test-token"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "shared_project_ids.#", "0"),
					resource.TestCheckResourceAttrSet(svcEpGenericV2Node, "id"),
					checkSvcEpGenericV2Envelope(svcEpGenericV2Node, false),
					captureSvcEpEvidence(svcEpGenericV2Evidence, svcEpGenericV2Node),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            svcEpGenericV2Node,
				ImportState:             true,
				ImportStateIdFunc:       svcEpImportID(svcEpGenericV2Node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"authorization_parameters"},
			},
			{
				ResourceName:            svcEpGenericV2Node,
				ImportState:             true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(svcEpGenericV2Node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"authorization_parameters"},
			},
		},
	})
}

// Tests that the Generic Service Endpoint V2 can be renamed and updated with a different server_url
// and description.
func TestAccServiceEndpointGenericV2_Update(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := name + "-renamed"
	serviceEndpointType := "generic"
	initial := hclSvcEpGenericV2UsernamePasswordURL(name, serviceEndpointType, "https://first.example.com", "first description")
	updated := hclSvcEpGenericV2UsernamePasswordURL(renamed, serviceEndpointType, "https://second.example.com", "second description")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: initial,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "name", name),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "type", serviceEndpointType),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "server_url", "https://first.example.com"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "description", "first description"),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "name", renamed),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "type", serviceEndpointType),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "server_url", "https://second.example.com"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "description", "second description"),
					checkSvcEpGenericV2Envelope(svcEpGenericV2Node, false),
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

// Tests username/password authentication for Generic Service Endpoint V2: a non-secret parameter is
// read back from the service and an update of it is picked up; the password never comes back.
func TestAccServiceEndpointGenericV2_UsernamePassword(t *testing.T) {
	name := testutils.GenerateResourceName()
	serviceEndpointType := "generic"
	first := hclSvcEpGenericV2UsernamePassword(name, serviceEndpointType, "testuser", "testpass")
	second := hclSvcEpGenericV2UsernamePassword(name, serviceEndpointType, "otheruser", "otherpass")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "name", name),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "type", serviceEndpointType),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "authorization_parameters.username", "testuser"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "authorization_parameters.password", "testpass"),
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
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "authorization_parameters.username", "otheruser"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "authorization_parameters.password", "otherpass"),
				),
			},
			{
				Config:             second,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// the import adopts the parameters the service reports (the username) and leaves the secret out
				ResourceName:            svcEpGenericV2Node,
				ImportState:             true,
				ImportStateIdFunc:       svcEpImportID(svcEpGenericV2Node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"authorization_parameters"},
			},
		},
	})
}

// Tests the endpoint-specific data map (parameters): a non-default value is read back, an update
// changes it, and removing a key from the configuration removes it from the service.
func TestAccServiceEndpointGenericV2_Parameters(t *testing.T) {
	name := testutils.GenerateResourceName()
	first := hclSvcEpGenericV2Parameters(name, `{ region = "north", tier = "gold" }`)
	second := hclSvcEpGenericV2Parameters(name, `{ region = "south" }`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "parameters.%", "2"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "parameters.region", "north"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "parameters.tier", "gold"),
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
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "parameters.%", "1"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "parameters.region", "south"),
				),
			},
			{
				Config:             second,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            svcEpGenericV2Node,
				ImportState:             true,
				ImportStateIdFunc:       svcEpImportID(svcEpGenericV2Node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"authorization_parameters"},
			},
		},
	})
}

// Tests a server_url that is not http(s): other endpoint types use other URL schemes.
func TestAccServiceEndpointGenericV2_NonHTTPServerURL(t *testing.T) {
	name := testutils.GenerateResourceName()
	config := hclSvcEpGenericV2UsernamePasswordURL(name, "subversion", "svn://svn.example.com/repo", "Managed by Terraform")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "type", "subversion"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "server_url", "svn://svn.example.com/repo"),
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

// Tests shared_project_ids functionality for Generic Service Endpoint V2
func TestAccServiceEndpointGenericV2_SharedProjects(t *testing.T) {
	projectName2 := testutils.GenerateResourceName()
	name := testutils.GenerateResourceName()
	config := hclSvcEpGenericV2Shared(name, "generic", []string{"project2"}, projectName2)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(svcEpGenericV2Node, "project_id"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "name", name),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "type", "generic"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "shared_project_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(svcEpGenericV2Node, "shared_project_ids.*", "betterado_project.project2", "id"),
					checkSvcEpGenericV2Envelope(svcEpGenericV2Node, true),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            svcEpGenericV2Node,
				ImportState:             true,
				ImportStateIdFunc:       svcEpImportID(svcEpGenericV2Node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"authorization_parameters"},
			},
		},
	})
}

// Tests updating shared_project_ids for Generic Service Endpoint V2: add a project, then swap one.
func TestAccServiceEndpointGenericV2_SharedProjectsUpdate(t *testing.T) {
	projectName2 := testutils.GenerateResourceName()
	projectName3 := testutils.GenerateResourceName()
	name := testutils.GenerateResourceName()
	one := hclSvcEpGenericV2Shared(name, "generic", []string{"project2"}, projectName2, projectName3)
	both := hclSvcEpGenericV2Shared(name, "generic", []string{"project2", "project3"}, projectName2, projectName3)
	swapped := hclSvcEpGenericV2Shared(name, "generic", []string{"project3"}, projectName2, projectName3)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: one,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "shared_project_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(svcEpGenericV2Node, "shared_project_ids.*", "betterado_project.project2", "id"),
				),
			},
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "shared_project_ids.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(svcEpGenericV2Node, "shared_project_ids.*", "betterado_project.project2", "id"),
					resource.TestCheckTypeSetElemAttrPair(svcEpGenericV2Node, "shared_project_ids.*", "betterado_project.project3", "id"),
					checkSvcEpGenericV2Envelope(svcEpGenericV2Node, true),
				),
			},
			{
				Config:             both,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: swapped,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "shared_project_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(svcEpGenericV2Node, "shared_project_ids.*", "betterado_project.project3", "id"),
				),
			},
			{
				Config:             swapped,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// Tests removing all shared_project_ids for Generic Service Endpoint V2
func TestAccServiceEndpointGenericV2_SharedProjectsRemoveAll(t *testing.T) {
	projectName2 := testutils.GenerateResourceName()
	name := testutils.GenerateResourceName()
	shared := hclSvcEpGenericV2Shared(name, "generic", []string{"project2"}, projectName2)
	// the project stays; only the sharing goes
	unshared := hclSvcEpGenericV2Shared(name, "generic", nil, projectName2)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config: shared,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "name", name),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "shared_project_ids.#", "1"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "is_shared", "true"),
				),
			},
			{
				Config: unshared,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "name", name),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "shared_project_ids.#", "0"),
					resource.TestCheckResourceAttr(svcEpGenericV2Node, "is_shared", "false"),
				),
			},
			{
				Config:             unshared,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// Tests resource validation for type in Generic Service Endpoint V2
func TestAccServiceEndpointGenericV2_ValidateServiceEndpointType(t *testing.T) {
	name := testutils.GenerateResourceName()
	serviceEndpointType := "invalidtype" // the service rejects an unknown type

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericV2Type),
		Steps: []resource.TestStep{
			{
				Config:      hclSvcEpGenericV2Token(name, serviceEndpointType, "https://github.com", "Managed by Terraform"),
				ExpectError: regexp.MustCompile(fmt.Sprintf("(?s)Unable to find service connection type\\s+'%s'", serviceEndpointType)),
			},
		},
	})
}

// Tests that shared_project_ids rejects the owning project at plan time.
func TestAccServiceEndpointGenericV2_SharedProjectsRejectsOwner(t *testing.T) {
	name := testutils.GenerateResourceName()
	config := hclSvcEpGenericV2Shared(name, "generic", []string{"owner"}, "")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)must not be listed in\s+shared_project_ids`),
			},
		},
	})
}

// hclSvcEpGenericV2Fixture looks up the shared fixture project.
func hclSvcEpGenericV2Fixture() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}
`, SharedFixtureProjectName)
}

// hclSvcEpGenericV2Token returns HCL for a token endpoint in the shared fixture project.
func hclSvcEpGenericV2Token(name, endpointType, serverURL, description string) string {
	return hclSvcEpGenericV2Fixture() + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic_v2" "test" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = %[2]q
  type        = %[3]q
  server_url  = %[4]q

  authorization_scheme = "Token"
  authorization_parameters = {
    AccessToken = "test-token"
  }
}
`, name, description, endpointType, serverURL)
}

// hclSvcEpGenericV2UsernamePassword returns HCL for a username/password endpoint.
func hclSvcEpGenericV2UsernamePassword(name, endpointType, username, password string) string {
	return hclSvcEpGenericV2Fixture() + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic_v2" "test" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = "Managed by Terraform"
  type        = %[2]q
  server_url  = "https://example.com"

  authorization_scheme = "UsernamePassword"
  authorization_parameters = {
    username = %[3]q
    password = %[4]q
  }
}
`, name, endpointType, username, password)
}

// hclSvcEpGenericV2UsernamePasswordURL returns HCL for a username/password endpoint with the given
// URL and description.
func hclSvcEpGenericV2UsernamePasswordURL(name, endpointType, serverURL, description string) string {
	return hclSvcEpGenericV2Fixture() + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic_v2" "test" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = %[4]q
  type        = %[2]q
  server_url  = %[3]q

  authorization_scheme = "UsernamePassword"
  authorization_parameters = {
    username = "svnuser"
    password = "svnpass"
  }
}
`, name, endpointType, serverURL, description)
}

// hclSvcEpGenericV2Parameters returns HCL for a username/password endpoint with the given data map.
func hclSvcEpGenericV2Parameters(name, parameters string) string {
	return hclSvcEpGenericV2Fixture() + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic_v2" "test" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = "Managed by Terraform"
  type        = "generic"
  server_url  = "https://example.com"
  parameters  = %[2]s

  authorization_scheme = "UsernamePassword"
  authorization_parameters = {
    username = "test-user"
    password = "test-password"
  }
}
`, name, parameters)
}

// hclSvcEpGenericV2Shared returns HCL for an endpoint in the shared fixture project that is shared
// with the named projects. extraProjects are created as betterado_project.project2, project3, ...
// in order; "owner" in shared stands for the fixture project itself.
func hclSvcEpGenericV2Shared(name, endpointType string, shared []string, extraProjects ...string) string {
	hcl := hclSvcEpGenericV2Fixture()
	for i, projectName := range extraProjects {
		if projectName == "" {
			continue
		}
		hcl += fmt.Sprintf(`
resource "betterado_project" "project%[1]d" {
  name               = %[2]q
  description        = "%[2]s-description"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}
`, i+2, projectName)
	}
	refs := ""
	for _, s := range shared {
		ref := "betterado_project." + s + ".id"
		if s == "owner" {
			ref = "data.betterado_project.fixture.id"
		}
		refs += "    " + ref + ",\n"
	}
	sharedHCL := ""
	if refs != "" {
		sharedHCL = "\n  shared_project_ids = [\n" + refs + "  ]\n"
	}
	return hcl + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic_v2" "test" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = "Managed by Terraform"
  type        = %[2]q
  server_url  = "https://example.com"
%[3]s
  authorization_scheme = "UsernamePassword"
  authorization_parameters = {
    username = "test-user"
    password = "test-password"
  }
}
`, name, endpointType, sharedHCL)
}
