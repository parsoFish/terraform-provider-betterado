//go:build all || resource_location_service_definition || data_location_service_definition

package acceptancetests

import (
	"context"
	"os"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// locationServiceDefinitionString is the text of an optional API string.
func locationServiceDefinitionString(got *string) string {
	if got == nil {
		return ""
	}
	return *got
}

// locationServiceDefinitionPlatformDefinition returns a definition the platform
// holds for an API route (one that reports its versions), found at run time.
func locationServiceDefinitionPlatformDefinition(t *testing.T) location.ServiceDefinition {
	t.Helper()
	c, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	serviceType := "Test"
	defs, err := c.LocationClient.GetServiceDefinitions(context.Background(), location.GetServiceDefinitionsArgs{ServiceType: &serviceType})
	if err != nil {
		t.Fatalf("listing the service definitions of type %q: %v", serviceType, err)
	}
	if defs != nil {
		for _, d := range *defs {
			if d.Identifier != nil && d.ServiceType != nil && d.MaxVersion != nil && d.MinVersion != nil &&
				d.ReleasedVersion != nil && d.ResourceVersion != nil {
				return d
			}
		}
	}
	t.Fatalf("no service definition of type %q reports its versions", serviceType)
	return location.ServiceDefinition{}
}
