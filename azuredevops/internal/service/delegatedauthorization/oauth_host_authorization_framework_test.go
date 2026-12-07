//go:build all || delegatedauthorization

package delegatedauthorization

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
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
	authorize func(uuid.UUID) (*delegatedauthorization.HostAuthorizationDecision, error)
	revoke    func(uuid.UUID) error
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

func (f *oauthHostAuthorizationFake) AuthorizeHost(_ context.Context, id uuid.UUID) (*delegatedauthorization.HostAuthorizationDecision, error) {
	require.NotNil(f.t, f.authorize, "unexpected Authorize call")
	return f.authorize(id)
}

func (f *oauthHostAuthorizationFake) RevokeHostAuthorization(_ context.Context, id uuid.UUID) error {
	require.NotNil(f.t, f.revoke, "unexpected Revoke call")
	return f.revoke(id)
}

func oauthHostAuthorizationTestItem() delegatedauthorization.HostAuthorization {
	return delegatedauthorization.HostAuthorization{
		Id:             &oauthHostAuthorizationTestID,
		HostId:         &oauthHostAuthorizationTestHost,
		RegistrationId: &oauthHostAuthorizationTestRegistration,
		IsValid:        converter.Bool(true),
	}
}

func oauthHostAuthorizationTestGranted() *delegatedauthorization.HostAuthorizationDecision {
	return &delegatedauthorization.HostAuthorizationDecision{
		HasError:            converter.Bool(false),
		HostAuthorizationId: &oauthHostAuthorizationTestID,
		RegistrationId:      &oauthHostAuthorizationTestRegistration,
	}
}

func oauthHostAuthorizationTestAggregated(t *testing.T, fake *oauthHostAuthorizationFake) *client.AggregatedClient {
	t.Helper()
	fake.t = t
	return &client.AggregatedClient{OAuthHostAuthorizationClient: fake, Ctx: context.Background()}
}

func oauthHostAuthorizationTestShortPolls(t *testing.T) {
	t.Helper()
	interval, timeout := oauthHostAuthorizationPollInterval, oauthHostAuthorizationPollTimeout
	oauthHostAuthorizationPollInterval, oauthHostAuthorizationPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { oauthHostAuthorizationPollInterval, oauthHostAuthorizationPollTimeout = interval, timeout })
}

func oauthHostAuthorizationTestResourceSchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewOAuthHostAuthorizationResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func oauthHostAuthorizationTestResource(t *testing.T, fake *oauthHostAuthorizationFake) *OAuthHostAuthorizationResource {
	t.Helper()
	return &OAuthHostAuthorizationResource{client: oauthHostAuthorizationTestAggregated(t, fake)}
}

func oauthHostAuthorizationTestPlan(t *testing.T, registration string) tfsdk.Plan {
	t.Helper()
	s := oauthHostAuthorizationTestResourceSchema(t)
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	m := oauthHostAuthorizationModel{ID: types.StringUnknown(), RegistrationID: types.StringValue(registration), HostID: types.StringUnknown(), IsValid: types.BoolUnknown()}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func oauthHostAuthorizationTestState(t *testing.T, m oauthHostAuthorizationModel) tfsdk.State {
	t.Helper()
	s := oauthHostAuthorizationTestResourceSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func oauthHostAuthorizationTestStoredModel() oauthHostAuthorizationModel {
	return oauthHostAuthorizationModel{
		ID:             types.StringValue(oauthHostAuthorizationTestID.String()),
		RegistrationID: types.StringValue(oauthHostAuthorizationTestRegistration.String()),
		HostID:         types.StringValue(oauthHostAuthorizationTestHost.String()),
		IsValid:        types.BoolValue(true),
	}
}

func oauthHostAuthorizationTestModelOf(t *testing.T, st tfsdk.State) oauthHostAuthorizationModel {
	t.Helper()
	var m oauthHostAuthorizationModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func oauthHostAuthorizationTestCreate(t *testing.T, fake *oauthHostAuthorizationFake, registration string) *resource.CreateResponse {
	t.Helper()
	s := oauthHostAuthorizationTestResourceSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	oauthHostAuthorizationTestResource(t, fake).Create(context.Background(), resource.CreateRequest{Plan: oauthHostAuthorizationTestPlan(t, registration)}, resp)
	return resp
}

func oauthHostAuthorizationTestErrorText(d diag.Diagnostics) string {
	text := ""
	for _, e := range d.Errors() {
		text += e.Summary() + ": " + e.Detail() + "\n"
	}
	return text
}

func oauthHostAuthorizationTestNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func TestOAuthHostAuthorization_SchemaIsValid(t *testing.T) {
	ctx := context.Background()
	rs := oauthHostAuthorizationTestResourceSchema(t)
	assert.False(t, rs.ValidateImplementation(ctx).HasError())
	assert.True(t, rs.Attributes["registration_id"].IsRequired())
	for _, name := range []string{"id", "host_id", "is_valid"} {
		assert.True(t, rs.Attributes[name].IsComputed(), name)
		assert.False(t, rs.Attributes[name].IsOptional(), name)
	}

	ds := datasource.SchemaResponse{}
	NewOAuthHostAuthorizationDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	require.False(t, ds.Diagnostics.HasError(), "%v", ds.Diagnostics)
	assert.False(t, ds.Schema.ValidateImplementation(ctx).HasError())
	for name := range rs.Attributes {
		assert.Contains(t, ds.Schema.Attributes, name)
	}
}

func TestOAuthHostAuthorization_CreateBuildsStateFromTheListOnceItShowsTheGrant(t *testing.T) {
	oauthHostAuthorizationTestShortPolls(t)
	fake := &oauthHostAuthorizationFake{
		authorize: func(id uuid.UUID) (*delegatedauthorization.HostAuthorizationDecision, error) {
			assert.Equal(t, oauthHostAuthorizationTestRegistration, id)
			return oauthHostAuthorizationTestGranted(), nil
		},
		// The service lists nothing for the first two reads: a stale read.
		list: func(call int) ([]delegatedauthorization.HostAuthorization, error) {
			if call < 3 {
				return nil, nil
			}
			return []delegatedauthorization.HostAuthorization{oauthHostAuthorizationTestItem()}, nil
		},
	}
	resp := oauthHostAuthorizationTestCreate(t, fake, oauthHostAuthorizationTestRegistration.String())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, fake.listCalls)
	assert.Equal(t, oauthHostAuthorizationTestStoredModel(), oauthHostAuthorizationTestModelOf(t, resp.State))
}

func TestOAuthHostAuthorization_CreateFailsClearlyWhenTheListNeverShowsTheGrant(t *testing.T) {
	oauthHostAuthorizationTestShortPolls(t)
	fake := &oauthHostAuthorizationFake{
		authorize: func(uuid.UUID) (*delegatedauthorization.HostAuthorizationDecision, error) {
			return oauthHostAuthorizationTestGranted(), nil
		},
		list: func(int) ([]delegatedauthorization.HostAuthorization, error) { return nil, nil },
	}
	resp := oauthHostAuthorizationTestCreate(t, fake, oauthHostAuthorizationTestRegistration.String())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, oauthHostAuthorizationTestErrorText(resp.Diagnostics), "timed out")
}

func TestOAuthHostAuthorization_CreateReportsAListErrorWithoutWaiting(t *testing.T) {
	oauthHostAuthorizationTestShortPolls(t)
	fake := &oauthHostAuthorizationFake{
		authorize: func(uuid.UUID) (*delegatedauthorization.HostAuthorizationDecision, error) {
			return oauthHostAuthorizationTestGranted(), nil
		},
		list: func(int) ([]delegatedauthorization.HostAuthorization, error) { return nil, errors.New("boom") },
	}
	resp := oauthHostAuthorizationTestCreate(t, fake, oauthHostAuthorizationTestRegistration.String())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, 1, fake.listCalls)
	assert.Contains(t, oauthHostAuthorizationTestErrorText(resp.Diagnostics), "boom")
}

func TestOAuthHostAuthorization_CreateRefusedDecisionsAreErrors(t *testing.T) {
	refused := delegatedauthorization.HostAuthorizationErrorValues.ClientIdNotFound
	none := delegatedauthorization.HostAuthorizationErrorValues.None
	for name, tc := range map[string]struct {
		decision *delegatedauthorization.HostAuthorizationDecision
		err      error
		want     string
	}{
		"flagged":      {decision: &delegatedauthorization.HostAuthorizationDecision{HasError: converter.Bool(true), HostAuthorizationError: &refused}, want: "clientIdNotFound"},
		"error code":   {decision: &delegatedauthorization.HostAuthorizationDecision{HostAuthorizationError: &refused, HostAuthorizationId: &oauthHostAuthorizationTestID}, want: "clientIdNotFound"},
		"no id":        {decision: &delegatedauthorization.HostAuthorizationDecision{HasError: converter.Bool(false), HostAuthorizationError: &none}, want: "no host authorization id"},
		"nil decision": {decision: nil, want: "no authorization decision"},
		"api error":    {err: errors.New("service down"), want: "service down"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &oauthHostAuthorizationFake{authorize: func(uuid.UUID) (*delegatedauthorization.HostAuthorizationDecision, error) {
				return tc.decision, tc.err
			}}
			resp := oauthHostAuthorizationTestCreate(t, fake, oauthHostAuthorizationTestRegistration.String())
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, oauthHostAuthorizationTestErrorText(resp.Diagnostics), tc.want)
			assert.True(t, resp.State.Raw.IsNull(), "no state is stored for a refused authorization")
		})
	}
}

func TestOAuthHostAuthorization_CreateRejectsANonUUIDRegistration(t *testing.T) {
	resp := oauthHostAuthorizationTestCreate(t, &oauthHostAuthorizationFake{}, "not-a-uuid")
	require.True(t, resp.Diagnostics.HasError())
}

func oauthHostAuthorizationTestRead(t *testing.T, fake *oauthHostAuthorizationFake, prior oauthHostAuthorizationModel) *resource.ReadResponse {
	t.Helper()
	st := oauthHostAuthorizationTestState(t, prior)
	resp := &resource.ReadResponse{State: st}
	oauthHostAuthorizationTestResource(t, fake).Read(context.Background(), resource.ReadRequest{State: st}, resp)
	return resp
}

func TestOAuthHostAuthorization_ReadRefreshesFromTheList(t *testing.T) {
	invalid := oauthHostAuthorizationTestItem()
	invalid.IsValid = converter.Bool(false)
	other := delegatedauthorization.HostAuthorization{Id: converter.UUID("44444444-4444-4444-4444-444444444444")}
	fake := &oauthHostAuthorizationFake{list: func(int) ([]delegatedauthorization.HostAuthorization, error) {
		return []delegatedauthorization.HostAuthorization{other, invalid}, nil
	}}
	resp := oauthHostAuthorizationTestRead(t, fake, oauthHostAuthorizationTestStoredModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := oauthHostAuthorizationTestModelOf(t, resp.State)
	assert.False(t, got.IsValid.ValueBool(), "a change made outside Terraform shows on refresh")
	assert.Equal(t, oauthHostAuthorizationTestRegistration.String(), got.RegistrationID.ValueString())
}

func TestOAuthHostAuthorization_ReadOfAnImportedIdFillsTheRegistration(t *testing.T) {
	fake := &oauthHostAuthorizationFake{list: func(int) ([]delegatedauthorization.HostAuthorization, error) {
		return []delegatedauthorization.HostAuthorization{oauthHostAuthorizationTestItem()}, nil
	}}
	imported := oauthHostAuthorizationModel{ID: types.StringValue(oauthHostAuthorizationTestID.String()), RegistrationID: types.StringNull(), HostID: types.StringNull(), IsValid: types.BoolNull()}
	resp := oauthHostAuthorizationTestRead(t, fake, imported)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, oauthHostAuthorizationTestStoredModel(), oauthHostAuthorizationTestModelOf(t, resp.State))
}

func TestOAuthHostAuthorization_ReadRemovesAnAuthorizationTheListNoLongerHolds(t *testing.T) {
	fake := &oauthHostAuthorizationFake{list: func(int) ([]delegatedauthorization.HostAuthorization, error) { return nil, nil }}
	resp := oauthHostAuthorizationTestRead(t, fake, oauthHostAuthorizationTestStoredModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestOAuthHostAuthorization_ReadKeepsStateAndReportsAnyOtherError(t *testing.T) {
	fake := &oauthHostAuthorizationFake{list: func(int) ([]delegatedauthorization.HostAuthorization, error) { return nil, errors.New("forbidden") }}
	resp := oauthHostAuthorizationTestRead(t, fake, oauthHostAuthorizationTestStoredModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error is never read as the authorization being gone")

	hostDown := &oauthHostAuthorizationFake{hostErr: errors.New("no host")}
	resp = oauthHostAuthorizationTestRead(t, hostDown, oauthHostAuthorizationTestStoredModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func oauthHostAuthorizationTestDelete(t *testing.T, fake *oauthHostAuthorizationFake) *resource.DeleteResponse {
	t.Helper()
	st := oauthHostAuthorizationTestState(t, oauthHostAuthorizationTestStoredModel())
	resp := &resource.DeleteResponse{State: st}
	oauthHostAuthorizationTestResource(t, fake).Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

func TestOAuthHostAuthorization_DeleteWithdrawsTheRegistrationsAuthorization(t *testing.T) {
	var revoked uuid.UUID
	resp := oauthHostAuthorizationTestDelete(t, &oauthHostAuthorizationFake{revoke: func(id uuid.UUID) error { revoked = id; return nil }})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, oauthHostAuthorizationTestRegistration, revoked)
}

func TestOAuthHostAuthorization_DeleteTreatsNotFoundAsDoneAndReportsOtherErrors(t *testing.T) {
	resp := oauthHostAuthorizationTestDelete(t, &oauthHostAuthorizationFake{revoke: func(uuid.UUID) error { return oauthHostAuthorizationTestNotFound() }})
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	resp = oauthHostAuthorizationTestDelete(t, &oauthHostAuthorizationFake{revoke: func(uuid.UUID) error { return errors.New("forbidden") }})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestOAuthHostAuthorization_ImportTakesTheHostAuthorizationId(t *testing.T) {
	s := oauthHostAuthorizationTestResourceSchema(t)
	newResp := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	}
	r := &OAuthHostAuthorizationResource{}

	resp := newResp()
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: oauthHostAuthorizationTestID.String()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, oauthHostAuthorizationTestID.String(), id.ValueString())

	resp = newResp()
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "nope"}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestOAuthHostAuthorization_UpdateIsRefused(t *testing.T) {
	resp := &resource.UpdateResponse{}
	(&OAuthHostAuthorizationResource{}).Update(context.Background(), resource.UpdateRequest{}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestOAuthHostAuthorization_UnconfiguredProviderIsAnError(t *testing.T) {
	st := oauthHostAuthorizationTestState(t, oauthHostAuthorizationTestStoredModel())
	resp := &resource.ReadResponse{State: st}
	(&OAuthHostAuthorizationResource{}).Read(context.Background(), resource.ReadRequest{State: st}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestOAuthHostAuthorization_RegistrationIDMustBeAUUID(t *testing.T) {
	attr, ok := oauthHostAuthorizationTestResourceSchema(t).Attributes["registration_id"].(rschema.StringAttribute)
	require.True(t, ok)
	for value, valid := range map[string]bool{oauthHostAuthorizationTestRegistration.String(): true, "nope": false, "": false} {
		failed := false
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("registration_id"), ConfigValue: types.StringValue(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		assert.Equal(t, valid, !failed, value)
	}
}
