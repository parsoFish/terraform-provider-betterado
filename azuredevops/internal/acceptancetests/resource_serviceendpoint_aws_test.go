//go:build (all || resource_serviceendpoint_aws) && !exclude_resource_serviceendpoint_aws

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointAws_basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_aws"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAwsResource(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "access_key_id", "0000"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "secret_access_key", "secretkey"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "use_oidc", "false"),
				),
			},
		},
	})
}

func TestAccServiceEndpointAws_complete(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	sessionToken := "foobar"
	rta := "rta"
	rsn := "rsn"
	externalId := "external_id"

	resourceType := "betterado_serviceendpoint_aws"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAwsResourceComplete(serviceEndpointName, description, sessionToken, rta, rsn, externalId),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "access_key_id", "0000"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "secret_access_key", "secretkey"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "session_token", "foobar"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "role_to_assume", rta),
					resource.TestCheckResourceAttr(tfSvcEpNode, "role_session_name", rsn),
					resource.TestCheckResourceAttr(tfSvcEpNode, "external_id", externalId),
					resource.TestCheckResourceAttr(tfSvcEpNode, "use_oidc", "false"),
				),
			},
		},
	})
}

func TestAccServiceEndpointAws_update(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_aws"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAwsResource(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointAwsResourceUpdate(serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointAws_oidc(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_aws"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAwsResourceOidc(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "access_key_id", "0000"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "secret_access_key", "secretkey"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "use_oidc", "true"),
				),
			},
		},
	})
}

func TestAccServiceEndpointAws_requiresImportErrorStep(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_aws"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAwsResource(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointAwsResourceRequiresImport(serviceEndpointName),
				ExpectError: svcEpAwsDuplicateNameError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointAwsResource(serviceEndpointName string) string {
	return hclSvcEndpointAwsResourceUpdate(serviceEndpointName, "description")
}

func hclSvcEndpointAwsResourceUpdate(serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}
resource "betterado_serviceendpoint_aws" "test" {
  project_id            = data.betterado_project.project.id
  access_key_id         = "0000"
  secret_access_key     = "secretkey"
  service_endpoint_name = "%s"
  description           = "%s"
  use_oidc              = false
}`, SharedFixtureProjectName, serviceEndpointName, description)
}

func hclSvcEndpointAwsResourceComplete(serviceEndpointName string, description string, sessionToken string, rta string, rsn string, externalId string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}
resource "betterado_serviceendpoint_aws" "test" {
  project_id            = data.betterado_project.project.id
  access_key_id         = "0000"
  secret_access_key     = "secretkey"
  service_endpoint_name = "%s"
  description           = "%s"

  session_token     = "%s"
  role_to_assume    = "%s"
  role_session_name = "%s"
  external_id       = "%s"
  use_oidc          = false
}`, SharedFixtureProjectName, serviceEndpointName, description, sessionToken, rta, rsn, externalId)
}

func hclSvcEndpointAwsResourceOidc(serviceEndpointName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}
resource "betterado_serviceendpoint_aws" "test" {
  project_id            = data.betterado_project.project.id
  access_key_id         = "0000"
  secret_access_key     = "secretkey"
  service_endpoint_name = "%s"
  use_oidc              = true
}`, SharedFixtureProjectName, serviceEndpointName)
}

func hclSvcEndpointAwsResourceRequiresImport(serviceEndpointName string) string {
	template := hclSvcEndpointAwsResource(serviceEndpointName)
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_aws" "import" {
  project_id            = betterado_serviceendpoint_aws.test.project_id
  access_key_id         = "0000"
  secret_access_key     = "secretkey"
  service_endpoint_name = betterado_serviceendpoint_aws.test.service_endpoint_name
  description           = betterado_serviceendpoint_aws.test.description
  use_oidc              = betterado_serviceendpoint_aws.test.use_oidc
}
`, template)
}

// TestAccServiceEndpointAws_importAndDataSource covers import and the
// betterado_serviceendpoint_aws data source in the shared fixture project:
// apply with non-default values, idempotency, update, the data source by ID and
// by name, then import by project ID and by project name (the secret access key
// and session token are write-only).
func TestAccServiceEndpointAws_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_aws"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointAwsShared(name, "first", false)
	updated := hclSvcEndpointAwsShared(updatedName, "second", true) + hclSvcEndpointAwsDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "access_key_id", "AKIAFIRSTEXAMPLE"),
					resource.TestCheckResourceAttr(node, "role_to_assume", "arn:aws:iam::123456789012:role/first"),
					resource.TestCheckResourceAttr(node, "role_session_name", "first-session"),
					resource.TestCheckResourceAttr(node, "external_id", "first-external"),
					resource.TestCheckResourceAttr(node, "use_oidc", "false"),
					captureSvcEpEvidence("acceptance-resource-aws", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "access_key_id", "AKIASECONDEXAMPLE"),
					resource.TestCheckResourceAttr(node, "role_to_assume", "arn:aws:iam::123456789012:role/second"),
					resource.TestCheckResourceAttr(node, "role_session_name", "second-session"),
					resource.TestCheckResourceAttr(node, "external_id", "second-external"),
					resource.TestCheckResourceAttr(node, "use_oidc", "true"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "access_key_id", "AKIASECONDEXAMPLE"),
					resource.TestCheckResourceAttr(dsByID, "role_to_assume", "arn:aws:iam::123456789012:role/second"),
					resource.TestCheckResourceAttr(dsByID, "role_session_name", "second-session"),
					resource.TestCheckResourceAttr(dsByID, "external_id", "second-external"),
					resource.TestCheckResourceAttr(dsByID, "use_oidc", "true"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "role_session_name", "second-session"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"secret_access_key", "session_token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"secret_access_key", "session_token"},
			},
		},
	})
}

// hclSvcEndpointAwsShared returns HCL for an AWS endpoint in the shared fixture
// project; prefix varies every value that can be updated.
func hclSvcEndpointAwsShared(serviceEndpointName, prefix string, useOIDC bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_aws" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  access_key_id         = "AKIA%[5]sEXAMPLE"
  secret_access_key     = "not-a-real-secret"
  session_token         = "not-a-real-token"
  role_to_assume        = "arn:aws:iam::123456789012:role/%[2]s"
  role_session_name     = "%[2]s-session"
  external_id           = "%[2]s-external"
  use_oidc              = %[4]t
}
`, serviceEndpointName, prefix, SharedFixtureProjectName, useOIDC, strings.ToUpper(prefix))
}

func hclSvcEndpointAwsDataSources() string {
	return `
data "betterado_serviceendpoint_aws" "by_id" {
  project_id          = betterado_serviceendpoint_aws.test.project_id
  service_endpoint_id = betterado_serviceendpoint_aws.test.id
}

data "betterado_serviceendpoint_aws" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_aws.test.service_endpoint_name
}
`
}

// svcEpAwsDuplicateNameError matches the service's refusal to create a second endpoint with
// the name of an existing one: an AWS endpoint that is already managed must
// be imported, not created again.
func svcEpAwsDuplicateNameError(serviceEndpointName string) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf("Service connection with name %s already exists", regexp.QuoteMeta(serviceEndpointName)))
}
