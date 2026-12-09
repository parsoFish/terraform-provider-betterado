package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The identity service acknowledges a scope rename before every replica serves
// it: a read straight after the PATCH can still return the old name. A scope
// update returns no body, so identityScopeAwaitName polls until the name read
// back is the one that was written.
var (
	identityScopePollInterval time.Duration // zero: the retry package's default
	identityScopePollTimeout  time.Duration // zero: the retry package's default
)

// identityScopeAwaitName reads the scope until its name equals want, or returns
// a clear error once the timeout passes. A read error is returned immediately.
func identityScopeAwaitName(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, want string) (*identity.IdentityScope, error) {
	var seen *identity.IdentityScope
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("identity scope %s to read back name %q", id, want),
		Timeout:  identityScopePollTimeout,
		Interval: identityScopePollInterval,
	}, func(ctx context.Context) (*identity.IdentityScope, bool, error) {
		got, err := c.IdentityClient.GetScopeById(ctx, identity.GetScopeByIdArgs{ScopeId: &id})
		if err != nil {
			return nil, false, err
		}
		seen = got
		return got, got != nil && got.Name != nil && *got.Name == want, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			name := "<none>"
			if seen != nil && seen.Name != nil {
				name = *seen.Name
			}
			return fmt.Sprintf("identity scope %s still reads back name %q after %s; expected %q", id, name, t.Timeout, want)
		})
	}
	return got, nil
}
