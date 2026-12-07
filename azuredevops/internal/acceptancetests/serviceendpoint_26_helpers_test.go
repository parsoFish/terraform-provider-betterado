//go:build all || resource_serviceendpoint_gitlab || resource_serviceendpoint_incomingwebhook || resource_serviceendpoint_jenkins

package acceptancetests

import (
	"fmt"
	"regexp"
)

// hclSvcEndpoint26SharedProject returns HCL that looks up the shared fixture
// project under the given local name. The GitLab, Incoming WebHook and Jenkins
// service endpoint tests add their endpoints to that project instead of
// creating one per test: the organisation caps the number of projects.
func hclSvcEndpoint26SharedProject(localName string) string {
	return fmt.Sprintf(`
data "betterado_project" %q {
  name = %q
}
`, localName, SharedFixtureProjectName)
}

// svcEndpoint26RequiresImportError matches the error the framework resources
// return when an endpoint of that name already exists. The service's message
// is wrapped across lines in the diagnostic, so whitespace is matched loosely.
func svcEndpoint26RequiresImportError(serviceEndpointName string) *regexp.Regexp {
	return regexp.MustCompile(`Service\s+connection\s+with\s+name\s+` + regexp.QuoteMeta(serviceEndpointName) + `\s+already\s+exists`)
}
