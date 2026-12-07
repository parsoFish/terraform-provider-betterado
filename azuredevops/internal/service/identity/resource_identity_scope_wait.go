package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// The identity service acknowledges a scope rename before every replica serves
// it: a read straight after the PATCH can still return the old name. A scope
// update returns no body, so identityScopeAwaitName polls until the name read
// back is the one that was written.
var (
	identityScopePollInterval = 2 * time.Second
	identityScopePollTimeout  = 90 * time.Second
)

// identityScopeAwaitName reads the scope until its name equals want, or returns
// a clear error once the timeout passes. A read error is returned immediately.
func identityScopeAwaitName(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, want string) (*identity.IdentityScope, error) {
	deadline := time.Now().Add(identityScopePollTimeout)
	for {
		got, err := c.IdentityClient.GetScopeById(ctx, identity.GetScopeByIdArgs{ScopeId: &id})
		if err != nil {
			return nil, err
		}
		if got != nil && got.Name != nil && *got.Name == want {
			return got, nil
		}
		if time.Now().After(deadline) {
			seen := "<none>"
			if got != nil && got.Name != nil {
				seen = *got.Name
			}
			return nil, fmt.Errorf("identity scope %s still reads back name %q after %s; expected %q", id, seen, identityScopePollTimeout, want)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(identityScopePollInterval):
		}
	}
}
