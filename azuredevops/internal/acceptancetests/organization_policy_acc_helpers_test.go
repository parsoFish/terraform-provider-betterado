//go:build all || data_organization_policy || resource_organization_policy

package acceptancetests

import (
	"fmt"
	"strings"
)

const (
	// organizationPolicyAcceptanceName is the one policy this test writes. It was
	// chosen because it only decides whether a person who already reached the
	// organisation's sign-in and has no access is offered a request-access button:
	// it cannot lock out a user, cut a token, change who can sign in or see a
	// project, or touch billing or audit. The test refuses to run when the
	// service's own description of the policy says otherwise (see
	// organizationPolicyAcceptanceDescriptionGuard).
	organizationPolicyAcceptanceName = "Policy.AllowRequestAccessToken"
)

// organizationPolicyAcceptanceDescriptionGuard returns a reason to skip when the
// service describes the policy as something other than the request-access
// setting, so a renamed or repurposed policy is never written.
func organizationPolicyAcceptanceDescriptionGuard(description string) string {
	lower := strings.ToLower(description)
	if !strings.Contains(lower, "request access") {
		return fmt.Sprintf("the service describes %s as %q, not as the request-access setting", organizationPolicyAcceptanceName, description)
	}
	return ""
}
