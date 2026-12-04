package acceptancetests

import "fmt"

// hclSvcEndpoint23SharedProject returns HCL that looks up the shared fixture
// project as data.betterado_project.project. The organisation is at its
// project cap, and a service endpoint needs a project, not a fresh one.
func hclSvcEndpoint23SharedProject() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}`, SharedFixtureProjectName)
}
