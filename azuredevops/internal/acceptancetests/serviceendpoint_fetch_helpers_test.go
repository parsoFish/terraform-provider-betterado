//go:build all || resource_serviceendpoint_github_enterprise || resource_serviceendpoint_python_download || resource_serviceendpoint_python_upload || resource_serviceendpoint_subversion || data_serviceendpoint_python_download || data_serviceendpoint_python_upload || data_serviceendpoint_subversion || resource_serviceendpoint_snyk || resource_serviceendpoint_sonarcloud

package acceptancetests

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// fetchSvcEp reads the endpoint behind a resource node from the API; ok is false
// when any step is unavailable.
func fetchSvcEp(s *terraform.State, tfNode string) (*serviceendpoint.ServiceEndpoint, bool) {
	res, found := s.RootModule().Resources[tfNode]
	if !found {
		return nil, false
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, false
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, false
	}
	projectID := res.Primary.Attributes["project_id"]
	ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(context.Background(),
		serviceendpoint.GetServiceEndpointDetailsArgs{EndpointId: &id, Project: &projectID})
	if err != nil || ep == nil {
		return nil, false
	}
	return ep, true
}
