//go:build all || resource_serviceendpoint_appcenter || resource_serviceendpoint_aws_terraform || resource_serviceendpoint_azure_classic || resource_serviceendpoint_azuredevops_workload_identity || resource_serviceendpoint_cargo

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// hclSvcEp27SharedProject returns HCL that looks up the shared fixture project
// as data.betterado_project.test. The organisation is at its project cap, and
// a service endpoint needs a project, not a fresh one.
func hclSvcEp27SharedProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// requireSvcEp27EndpointType skips the test unless the organisation's endpoint
// type catalogue serves the type. Some types are contributed by a marketplace
// extension; installing one is an organisation-level change the tests never
// make, so such a test runs only where the extension is already installed.
func requireSvcEp27EndpointType(t *testing.T, endpointType string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("requireSvcEp27EndpointType: build client: %v", err)
	}
	types, err := clients.ServiceEndpointClient.GetServiceEndpointTypes(context.Background(),
		serviceendpoint.GetServiceEndpointTypesArgs{Type: &endpointType})
	if err != nil {
		t.Fatalf("requireSvcEp27EndpointType: reading the endpoint type catalogue: %v", err)
	}
	if types != nil {
		for _, served := range *types {
			if served.Name != nil && *served.Name == endpointType {
				return
			}
		}
	}
	t.Skipf("endpoint type %q is not served by this organisation (it is contributed by a marketplace extension that is not installed)", endpointType)
}
