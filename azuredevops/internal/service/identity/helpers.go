// Package identity provides Azure DevOps Identity API data sources.
// This file contains the identity group helper functions.
package identity

import (
	"fmt"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// ---------------------------------------------------------------------------
// Identity group helpers
// ---------------------------------------------------------------------------

// getIdentityGroupsWithProjectID fetches all identity groups for the given project ID.
func getIdentityGroupsWithProjectID(clients *client.AggregatedClient, projectID string) ([]identity.Identity, error) {
	response, err := clients.IdentityClient.ListGroups(clients.Ctx, identity.ListGroupsArgs{
		ScopeIds: &projectID,
	})
	if err != nil {
		return nil, fmt.Errorf("Getting groups: %v", err)
	}
	return *response, nil
}

// selectIdentityGroup finds the first group whose ProviderDisplayName case-insensitively
// matches groupName.
func selectIdentityGroup(groups *[]identity.Identity, groupName string) *identity.Identity {
	for _, group := range *groups {
		if group.ProviderDisplayName != nil && strings.EqualFold(*group.ProviderDisplayName, groupName) {
			return &group
		}
	}
	return nil
}
