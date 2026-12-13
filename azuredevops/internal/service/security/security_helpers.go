package security

// security_helpers.go holds shared helper functions used by the framework
// implementation of betterado_security_permissions.

import (
	"context"
	"errors"
	"fmt"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// errSecurityIdentityNotFound marks the one resolution failure that means the
// principal no longer exists: the service answered, and has no such identity.
// Every other failure (network, 401/403, 5xx, an inactive identity) is a real
// error the caller must surface.
var errSecurityIdentityNotFound = errors.New("identity not found")

// resolveIdentityDescriptor resolves an AAD / VSIDS subject descriptor to a
// legacy identity descriptor string required by the Security REST API.
func resolveIdentityDescriptor(ctx context.Context, clients *client.AggregatedClient, subjectDescriptor string) (string, error) {
	identities, err := clients.IdentityClient.ReadIdentities(ctx, identity.ReadIdentitiesArgs{
		SubjectDescriptors: &subjectDescriptor,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return "", fmt.Errorf("%w: reading identity for subject descriptor '%s': %v", errSecurityIdentityNotFound, subjectDescriptor, err)
		}
		return "", fmt.Errorf("reading identity for subject descriptor '%s': %w", subjectDescriptor, err)
	}

	if identities == nil || len(*identities) == 0 {
		return "", fmt.Errorf("%w: no identity found for subject descriptor '%s'", errSecurityIdentityNotFound, subjectDescriptor)
	}

	id := (*identities)[0]
	if id.Descriptor == nil {
		return "", fmt.Errorf("identity descriptor is nil for subject descriptor '%s'", subjectDescriptor)
	}

	// Check if identity is active
	if id.IsActive != nil && !*id.IsActive {
		return "", fmt.Errorf("identity for subject descriptor '%s' is not active", subjectDescriptor)
	}

	return *id.Descriptor, nil
}
