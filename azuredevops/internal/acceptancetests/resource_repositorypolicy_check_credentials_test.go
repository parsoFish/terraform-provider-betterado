package acceptancetests

import "testing"

// TestAccRepositoryPolicyCheckCredentials_attributes keeps the name the parity
// record cites. The Azure DevOps policy type for check_credentials
// (e67ae10f-cf9a-40bc-8e66-6b3a8216956e) has been removed from the live service:
// the resource stays in the provider to read, import and destroy policies that
// already exist, but none can be created, so there is nothing to apply.
func TestAccRepositoryPolicyCheckCredentials_attributes(t *testing.T) {
	t.Skip("betterado_repository_policy_check_credentials: ADO policy type e67ae10f-cf9a-40bc-8e66-6b3a8216956e has been removed from the live service; cannot create")
}
