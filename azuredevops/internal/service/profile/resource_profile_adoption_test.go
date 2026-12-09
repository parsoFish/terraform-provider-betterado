//go:build all || profile

package profile

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// profileTestStore is an in-memory stand-in for the framework's private state.
type profileTestStore map[string][]byte

func (s profileTestStore) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return s[key], nil
}

func (s profileTestStore) SetKey(_ context.Context, key string, v []byte) diag.Diagnostics {
	s[key] = v
	return nil
}

// profileTestCreateWith runs Create's logic with the given private state.
func profileTestCreateWith(t *testing.T, r *profileResource, store profileTestStore, cfg map[string]tftypes.Value) (profileResourceModel, *resource.CreateResponse) {
	t.Helper()
	sch, objType := profileResSchema(t, r)
	vals := map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "public_alias": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"revision": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue), "time_stamp": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	}
	for _, name := range []string{"display_name", "email_address", "country_name", "profile_state"} {
		vals[name] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	}
	vals["contact_with_offers"] = tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)
	for k, v := range cfg {
		vals[k] = v
	}
	plan := tfsdk.Plan{Schema: sch.Schema, Raw: profileResValues(objType, vals)}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	resp.Diagnostics.Append(r.create(context.Background(), plan, store, &resp.State)...)
	var m profileResourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &m).HasError())
	}
	return m, resp
}

func TestProfileResourceCreateRecordsThePriorSettings(t *testing.T) {
	f := newProfileResFake()
	store := profileTestStore{}
	_, resp := profileTestCreateWith(t, f.resource(t), store, map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.JSONEq(t,
		`{"display_name":"Fabrikam User","email_address":"user@fabrikam.example","country_name":"GB","contact_with_offers":false}`,
		string(store[profilePriorKey]), "the settings the profile had before Terraform wrote are recorded")
}

func TestProfileResourceCreateKeepsStateWhenTheConfirmationFails(t *testing.T) {
	f := newProfileResFake()
	f.stale = 1 << 30 // the write is accepted but no read ever shows it
	store := profileTestStore{}
	_, resp := profileTestCreateWith(t, f.resource(t), store, map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.True(t, resp.Diagnostics.HasError())
	require.NotEmpty(t, store[profilePriorKey], "the record survives a failed confirmation")
	require.False(t, resp.State.Raw.IsNull(), "state is saved before the confirmation so Terraform tracks the write")
}

func TestProfileResourceCreateRefusedWriteWritesNothingAndKeepsNoState(t *testing.T) {
	f := newProfileResFake()
	f.patchStatus = http.StatusMethodNotAllowed
	store := profileTestStore{}
	_, resp := profileTestCreateWith(t, f.resource(t), store, map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.True(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull(), "a write the service refused changed nothing, so nothing is tracked")
}

func TestProfileResourceDeletePutsTheRecordedSettingsBackAndReadsThemBack(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	store := profileTestStore{}
	_, resp := profileTestCreateWith(t, r, store, map[string]tftypes.Value{
		"display_name": profileStr("Contoso Web"),
		"country_name": profileStr("AU"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "Contoso Web", f.displayName)

	diags := r.restore(context.Background(), store)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, "Fabrikam User", f.displayName)
	require.Equal(t, "GB", f.country)
	patch := f.lastRequest(http.MethodPatch)
	require.NotNil(t, patch)
	require.NotContains(t, patch.Body, "EmailAddress", "a setting that already matches is not sent again")
}

func TestProfileResourceDeleteWithNothingChangedSendsNothing(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	store := profileTestStore{}
	_, resp := profileTestCreateWith(t, r, store, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	diags := r.restore(context.Background(), store)
	require.False(t, diags.HasError(), "%v", diags)
	require.Nil(t, f.lastRequest(http.MethodPatch))
}

func TestProfileResourceDeleteRefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	store := profileTestStore{}
	_, resp := profileTestCreateWith(t, r, store, map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	f.patchStatus = http.StatusForbidden

	diags := r.restore(context.Background(), store)
	require.True(t, diags.HasError())
	require.Contains(t, diags.Errors()[0].Detail(), "403")
}

func TestProfileResourceDeleteOfAnImportedResourceLeavesTheProfile(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	diags := r.restore(context.Background(), profileTestStore{})
	require.False(t, diags.HasError(), "%v", diags)
	require.Empty(t, f.requests)
}

// profileFailingStore refuses to save a record.
type profileFailingStore struct{ profileTestStore }

func (profileFailingStore) SetKey(context.Context, string, []byte) diag.Diagnostics {
	var d diag.Diagnostics
	d.AddError("private state", "the record cannot be saved")
	return d
}

func TestProfileResourceARecordThatCannotBeSavedStopsTheWrite(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	sch, objType := profileResSchema(t, r)
	vals := map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "public_alias": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"revision": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue), "time_stamp": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"email_address": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "country_name": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"profile_state": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "contact_with_offers": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue),
		"display_name": profileStr("Contoso Web"),
	}
	plan := tfsdk.Plan{Schema: sch.Schema, Raw: profileResValues(objType, vals)}
	state := tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}
	diags := r.create(context.Background(), plan, profileFailingStore{profileTestStore{}}, &state)
	require.True(t, diags.HasError())
	require.Nil(t, f.lastRequest(http.MethodPatch), "nothing is written when the record could not be saved")
}

// The record is of the whole profile, so a setting an update starts to manage is already in it:
// destroy puts it back too.
func TestProfileResourceTheRecordCoversASettingAnUpdateStartsToManage(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	store := profileTestStore{}
	created, resp := profileTestCreateWith(t, r, store, map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	plan := created
	plan.CountryName = types.StringValue("AU")
	var diags diag.Diagnostics
	_, ok := r.write(context.Background(), plan, created, false, &diags)
	require.True(t, ok, "%v", diags)
	require.Equal(t, "AU", f.country)

	require.False(t, r.restore(context.Background(), store).HasError())
	require.Equal(t, "Fabrikam User", f.displayName)
	require.Equal(t, "GB", f.country, "the setting the update started to manage is back too")
}
