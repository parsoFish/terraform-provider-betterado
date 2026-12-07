// Package identity provides Azure DevOps Identity API data sources.
// This file contains the identity group helper functions.
package identity

import (
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
)

// ---------------------------------------------------------------------------
// Identity group helpers
// ---------------------------------------------------------------------------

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
