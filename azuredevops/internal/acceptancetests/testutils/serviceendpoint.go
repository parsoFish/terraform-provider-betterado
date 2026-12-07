package testutils

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// CheckServiceEndpointExistsWithName verifies that a service endpoint of a particular type exists in the state,
// and that it has the expected name when compared against the data in Azure DevOps.
func CheckServiceEndpointExistsWithName(tfNode string, expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		resourceState, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("Did not find a service endpoint in the state")
		}

		serviceEndpoint, err := getSvcEndpointFromState(resourceState)
		if err != nil {
			return err
		}

		if *serviceEndpoint.Name != expectedName {
			return fmt.Errorf("Service Endpoint has Name=%s, but expected Name=%s", *serviceEndpoint.Name, expectedName)
		}

		return nil
	}
}

// CheckServiceEndpointDestroyed verifies that all service endpoints of the given type in the state are destroyed.
// This will be invoked *after* terraform destroys the resource but *before* the state is wiped clean.
//
// With the project pool off a lookup that succeeds means the endpoint exists, whatever it returns. With the pool
// on, the project is released to the standing range instead of deleted, so it still exists and the service
// answers a lookup of a deleted endpoint in it with 200 and a null body: the SDK returns a non-nil, empty
// ServiceEndpoint and no error (third_party/.../serviceendpoint/client.go, GetServiceEndpointDetails). An
// endpoint without an Id counts as gone then, and the lookup is retried for the service's own lag.
func CheckServiceEndpointDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, resource := range s.RootModule().Resources {
			if resource.Type != resourceType {
				continue
			}
			lookup := func() (*serviceendpoint.ServiceEndpoint, error) { return getSvcEndpointFromState(resource) }
			if !ProjectPoolEnabled() {
				if err := serviceEndpointStillExists(false, lookup); err != nil {
					return err
				}
				continue
			}
			if err := EventuallyGone(func() error { return serviceEndpointStillExists(true, lookup) }); err != nil {
				return err
			}
		}

		return nil
	}
}

// serviceEndpointStillExists returns an error while the endpoint looked up still exists: a lookup that fails
// means it is gone; one that succeeds means it exists, except with the pool on when it answers with no
// endpoint or one without an Id (see CheckServiceEndpointDestroyed).
func serviceEndpointStillExists(poolOn bool, lookup func() (*serviceendpoint.ServiceEndpoint, error)) error {
	ep, err := lookup()
	if err != nil {
		return nil //nolint:nilerr // a lookup that fails means the endpoint is gone
	}
	if poolOn && (ep == nil || ep.Id == nil) {
		return nil
	}
	return fmt.Errorf("Unexpectedly found a service endpoint that should have been deleted")
}

// given a resource from the state, return a service endpoint (and error)
func getSvcEndpointFromState(resource *terraform.ResourceState) (*serviceendpoint.ServiceEndpoint, error) {
	serviceEndpointDefID, err := uuid.Parse(resource.Primary.ID)
	if err != nil {
		return nil, err
	}

	projectID := resource.Primary.Attributes["project_id"]
	clients := GetProvider().Meta().(*client.AggregatedClient)
	return clients.ServiceEndpointClient.GetServiceEndpointDetails(clients.Ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		Project:    &projectID,
		EndpointId: &serviceEndpointDefID,
	})
}
