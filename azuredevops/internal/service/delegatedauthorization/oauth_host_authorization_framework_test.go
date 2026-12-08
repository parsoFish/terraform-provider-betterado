//go:build all || delegatedauthorization

package delegatedauthorization

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	oauthHostAuthorizationTestHost         = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	oauthHostAuthorizationTestRegistration = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	oauthHostAuthorizationTestID           = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

// oauthHostAuthorizationFake is an oauthhostauthorization.Client answered by
// the test. A call the test did not expect fails it.
type oauthHostAuthorizationFake struct {
	t         *testing.T
	hostErr   error
	list      func(call int) ([]delegatedauthorization.HostAuthorization, error)
	listCalls int
}

func (f *oauthHostAuthorizationFake) HostID(context.Context) (uuid.UUID, error) {
	return oauthHostAuthorizationTestHost, f.hostErr
}

func (f *oauthHostAuthorizationFake) ListHostAuthorizations(_ context.Context, hostID uuid.UUID) ([]delegatedauthorization.HostAuthorization, error) {
	require.NotNil(f.t, f.list, "unexpected List call")
	assert.Equal(f.t, oauthHostAuthorizationTestHost, hostID)
	f.listCalls++
	return f.list(f.listCalls)
}

func oauthHostAuthorizationTestItem() delegatedauthorization.HostAuthorization {
	return delegatedauthorization.HostAuthorization{
		Id:             &oauthHostAuthorizationTestID,
		HostId:         &oauthHostAuthorizationTestHost,
		RegistrationId: &oauthHostAuthorizationTestRegistration,
		IsValid:        converter.Bool(true),
	}
}

func oauthHostAuthorizationTestAggregated(t *testing.T, fake *oauthHostAuthorizationFake) *client.AggregatedClient {
	t.Helper()
	fake.t = t
	return &client.AggregatedClient{OAuthHostAuthorizationClient: fake, Ctx: context.Background()}
}

func oauthHostAuthorizationTestStoredModel() oauthHostAuthorizationModel {
	return oauthHostAuthorizationModel{
		ID:             types.StringValue(oauthHostAuthorizationTestID.String()),
		RegistrationID: types.StringValue(oauthHostAuthorizationTestRegistration.String()),
		HostID:         types.StringValue(oauthHostAuthorizationTestHost.String()),
		IsValid:        types.BoolValue(true),
	}
}

func oauthHostAuthorizationTestErrorText(d diag.Diagnostics) string {
	text := ""
	for _, e := range d.Errors() {
		text += e.Summary() + ": " + e.Detail() + "\n"
	}
	return text
}
