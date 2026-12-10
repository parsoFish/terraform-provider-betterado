//go:build all || resource_serviceendpoint_chef || resource_serviceendpoint_dockerhost || resource_serviceendpoint_github_enterprise_cloud || resource_serviceendpoint_oauth_configuration || resource_serviceendpoint_oci_terraform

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthconfiguration"
)

// Helpers of the Chef, Docker Host, GitHub Enterprise Cloud, OAuth
// configuration and OCI for Terraform service endpoint acceptance tests.

// se28CheckEndpointGone verifies that every service endpoint of the given type
// in the state is gone, waiting for the service to stop returning a deleted
// object.
func se28CheckEndpointGone(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("se28CheckEndpointGone: build client: %w", err)
		}
		for key, res := range s.RootModule().Resources {
			// Data sources of the same type are in the state too and carry no endpoint ID.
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

// se28CaptureEndpointEvidence performs a live GET of the service endpoint
// behind the node and stores the response as live evidence under the label.
// Best effort: evidence that cannot be captured never fails a test.
func se28CaptureEndpointEvidence(label, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, found := s.RootModule().Resources[tfNode]
		if !found {
			return nil
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(context.Background(),
			serviceendpoint.GetServiceEndpointDetailsArgs{EndpointId: &id, Project: &projectID})
		if err != nil || ep == nil {
			return nil
		}
		endpointURL := fmt.Sprintf("%s/%s/_apis/serviceendpoint/endpoints/%s?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, id)
		_ = testutils.CaptureLiveEvidence(label, endpointURL, ep)
		return nil
	}
}

// se28EndpointImportID returns "<project_id>/<service_endpoint_id>" for the node.
func se28EndpointImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// se28EndpointImportIDByProjectName returns "<project name>/<service_endpoint_id>"
// for an endpoint in the shared fixture project.
func se28EndpointImportIDByProjectName(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return SharedFixtureProjectName + "/" + res.Primary.ID, nil
	}
}

// se28RequireEndpointType skips the test unless the organisation's service
// endpoint catalogue serves the type. Some types exist only once a marketplace
// extension is installed; installing one is an organisation-level change the
// tests never make.
func se28RequireEndpointType(t *testing.T, endpointType string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("se28RequireEndpointType: build client: %v", err)
	}
	types, err := clients.ServiceEndpointClient.GetServiceEndpointTypes(context.Background(), serviceendpoint.GetServiceEndpointTypesArgs{})
	if err != nil {
		t.Fatalf("se28RequireEndpointType: list endpoint types: %v", err)
	}
	if types != nil {
		for _, st := range *types {
			if st.Name != nil && *st.Name == endpointType {
				return
			}
		}
	}
	t.Skipf("endpoint type %q is not served by this organisation (it is contributed by a marketplace extension that is not installed)", endpointType)
}

// se28CheckOAuthConfigurationGone verifies that every OAuth configuration of
// the given resource type in the state is gone, waiting for the service to
// stop returning a deleted object.
func se28CheckOAuthConfigurationGone(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("se28CheckOAuthConfigurationGone: build client: %w", err)
		}
		for key, res := range s.RootModule().Resources {
			if res.Type != resourceType || strings.HasPrefix(key, "data.") {
				continue
			}
			id, err := uuid.Parse(res.Primary.ID)
			if err != nil {
				return fmt.Errorf("invalid OAuth configuration ID %q: %w", res.Primary.ID, err)
			}
			if err := testutils.EventuallyGone(func() error {
				cfg, err := clients.OAuthConfigurationClient.GetOAuthConfiguration(context.Background(),
					oauthconfiguration.GetOAuthConfigurationArgs{ConfigurationId: &id})
				if err != nil {
					if utils.ResponseWasNotFound(err) {
						return nil
					}
					return fmt.Errorf("checking OAuth configuration %s: %w", id, err)
				}
				if cfg != nil && cfg.Id != nil {
					return fmt.Errorf("OAuth configuration %s still exists after destroy", id)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
}

// se28CaptureOAuthConfigurationEvidence performs a live GET of the OAuth
// configuration behind the node and stores the response as live evidence under
// the label. Best effort: evidence that cannot be captured never fails a test.
func se28CaptureOAuthConfigurationEvidence(label, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, found := s.RootModule().Resources[tfNode]
		if !found {
			return nil
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		cfg, err := clients.OAuthConfigurationClient.GetOAuthConfiguration(context.Background(),
			oauthconfiguration.GetOAuthConfigurationArgs{ConfigurationId: &id})
		if err != nil || cfg == nil {
			return nil
		}
		configURL := fmt.Sprintf("%s/_apis/serviceendpoint/oauthconfiguration/%s?api-version=7.1-preview.1", os.Getenv("AZDO_ORG_SERVICE_URL"), id)
		_ = testutils.CaptureLiveEvidence(label, configURL, cfg)
		return nil
	}
}
