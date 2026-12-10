package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Helpers shared by the generic, Checkmarx SCA and Dynamics Lifecycle Services
// service endpoint acceptance tests.

// requireSvcEpExtensionEnv skips the test unless the environment variable is
// set. Some endpoint types only exist in an organisation once a marketplace
// extension is installed; installing one is an organisation-level change the
// tests never make, so such a test runs only where the operator confirms the
// extension is present.
func requireSvcEpExtensionEnv(t *testing.T, envVar, endpointType string) {
	t.Helper()
	if os.Getenv(envVar) == "" {
		t.Skipf("endpoint type %q is contributed by a marketplace extension; %s not set", endpointType, envVar)
	}
}

// checkSvcEpGoneEventually verifies that every service endpoint of the given
// type in the state is gone, waiting for the service to stop returning a
// deleted object.
func checkSvcEpGoneEventually(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkSvcEpGoneEventually: build client: %w", err)
		}
		for key, res := range s.RootModule().Resources {
			// Data sources of the same type are in the state too and carry no ID.
			if res.Type != resourceType || strings.HasPrefix(key, "data.") {
				continue
			}
			id, err := uuid.Parse(res.Primary.ID)
			if err != nil {
				return fmt.Errorf("invalid service endpoint ID %q: %w", res.Primary.ID, err)
			}
			projectID := res.Primary.Attributes["project_id"]
			if err := testutils.EventuallyGone(func() error {
				ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(context.Background(),
					serviceendpoint.GetServiceEndpointDetailsArgs{EndpointId: &id, Project: &projectID})
				if err != nil {
					if utils.ResponseWasNotFound(err) {
						return nil
					}
					return fmt.Errorf("checking service endpoint %s: %w", id, err)
				}
				if ep != nil && ep.Id != nil {
					return fmt.Errorf("service endpoint %s still exists after destroy", id)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
}

// captureSvcEpEvidence performs a live GET of the service endpoint and stores
// the response as live evidence under the given label. Best effort: when the
// endpoint cannot be read the evidence is skipped and the test is not failed.
func captureSvcEpEvidence(label, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if id, ep, ok := fetchSvcEpForEvidence(s, tfNode); ok {
			endpointURL := fmt.Sprintf("%s/_apis/serviceendpoint/endpoints/%s?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), id)
			_ = testutils.CaptureLiveEvidence(label, endpointURL, ep)
		}
		return nil
	}
}

// fetchSvcEpForEvidence reads the endpoint behind a resource node; ok is false
// when any step is unavailable.
func fetchSvcEpForEvidence(s *terraform.State, tfNode string) (uuid.UUID, *serviceendpoint.ServiceEndpoint, bool) {
	res, found := s.RootModule().Resources[tfNode]
	if !found {
		return uuid.Nil, nil, false
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return uuid.Nil, nil, false
	}
	clients, err := getDirectClient()
	if err != nil {
		return uuid.Nil, nil, false
	}
	projectID := res.Primary.Attributes["project_id"]
	ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(context.Background(),
		serviceendpoint.GetServiceEndpointDetailsArgs{EndpointId: &id, Project: &projectID})
	if err != nil || ep == nil {
		return uuid.Nil, nil, false
	}
	return id, ep, true
}

// svcEpImportID returns "<project_id>/<service_endpoint_id>" for the node.
func svcEpImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// svcEpImportIDByProjectName returns "<project name>/<service_endpoint_id>"
// for an endpoint in the shared fixture project.
func svcEpImportIDByProjectName(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return SharedFixtureProjectName + "/" + res.Primary.ID, nil
	}
}
