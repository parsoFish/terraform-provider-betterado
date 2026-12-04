//go:build all || delegatedauthorization

package delegatedauthorization

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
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
	t      *testing.T
	mu     sync.Mutex
	create func(oauthappregistration.CreateRegistrationArgs) (*delegatedauthorization.Registration, error)
	update func(oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error)
	get    func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error)
	del    func(oauthappregistration.DeleteRegistrationArgs) error
}

func (f *oauthAppRegistrationFake) CreateRegistration(_ context.Context, a oauthappregistration.CreateRegistrationArgs) (*delegatedauthorization.Registration, error) {
	require.NotNil(f.t, f.create, "unexpected Create call")
	return f.create(a)
}

func (f *oauthAppRegistrationFake) UpdateRegistration(_ context.Context, a oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
	require.NotNil(f.t, f.update, "unexpected Update call")
	return f.update(a)
}

func (f *oauthAppRegistrationFake) GetRegistration(_ context.Context, a oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
	require.NotNil(f.t, f.get, "unexpected Get call")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.get(a)
}

func (f *oauthAppRegistrationFake) DeleteRegistration(_ context.Context, a oauthappregistration.DeleteRegistrationArgs) error {
	require.NotNil(f.t, f.del, "unexpected Delete call")
	return f.del(a)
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

func oauthAppRegistrationTestResource(t *testing.T, fake *oauthAppRegistrationFake) *OAuthAppRegistrationResource {
	t.Helper()
	fake.t = t
	r := &OAuthAppRegistrationResource{client: &client.AggregatedClient{OAuthAppRegistrationClient: fake, Ctx: context.Background()}}
	return r
}

func oauthAppRegistrationTestSchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewOAuthAppRegistrationResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func oauthAppRegistrationTestSet(values ...string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

// oauthAppRegistrationTestPlan is a plan that sets some attributes and leaves
// the rest unknown, as Terraform plans a create.
func oauthAppRegistrationTestPlan() oauthAppRegistrationModel {
	return oauthAppRegistrationModel{
		ID:                                   types.StringUnknown(),
		RegistrationID:                       types.StringUnknown(),
		RegistrationName:                     types.StringValue("app"),
		RegistrationDescription:              types.StringValue("an app"),
		RegistrationLocation:                 types.StringValue("https://app.contoso.example"),
		OrganizationName:                     types.StringUnknown(),
		OrganizationLocation:                 types.StringUnknown(),
		RegistrationLogoSecureLocation:       types.StringUnknown(),
		RegistrationPrivacyStatementLocation: types.StringUnknown(),
		RegistrationTermsOfServiceLocation:   types.StringUnknown(),
		RedirectURIs:                         oauthAppRegistrationTestSet("https://app.contoso.example/cb", "contoso-app://cb"),
		Scopes:                               types.StringValue("vso.work vso.code"),
		ResponseTypes:                        types.StringUnknown(),
		ClientType:                           types.StringValue("confidential"),
		PublicKey:                            types.StringUnknown(),
		Issuer:                               types.StringUnknown(),
		SetupURI:                             types.StringUnknown(),
		TenantIDs:                            oauthAppRegistrationTestSet(oauthAppRegistrationTestTenant.String()),
		IdentityID:                           types.StringUnknown(),
		IsValid:                              types.BoolUnknown(),
		IsWellKnown:                          types.BoolUnknown(),
		AccessHash:                           types.StringUnknown(),
		ValidFrom:                            types.StringUnknown(),
		SecretValidTo:                        types.StringUnknown(),
		SecretVersionID:                      types.StringUnknown(),
	}
}

func oauthAppRegistrationTestState(t *testing.T, m oauthAppRegistrationModel) tfsdk.State {
	t.Helper()
	s := tfsdk.State{Schema: oauthAppRegistrationTestSchema(t), Raw: tftypes.NewValue(oauthAppRegistrationTestSchema(t).Type().TerraformType(context.Background()), nil)}
	require.False(t, s.Set(context.Background(), &m).HasError())
	return s
}

func oauthAppRegistrationTestPlanOf(t *testing.T, m oauthAppRegistrationModel) tfsdk.Plan {
	t.Helper()
	p := tfsdk.Plan{Schema: oauthAppRegistrationTestSchema(t), Raw: tftypes.NewValue(oauthAppRegistrationTestSchema(t).Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func oauthAppRegistrationTestRead(t *testing.T, r *OAuthAppRegistrationResource, m oauthAppRegistrationModel) *resource.ReadResponse {
	t.Helper()
	st := oauthAppRegistrationTestState(t, m)
	resp := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	return resp
}

func oauthAppRegistrationTestModel(t *testing.T, st tfsdk.State) oauthAppRegistrationModel {
	t.Helper()
	var m oauthAppRegistrationModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func TestOAuthAppRegistration_SchemaIsValidAndNeverExposesTheSecret(t *testing.T) {
	ctx := context.Background()
	rs := oauthAppRegistrationTestSchema(t)
	assert.False(t, rs.ValidateImplementation(ctx).HasError())
	assert.NotContains(t, rs.Attributes, "secret")
	assert.True(t, rs.Attributes["registration_name"].IsRequired())
	for _, name := range []string{"registration_id", "identity_id", "is_valid", "is_well_known", "access_hash", "valid_from", "secret_valid_to", "secret_version_id"} {
		assert.True(t, rs.Attributes[name].IsComputed(), name)
		assert.False(t, rs.Attributes[name].IsOptional(), name)
	}

	ds := datasource.SchemaResponse{}
	NewOAuthAppRegistrationDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	require.False(t, ds.Diagnostics.HasError(), "%v", ds.Diagnostics)
	assert.False(t, ds.Schema.ValidateImplementation(ctx).HasError())
	assert.NotContains(t, ds.Schema.Attributes, "secret")
	// Every resource attribute except id is readable from the data source.
	for name := range rs.Attributes {
		assert.Contains(t, ds.Schema.Attributes, name)
	}
}

func TestOAuthAppRegistration_CreateSendsThePlannedValuesAndBuildsStateFromTheResponse(t *testing.T) {
	var sent *delegatedauthorization.Registration
	// No Get is expected: a read straight after the write may be stale.
	r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{create: func(a oauthappregistration.CreateRegistrationArgs) (*delegatedauthorization.Registration, error) {
		sent = a.Registration
		return oauthAppRegistrationTestAnswer("app"), nil
	}})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: oauthAppRegistrationTestSchema(t), Raw: tftypes.NewValue(oauthAppRegistrationTestSchema(t).Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: oauthAppRegistrationTestPlanOf(t, oauthAppRegistrationTestPlan())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Nil(t, sent.RegistrationId, "a create sends no id")
	assert.Equal(t, "app", *sent.RegistrationName)
	assert.Equal(t, "https://app.contoso.example", *sent.RegistrationLocation)
	assert.Equal(t, "vso.work vso.code", *sent.Scopes)
	assert.Equal(t, delegatedauthorization.ClientTypeValues.Confidential, *sent.ClientType)
	assert.ElementsMatch(t, []string{"https://app.contoso.example/cb", "contoso-app://cb"}, *sent.RedirectUris)
	assert.Equal(t, []uuid.UUID{oauthAppRegistrationTestTenant}, *sent.TenantIds)
	assert.Nil(t, sent.OrganizationName, "an attribute the plan leaves unknown is not sent")
	assert.Nil(t, sent.Secret)
	assert.Nil(t, sent.IsValid)

	got := oauthAppRegistrationTestModel(t, resp.State)
	assert.Equal(t, oauthAppRegistrationTestID.String(), got.ID.ValueString())
	assert.Equal(t, oauthAppRegistrationTestID.String(), got.RegistrationID.ValueString())
	assert.Equal(t, oauthAppRegistrationTestIdentity.String(), got.IdentityID.ValueString())
	assert.True(t, got.IsValid.ValueBool())
	assert.False(t, got.IsWellKnown.IsNull())
	assert.Equal(t, "hash-1", got.AccessHash.ValueString())
	assert.Equal(t, "2026-12-04T01:02:03Z", got.ValidFrom.ValueString())
	assert.Equal(t, "2027-12-04T01:02:03Z", got.SecretValidTo.ValueString())
	assert.NotEmpty(t, got.SecretVersionID.ValueString())
	// A value the plan left unknown and the service never set is null, not unknown.
	assert.True(t, got.OrganizationName.IsNull())
	// The service's default for an unset attribute is adopted.
	assert.Equal(t, "Assertion", got.ResponseTypes.ValueString())
}

func TestOAuthAppRegistration_CreateFailures(t *testing.T) {
	for name, answer := range map[string]func() (*delegatedauthorization.Registration, error){
		"service error": func() (*delegatedauthorization.Registration, error) { return nil, errors.New("boom") },
		"no id in the answer": func() (*delegatedauthorization.Registration, error) {
			return &delegatedauthorization.Registration{}, nil
		},
		"empty answer": func() (*delegatedauthorization.Registration, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{create: func(oauthappregistration.CreateRegistrationArgs) (*delegatedauthorization.Registration, error) {
				return answer()
			}})
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: oauthAppRegistrationTestSchema(t), Raw: tftypes.NewValue(oauthAppRegistrationTestSchema(t).Type().TerraformType(context.Background()), nil)}}
			r.Create(context.Background(), resource.CreateRequest{Plan: oauthAppRegistrationTestPlanOf(t, oauthAppRegistrationTestPlan())}, resp)
			assert.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

// oauthAppRegistrationTestPriorState is the state of a created registration.
func oauthAppRegistrationTestPriorState(t *testing.T) oauthAppRegistrationModel {
	t.Helper()
	m, diags := oauthAppRegistrationFromAPI(oauthAppRegistrationTestAnswer("app"), oauthAppRegistrationModel{})
	require.False(t, diags.HasError())
	return m
}

// oauthAppRegistrationTestUpdatePlan renames the registration and keeps the rest of the state.
func oauthAppRegistrationTestUpdatePlan(t *testing.T, name string) oauthAppRegistrationModel {
	t.Helper()
	plan := oauthAppRegistrationTestPriorState(t)
	plan.RegistrationName = types.StringValue(name)
	plan.IsValid = types.BoolUnknown()
	plan.AccessHash = types.StringUnknown()
	plan.SecretValidTo = types.StringUnknown()
	plan.SecretVersionID = types.StringUnknown()
	return plan
}

func oauthAppRegistrationTestUpdate(t *testing.T, r *OAuthAppRegistrationResource, name string) *resource.UpdateResponse {
	t.Helper()
	prior := oauthAppRegistrationTestState(t, oauthAppRegistrationTestPriorState(t))
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: oauthAppRegistrationTestPlanOf(t, oauthAppRegistrationTestUpdatePlan(t, name)), State: prior}, resp)
	return resp
}

func TestOAuthAppRegistration_UpdateSendsTheIDAndBuildsStateFromTheResponse(t *testing.T) {
	var sent *delegatedauthorization.Registration
	r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{update: func(a oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
		sent = a.Registration
		answer := oauthAppRegistrationTestAnswer("renamed")
		answer.AccessHash = converter.String("hash-2")
		return answer, nil
	}})
	resp := oauthAppRegistrationTestUpdate(t, r, "renamed")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, oauthAppRegistrationTestID, *sent.RegistrationId)
	assert.Equal(t, "renamed", *sent.RegistrationName)
	assert.Equal(t, "https://app.contoso.example", *sent.RegistrationLocation, "an update sends the unchanged values too")
	got := oauthAppRegistrationTestModel(t, resp.State)
	assert.Equal(t, "renamed", got.RegistrationName.ValueString())
	assert.Equal(t, "hash-2", got.AccessHash.ValueString())
}

// The service can answer an update without the registration, and a read right
// after the write can still show the old one: the update waits for the new one.
func TestOAuthAppRegistration_UpdateWaitsOutAStaleReadWhenTheWriteReturnsNothing(t *testing.T) {
	oldInterval, oldTimeout := oauthAppRegistrationPollInterval, oauthAppRegistrationPollTimeout
	oauthAppRegistrationPollInterval, oauthAppRegistrationPollTimeout = time.Millisecond, 5*time.Second
	t.Cleanup(func() { oauthAppRegistrationPollInterval, oauthAppRegistrationPollTimeout = oldInterval, oldTimeout })

	reads := 0
	r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{
		update: func(oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
			return nil, nil
		},
		get: func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
			reads++
			switch reads {
			case 1:
				return nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}
			case 2, 3:
				return oauthAppRegistrationTestAnswer("app"), nil // still the old name
			}
			return oauthAppRegistrationTestAnswer("renamed"), nil
		},
	})
	resp := oauthAppRegistrationTestUpdate(t, r, "renamed")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 4, reads)
	assert.Equal(t, "renamed", oauthAppRegistrationTestModel(t, resp.State).RegistrationName.ValueString())
}

func TestOAuthAppRegistration_UpdateTimesOutWithAClearErrorWhenTheReadStaysStale(t *testing.T) {
	oldInterval, oldTimeout := oauthAppRegistrationPollInterval, oauthAppRegistrationPollTimeout
	oauthAppRegistrationPollInterval, oauthAppRegistrationPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { oauthAppRegistrationPollInterval, oauthAppRegistrationPollTimeout = oldInterval, oldTimeout })

	r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{
		update: func(oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
			return nil, nil
		},
		get: func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
			return oauthAppRegistrationTestAnswer("app"), nil
		},
	})
	resp := oauthAppRegistrationTestUpdate(t, r, "renamed")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestOAuthAppRegistration_UpdateReportsAFailedWriteAndAFailedWait(t *testing.T) {
	r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{update: func(oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
		return nil, errors.New("boom")
	}})
	assert.True(t, oauthAppRegistrationTestUpdate(t, r, "renamed").Diagnostics.HasError())

	r = oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{
		update: func(oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
			return nil, nil
		},
		get: func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
			return nil, azuredevops.WrappedError{StatusCode: converter.Int(500)}
		},
	})
	assert.True(t, oauthAppRegistrationTestUpdate(t, r, "renamed").Diagnostics.HasError(), "a 500 while waiting ends the wait")
}

func TestOAuthAppRegistration_ReadFollowsTheServiceAndKeepsUnsetAttributesNull(t *testing.T) {
	answer := oauthAppRegistrationTestAnswer("renamed-outside")
	answer.Issuer = converter.String("") // the service reports an unset field as empty
	r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{get: func(a oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
		assert.Equal(t, oauthAppRegistrationTestID, *a.RegistrationId)
		return answer, nil
	}})
	prior := oauthAppRegistrationTestPriorState(t)
	prior.Issuer = types.StringNull()
	resp := oauthAppRegistrationTestRead(t, r, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := oauthAppRegistrationTestModel(t, resp.State)
	assert.Equal(t, "renamed-outside", got.RegistrationName.ValueString())
	assert.True(t, got.Issuer.IsNull())
	assert.True(t, got.PublicKey.IsNull())
	assert.Equal(t, 2, len(got.RedirectURIs.Elements()))
}

func TestOAuthAppRegistration_ReadRemovesADeletedRegistrationAndSurfacesOtherErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		reg     *delegatedauthorization.Registration
		err     error
		removed bool
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}, removed: true},
		"empty body": {reg: &delegatedauthorization.Registration{}, removed: true},
		"500":        {err: azuredevops.WrappedError{StatusCode: converter.Int(500)}},
		"403":        {err: azuredevops.WrappedError{StatusCode: converter.Int(403)}},
	} {
		t.Run(name, func(t *testing.T) {
			r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{get: func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
				return tc.reg, tc.err
			}})
			resp := oauthAppRegistrationTestRead(t, r, oauthAppRegistrationTestPriorState(t))
			if tc.removed {
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull())
				return
			}
			assert.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "an error other than not-found must not drop the state")
		})
	}
}

func TestOAuthAppRegistration_Delete(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		wantErr bool
	}{
		"deleted":      {},
		"already gone": {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"refused":      {err: azuredevops.WrappedError{StatusCode: converter.Int(403)}, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			var deleted uuid.UUID
			r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{del: func(a oauthappregistration.DeleteRegistrationArgs) error {
				deleted = *a.RegistrationId
				return tc.err
			}})
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: oauthAppRegistrationTestState(t, oauthAppRegistrationTestPriorState(t))}, resp)
			assert.Equal(t, oauthAppRegistrationTestID, deleted)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
		})
	}
}

func TestOAuthAppRegistration_ImportState(t *testing.T) {
	r := NewOAuthAppRegistrationResource().(*OAuthAppRegistrationResource)
	empty := tfsdk.State{Schema: oauthAppRegistrationTestSchema(t), Raw: tftypes.NewValue(oauthAppRegistrationTestSchema(t).Type().TerraformType(context.Background()), nil)}

	ok := &resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: oauthAppRegistrationTestID.String()}, ok)
	require.False(t, ok.Diagnostics.HasError(), "%v", ok.Diagnostics)
	var id types.String
	require.False(t, ok.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, oauthAppRegistrationTestID.String(), id.ValueString())

	bad := &resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-a-uuid"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestOAuthAppRegistration_NotConfiguredFailsEveryOperation(t *testing.T) {
	r := NewOAuthAppRegistrationResource().(*OAuthAppRegistrationResource)
	st := oauthAppRegistrationTestState(t, oauthAppRegistrationTestPriorState(t))
	cr := &resource.CreateResponse{State: st}
	r.Create(context.Background(), resource.CreateRequest{Plan: oauthAppRegistrationTestPlanOf(t, oauthAppRegistrationTestPlan())}, cr)
	assert.True(t, cr.Diagnostics.HasError())
	assert.True(t, oauthAppRegistrationTestRead(t, r, oauthAppRegistrationTestPriorState(t)).Diagnostics.HasError())
	ur := &resource.UpdateResponse{State: st}
	r.Update(context.Background(), resource.UpdateRequest{Plan: oauthAppRegistrationTestPlanOf(t, oauthAppRegistrationTestPlan()), State: st}, ur)
	assert.True(t, ur.Diagnostics.HasError())
	dr := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, dr)
	assert.True(t, dr.Diagnostics.HasError())
}

func oauthAppRegistrationTestStringErrors(t *testing.T, attribute string, value string) bool {
	t.Helper()
	a, ok := oauthAppRegistrationTestSchema(t).Attributes[attribute].(rschema.StringAttribute)
	require.True(t, ok, attribute)
	failed := false
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attribute), ConfigValue: types.StringValue(value)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func oauthAppRegistrationTestSetErrors(t *testing.T, attribute string, values ...string) bool {
	t.Helper()
	a, ok := oauthAppRegistrationTestSchema(t).Attributes[attribute].(rschema.SetAttribute)
	require.True(t, ok, attribute)
	failed := false
	for _, v := range a.Validators {
		resp := &validator.SetResponse{}
		v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root(attribute), ConfigValue: oauthAppRegistrationTestSet(values...)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestOAuthAppRegistration_ClientTypeValidator(t *testing.T) {
	for _, ok := range []string{"confidential", "public", "mediumTrust", "highTrust", "fullTrust", "application"} {
		assert.False(t, oauthAppRegistrationTestStringErrors(t, "client_type", ok), ok)
	}
	for _, bad := range []string{"", "Confidential", "private", "medium_trust"} {
		assert.True(t, oauthAppRegistrationTestStringErrors(t, "client_type", bad), bad)
	}
}

func TestOAuthAppRegistration_URLValidators(t *testing.T) {
	for _, attribute := range []string{"registration_location", "organization_location", "registration_logo_secure_location", "registration_privacy_statement_location", "registration_terms_of_service_location", "setup_uri"} {
		assert.False(t, oauthAppRegistrationTestStringErrors(t, attribute, "https://www.contoso.example/path?q=1"), attribute)
		assert.True(t, oauthAppRegistrationTestStringErrors(t, attribute, "www.contoso.example"), attribute)
		assert.True(t, oauthAppRegistrationTestStringErrors(t, attribute, "ftp://contoso.example"), attribute)
		assert.True(t, oauthAppRegistrationTestStringErrors(t, attribute, "https://contoso example"), attribute)
	}
}

func TestOAuthAppRegistration_ScopesValidator(t *testing.T) {
	assert.False(t, oauthAppRegistrationTestStringErrors(t, "scopes", "vso.work"))
	assert.False(t, oauthAppRegistrationTestStringErrors(t, "scopes", "vso.work vso.code_write"))
	for _, bad := range []string{"", " vso.work", "vso.work ", "vso.work  vso.code"} {
		assert.True(t, oauthAppRegistrationTestStringErrors(t, "scopes", bad), bad)
	}
}

func TestOAuthAppRegistration_RedirectURIAndTenantValidators(t *testing.T) {
	assert.False(t, oauthAppRegistrationTestSetErrors(t, "redirect_uris", "https://app.contoso.example/cb", "contoso-app://callback"))
	assert.True(t, oauthAppRegistrationTestSetErrors(t, "redirect_uris", "/relative/path"))
	assert.True(t, oauthAppRegistrationTestSetErrors(t, "redirect_uris", "https://ok.example", "has space"))

	assert.False(t, oauthAppRegistrationTestSetErrors(t, "tenant_ids", oauthAppRegistrationTestTenant.String()))
	assert.True(t, oauthAppRegistrationTestSetErrors(t, "tenant_ids", "contoso.onmicrosoft.com"))
	assert.True(t, oauthAppRegistrationTestSetErrors(t, "tenant_ids", oauthAppRegistrationTestTenant.String(), "nope"))
}

func TestOAuthAppRegistration_PublicKeyValidator(t *testing.T) {
	const body = "MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA"
	assert.False(t, oauthAppRegistrationTestStringErrors(t, "public_key", body))
	assert.False(t, oauthAppRegistrationTestStringErrors(t, "public_key", "-----BEGIN CERTIFICATE-----\n"+body+"\n-----END CERTIFICATE-----\n"))
	assert.False(t, oauthAppRegistrationTestStringErrors(t, "public_key", body[:20]+"\n"+body[20:]))
	assert.True(t, oauthAppRegistrationTestStringErrors(t, "public_key", ""))
	assert.True(t, oauthAppRegistrationTestStringErrors(t, "public_key", "-----BEGIN CERTIFICATE-----\n-----END CERTIFICATE-----"))
	assert.True(t, oauthAppRegistrationTestStringErrors(t, "public_key", "not base64 !!!"))
}

func TestOAuthAppRegistrationExpand_RejectsABadTenantID(t *testing.T) {
	plan := oauthAppRegistrationTestPlan()
	plan.TenantIDs = oauthAppRegistrationTestSet("nope")
	_, diags := oauthAppRegistrationExpand(context.Background(), plan, nil)
	assert.True(t, diags.HasError())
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
