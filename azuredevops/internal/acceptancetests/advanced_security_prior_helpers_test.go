//go:build all || resource_advanced_security_organization_enablement || resource_advanced_security_project_enablement || resource_advanced_security_repository_enablement

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
)

// advancedSecurityPrior is what the two on-create defaults of an organisation or a project were
// before the test changed them. An unset default is off.
type advancedSecurityPrior struct{ secret, code bool }

func advancedSecurityPriorOf(s *advancedsecurity.EnablementOnCreateSettings) advancedSecurityPrior {
	var prior advancedSecurityPrior
	if s != nil {
		prior.secret = s.EnableSecretProtectionOnCreate != nil && *s.EnableSecretProtectionOnCreate
		prior.code = s.EnableCodeSecurityOnCreate != nil && *s.EnableCodeSecurityOnCreate
	}
	return prior
}

func (p advancedSecurityPrior) update() advancedsecurity.ScopeEnablementUpdate {
	secret, code := p.secret, p.code
	return advancedsecurity.ScopeEnablementUpdate{EnablementOnCreateSettings: &advancedsecurity.EnablementOnCreateSettings{
		EnableSecretProtectionOnCreate: &secret,
		EnableCodeSecurityOnCreate:     &code,
	}}
}

// advancedSecurityRecordScope reads the defaults of a scope before the test changes them, stores
// them in prior and puts them back when the test ends, whatever happened to Terraform.
func advancedSecurityRecordScope(
	t *testing.T, what string, prior *advancedSecurityPrior,
	read func(ctx context.Context) (*advancedsecurity.ScopeEnablement, error),
	write func(ctx context.Context, update advancedsecurity.ScopeEnablementUpdate) error,
) {
	t.Helper()
	_, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	got, err := read(context.Background())
	if err != nil {
		t.Fatalf("reading the Advanced Security settings of %s: %v", what, err)
	}
	*prior = advancedSecurityPriorOf(got.EnablementOnCreateSettings)
	recorded := *prior
	t.Cleanup(func() {
		if err := write(context.Background(), recorded.update()); err != nil {
			t.Errorf("restoring the Advanced Security settings of %s: %v", what, err)
		}
	})
}

// advancedSecurityCheckScopeRestored reads the defaults of a scope back through the API and compares
// them with the ones recorded before the test changed them: destroying the resource put them back.
func advancedSecurityCheckScopeRestored(
	what string, prior *advancedSecurityPrior,
	read func(ctx context.Context) (*advancedsecurity.ScopeEnablement, error),
) error {
	_, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("build client: %w", err)
	}
	return testutils.EventuallyGone(func() error {
		got, err := read(context.Background())
		if err != nil {
			return fmt.Errorf("reading the Advanced Security settings of %s: %w", what, err)
		}
		if now := advancedSecurityPriorOf(got.EnablementOnCreateSettings); now != *prior {
			return fmt.Errorf("the on-create defaults of %s are %+v after destroy, they were %+v", what, now, *prior)
		}
		return nil
	})
}
