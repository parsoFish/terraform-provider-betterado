//go:build all || resource_serviceendpoint_gitlab || resource_serviceendpoint_incomingwebhook || resource_serviceendpoint_jenkins

package acceptancetests

import "fmt"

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
