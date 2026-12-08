//go:build all || delegatedauthorization

package delegatedauthorization

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthappregistration"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	oauthAppRegistrationTestID       = uuid.MustParse("55555555-5555-5555-5555-555555555555")
	oauthAppRegistrationTestIdentity = uuid.MustParse("66666666-6666-6666-6666-666666666666")
	oauthAppRegistrationTestTenant   = uuid.MustParse("77777777-7777-7777-7777-777777777777")
)

// oauthAppRegistrationFake is an oauthappregistration.Client answered by the
// test. A call the test did not expect fails it.
type oauthAppRegistrationFake struct {
	t   *testing.T
	mu  sync.Mutex
	get func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error)
}

func (f *oauthAppRegistrationFake) GetRegistration(_ context.Context, a oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
	require.NotNil(f.t, f.get, "unexpected Get call")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.get(a)
}

func oauthAppRegistrationTestAnswer(name string) *delegatedauthorization.Registration {
	ct := delegatedauthorization.ClientTypeValues.Confidential
	validFrom := azuredevops.Time{Time: time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)}
	secretTo := azuredevops.Time{Time: time.Date(2027, 12, 4, 1, 2, 3, 0, time.UTC)}
	secretVersion := uuid.MustParse("88888888-8888-8888-8888-888888888888")
	return &delegatedauthorization.Registration{
		RegistrationId:          &oauthAppRegistrationTestID,
		RegistrationName:        converter.String(name),
		RegistrationDescription: converter.String("an app"),
		RegistrationLocation:    converter.String("https://app.contoso.example"),
		RedirectUris:            &[]string{"https://app.contoso.example/cb", "contoso-app://cb"},
		Scopes:                  converter.String("vso.work vso.code"),
		ResponseTypes:           converter.String("Assertion"),
		ClientType:              &ct,
		TenantIds:               &[]uuid.UUID{oauthAppRegistrationTestTenant},
		IdentityId:              &oauthAppRegistrationTestIdentity,
		IsValid:                 converter.Bool(true),
		IsWellKnown:             converter.Bool(false),
		AccessHash:              converter.String("hash-1"),
		ValidFrom:               &validFrom,
		SecretValidTo:           &secretTo,
		SecretVersionId:         &secretVersion,
		Secret:                  converter.String("must-never-reach-state"),
	}
}

func TestOAuthAppRegistration_DataSourceReadsByIDAndReportsAMissingRegistration(t *testing.T) {
	ctx := context.Background()
	ds := NewOAuthAppRegistrationDataSource().(*OAuthAppRegistrationDataSource)
	schemaResp := datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

	run := func(fake *oauthAppRegistrationFake, id string) *datasource.ReadResponse {
		fake.t = t
		ds.client = &client.AggregatedClient{OAuthAppRegistrationClient: fake, Ctx: ctx}
		// A config that sets registration_id and leaves everything else null.
		configured := oauthAppRegistrationModel{
			RegistrationID: types.StringValue(id),
			RedirectURIs:   types.SetNull(types.StringType),
			TenantIDs:      types.SetNull(types.StringType),
		}
		holder := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
		require.False(t, holder.Set(ctx, &configured).HasError())
		cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: holder.Raw}
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
		ds.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
		return resp
	}

	found := run(&oauthAppRegistrationFake{get: func(a oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
		assert.Equal(t, oauthAppRegistrationTestID, *a.RegistrationId)
		return oauthAppRegistrationTestAnswer("app"), nil
	}}, oauthAppRegistrationTestID.String())
	require.False(t, found.Diagnostics.HasError(), "%v", found.Diagnostics)
	var m oauthAppRegistrationModel
	require.False(t, found.State.Get(ctx, &m).HasError())
	assert.Equal(t, "app", m.RegistrationName.ValueString())
	assert.Equal(t, oauthAppRegistrationTestID.String(), m.ID.ValueString())
	assert.Equal(t, "hash-1", m.AccessHash.ValueString())

	missing := run(&oauthAppRegistrationFake{get: func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
		return nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}
	}}, oauthAppRegistrationTestID.String())
	require.True(t, missing.Diagnostics.HasError())
	assert.Contains(t, missing.Diagnostics.Errors()[0].Summary(), "not found")

	broken := run(&oauthAppRegistrationFake{get: func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
		return nil, azuredevops.WrappedError{StatusCode: converter.Int(500)}
	}}, oauthAppRegistrationTestID.String())
	assert.True(t, broken.Diagnostics.HasError())
}
