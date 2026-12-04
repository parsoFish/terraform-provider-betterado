//go:build all || resource_serviceendpoint_python_download || resource_serviceendpoint_python_upload || resource_serviceendpoint_subversion || data_serviceendpoint_python_download || data_serviceendpoint_python_upload || data_serviceendpoint_subversion

package acceptancetests

import (
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// Helpers shared by the Python download, Python upload and Subversion service
// endpoint acceptance tests.

// checkSvcEpFeedRepoAPI reads the endpoint behind a resource node from the API
// and runs the given assertions on it, so a value is checked where the service
// holds it and not only in state.
func checkSvcEpFeedRepoAPI(tfNode string, assert func(ep *serviceendpoint.ServiceEndpoint) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, ep, ok := fetchSvcEpForEvidence(s, tfNode)
		if !ok {
			return fmt.Errorf("could not read the service endpoint behind %s from the API", tfNode)
		}
		return assert(ep)
	}
}

// svcEpFeedRepoWant compares one value of an endpoint with the expected one.
func svcEpFeedRepoWant(what, got, want string) error {
	if got != want {
		return fmt.Errorf("the API holds %s %q, want %q", what, got, want)
	}
	return nil
}

// svcEpFeedRepoAuthScheme returns the scheme of an endpoint's authorization.
func svcEpFeedRepoAuthScheme(ep *serviceendpoint.ServiceEndpoint) string {
	if ep.Authorization == nil || ep.Authorization.Scheme == nil {
		return ""
	}
	return *ep.Authorization.Scheme
}

// svcEpFeedRepoAuthParam returns an authorization parameter of an endpoint.
func svcEpFeedRepoAuthParam(ep *serviceendpoint.ServiceEndpoint, key string) string {
	if ep.Authorization == nil || ep.Authorization.Parameters == nil {
		return ""
	}
	return (*ep.Authorization.Parameters)[key]
}

// svcEpFeedRepoData returns a data entry of an endpoint.
func svcEpFeedRepoData(ep *serviceendpoint.ServiceEndpoint, key string) string {
	if ep.Data == nil {
		return ""
	}
	return (*ep.Data)[key]
}

// svcEpFeedRepoType returns the endpoint type, empty when the API sent none.
func svcEpFeedRepoType(ep *serviceendpoint.ServiceEndpoint) string {
	if ep.Type == nil {
		return ""
	}
	return *ep.Type
}

// regexpSvcEpCredentialRule matches the plan errors of the credential rules:
// exactly one of a username and a personal access token, and a username only
// with its password.
var regexpSvcEpCredentialRule = regexp.MustCompile(`(?s)(Invalid Attribute Combination|Missing Attribute Configuration)`)

// hclSvcEpPythonDownload returns HCL for a Python download endpoint in the
// shared fixture project; credentials is spliced in as attribute lines.
func hclSvcEpPythonDownload(name, url, description, credentials string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_serviceendpoint_python_download" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  url                   = %[2]q
  description           = %[3]q
  %[4]s
}
`, name, url, description, credentials, SharedFixtureProjectName)
}

// hclSvcEpPythonUpload returns HCL for a Python upload endpoint in the
// shared fixture project; credentials is spliced in as attribute lines.
func hclSvcEpPythonUpload(name, url, description, repository, credentials string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[6]q
}

resource "betterado_serviceendpoint_python_upload" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  url                   = %[2]q
  description           = %[3]q
  repository_name       = %[4]q
  %[5]s
}
`, name, url, description, repository, credentials, SharedFixtureProjectName)
}

// hclSvcEpSubversion returns HCL for a Subversion endpoint in the shared
// fixture project with every optional attribute set.
func hclSvcEpSubversion(name, url, description string, acceptUntrusted bool, realm, username string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[7]q
}

resource "betterado_serviceendpoint_subversion" "test" {
  project_id             = data.betterado_project.test.id
  service_endpoint_name  = %[1]q
  url                    = %[2]q
  description            = %[3]q
  accept_untrusted_certs = %[4]t
  realm_name             = %[5]q
  username               = %[6]q
  password               = "not-a-real-password"
}
`, name, url, description, acceptUntrusted, realm, username, SharedFixtureProjectName)
}
