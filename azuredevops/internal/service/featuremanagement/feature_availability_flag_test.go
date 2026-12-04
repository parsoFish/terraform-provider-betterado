//go:build all || featuremanagement

package featuremanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// featureAvailabilityFakeClient is a scripted featureavailability.Client.
type featureAvailabilityFakeClient struct {
	getResponses []*featureavailabilityapi.FeatureFlag // consumed in order, the last one repeats
	getErr       error
	patchResp    *featureavailabilityapi.FeatureFlag
	patchErr     error

	gets    int
	getKind []string
	patches []featureavailabilityapi.UpdateFeatureFlagArgs
}

func (f *featureAvailabilityFakeClient) nextGet(kind string) (*featureavailabilityapi.FeatureFlag, error) {
	f.getKind = append(f.getKind, kind)
	if f.getErr != nil {
		return nil, f.getErr
	}
	i := f.gets
	if i >= len(f.getResponses) {
		i = len(f.getResponses) - 1
	}
	f.gets++
	return f.getResponses[i], nil
}

func (f *featureAvailabilityFakeClient) GetAllFeatureFlags(context.Context, featureavailabilityapi.GetAllFeatureFlagsArgs) (*[]featureavailabilityapi.FeatureFlag, error) {
	return nil, errors.New("not used")
}

func (f *featureAvailabilityFakeClient) GetFeatureFlagByName(context.Context, featureavailabilityapi.GetFeatureFlagByNameArgs) (*featureavailabilityapi.FeatureFlag, error) {
	return f.nextGet("name")
}

func (f *featureAvailabilityFakeClient) GetFeatureFlagByNameAndUserEmail(context.Context, featureavailabilityapi.GetFeatureFlagByNameAndUserEmailArgs) (*featureavailabilityapi.FeatureFlag, error) {
	return f.nextGet("email")
}

func (f *featureAvailabilityFakeClient) GetFeatureFlagByNameAndUserId(context.Context, featureavailabilityapi.GetFeatureFlagByNameAndUserIdArgs) (*featureavailabilityapi.FeatureFlag, error) {
	return f.nextGet("id")
}

func (f *featureAvailabilityFakeClient) UpdateFeatureFlag(_ context.Context, args featureavailabilityapi.UpdateFeatureFlagArgs) (*featureavailabilityapi.FeatureFlag, error) {
	f.patches = append(f.patches, args)
	return f.patchResp, f.patchErr
}

func featureAvailabilityTestFlag(explicit, effective string) *featureavailabilityapi.FeatureFlag {
	name, desc := "Test.Flag", "a flag"
	return &featureavailabilityapi.FeatureFlag{Name: &name, Description: &desc, ExplicitState: &explicit, EffectiveState: &effective}
}

func featureAvailabilityTestStatusErr(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func featureAvailabilityTestResource(f *featureAvailabilityFakeClient) *FeatureAvailabilityFlagResource {
	return &FeatureAvailabilityFlagResource{
		client:         &client.AggregatedClient{FeatureAvailabilityClient: f},
		settleTimeout:  200 * time.Millisecond,
		settleInterval: time.Millisecond,
	}
}

func featureAvailabilityTestSchema(t *testing.T) frameworkresource.SchemaResponse {
	t.Helper()
	var resp frameworkresource.SchemaResponse
	NewFeatureAvailabilityFlagResource().Schema(context.Background(), frameworkresource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

// featureAvailabilityTestRaw builds a resource value; "" means null for strings.
func featureAvailabilityTestRaw(t *testing.T, m featureAvailabilityFlagResourceModel) tftypes.Value {
	t.Helper()
	sch := featureAvailabilityTestSchema(t).Schema
	objType := sch.Type().TerraformType(context.Background())
	str := func(v types.String) tftypes.Value {
		switch {
		case v.IsUnknown():
			return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		case v.IsNull():
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, v.ValueString())
	}
	b := tftypes.NewValue(tftypes.Bool, nil)
	if m.SetAtApplicationLevelAlso.IsUnknown() {
		b = tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)
	} else if !m.SetAtApplicationLevelAlso.IsNull() {
		b = tftypes.NewValue(tftypes.Bool, m.SetAtApplicationLevelAlso.ValueBool())
	}
	return tftypes.NewValue(objType, map[string]tftypes.Value{
		"id":                            str(m.ID),
		"name":                          str(m.Name),
		"explicit_state":                str(m.ExplicitState),
		"effective_state":               str(m.EffectiveState),
		"description":                   str(m.Description),
		"user_email":                    str(m.UserEmail),
		"set_at_application_level_also": b,
	})
}

func featureAvailabilityTestPlan(m featureAvailabilityFlagResourceModel) featureAvailabilityFlagResourceModel {
	m.ID = types.StringUnknown()
	m.EffectiveState = types.StringUnknown()
	m.Description = types.StringUnknown()
	return m
}

func featureAvailabilityTestModel(explicit string) featureAvailabilityFlagResourceModel {
	return featureAvailabilityFlagResourceModel{
		ID:                        types.StringNull(),
		Name:                      types.StringValue("Test.Flag"),
		ExplicitState:             types.StringValue(explicit),
		EffectiveState:            types.StringNull(),
		Description:               types.StringNull(),
		UserEmail:                 types.StringNull(),
		SetAtApplicationLevelAlso: types.BoolNull(),
	}
}

func TestFeatureAvailabilityFlagResource_metadata(t *testing.T) {
	var resp frameworkresource.MetadataResponse
	NewFeatureAvailabilityFlagResource().Metadata(context.Background(), frameworkresource.MetadataRequest{}, &resp)
	require.Equal(t, "betterado_feature_availability_flag", resp.TypeName)
	var dresp datasource.MetadataResponse
	NewFeatureAvailabilityFlagDataSource().Metadata(context.Background(), datasource.MetadataRequest{}, &dresp)
	require.Equal(t, "betterado_feature_availability_flag", dresp.TypeName)
}

func TestFeatureAvailabilityFlagResource_schema(t *testing.T) {
	attrs := featureAvailabilityTestSchema(t).Schema.Attributes
	for _, name := range []string{"id", "name", "explicit_state", "effective_state", "description", "user_email", "set_at_application_level_also"} {
		require.Contains(t, attrs, name)
	}
	require.True(t, attrs["name"].IsRequired())
	require.True(t, attrs["explicit_state"].IsRequired())
	require.True(t, attrs["effective_state"].IsComputed())
	require.True(t, attrs["description"].IsComputed())
	require.True(t, attrs["user_email"].IsOptional())
	require.True(t, attrs["set_at_application_level_also"].IsOptional())
}

func TestFeatureAvailabilityFlagStateValidator(t *testing.T) {
	v := featureAvailabilityFlagStateValidator()
	for _, tc := range []struct {
		value string
		ok    bool
	}{
		{"On", true},
		{"Off", true},
		{"Undefined", true},
		{"on", false},
		{"off", false},
		{"enabled", false},
		{"disabled", false},
		{"undefined", false},
		{"", false},
		{" On", false},
	} {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("explicit_state"), ConfigValue: types.StringValue(tc.value)}, resp)
		require.Equal(t, tc.ok, !resp.Diagnostics.HasError(), "value %q", tc.value)
	}
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("explicit_state"), ConfigValue: types.StringUnknown()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "an unknown value is not rejected")
}

func TestFeatureAvailabilityFlagUserIDValidator(t *testing.T) {
	v := featureAvailabilityFlagUserIDValidator()
	for value, ok := range map[string]bool{uuid.NewString(): true, "not-a-uuid": false, "": false} {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("user_id"), ConfigValue: types.StringValue(value)}, resp)
		require.Equal(t, ok, !resp.Diagnostics.HasError(), "value %q", value)
	}
}

func TestFeatureAvailabilityFlagDataSource_configValidators(t *testing.T) {
	require.Len(t, NewFeatureAvailabilityFlagDataSource().(*FeatureAvailabilityFlagDataSource).ConfigValidators(context.Background()), 1)
}

func TestFeatureAvailabilityFlagGet_routesByUser(t *testing.T) {
	f := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("On", "On")}}
	ctx := context.Background()
	for _, l := range []featureAvailabilityFlagLookup{
		{Name: "Test.Flag"},
		{Name: "Test.Flag", UserEmail: "a@example.invalid"},
		{Name: "Test.Flag", UserID: uuid.NewString()},
	} {
		_, err := featureAvailabilityFlagGet(ctx, f, l)
		require.NoError(t, err)
	}
	require.Equal(t, []string{"name", "email", "id"}, f.getKind)

	_, err := featureAvailabilityFlagGet(ctx, f, featureAvailabilityFlagLookup{Name: "Test.Flag", UserID: "nope"})
	require.Error(t, err)
}

func TestFeatureAvailabilityFlagSettle(t *testing.T) {
	ctx := context.Background()
	lookup := featureAvailabilityFlagLookup{Name: "Test.Flag"}

	t.Run("write response already shows the state: no read", func(t *testing.T) {
		f := &featureAvailabilityFakeClient{getErr: errors.New("must not read")}
		v, err := featureAvailabilityFlagSettle(ctx, f, lookup, featureAvailabilityTestFlag("On", "On"), "On", time.Second, time.Millisecond)
		require.NoError(t, err)
		require.Equal(t, "On", v.ExplicitState)
		require.Zero(t, len(f.getKind))
	})

	t.Run("stale read is polled until it reflects the write", func(t *testing.T) {
		f := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{
			featureAvailabilityTestFlag("Undefined", "On"),
			featureAvailabilityTestFlag("Undefined", "On"),
			featureAvailabilityTestFlag("Off", "Off"),
		}}
		v, err := featureAvailabilityFlagSettle(ctx, f, lookup, featureAvailabilityTestFlag("Undefined", "On"), "Off", time.Second, time.Millisecond)
		require.NoError(t, err)
		require.Equal(t, "Off", v.ExplicitState)
		require.Equal(t, "Off", v.EffectiveState)
		require.Len(t, f.getKind, 3)
	})

	t.Run("a read that never catches up is a clear error", func(t *testing.T) {
		f := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Undefined", "On")}}
		_, err := featureAvailabilityFlagSettle(ctx, f, lookup, nil, "Off", 20*time.Millisecond, time.Millisecond)
		require.ErrorContains(t, err, `still reads explicit state "Undefined"`)
	})

	t.Run("a cancelled context stops the wait", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		f := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Undefined", "On")}}
		_, err := featureAvailabilityFlagSettle(cctx, f, lookup, nil, "Off", time.Minute, time.Hour)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("a read error is returned", func(t *testing.T) {
		f := &featureAvailabilityFakeClient{getErr: errors.New("boom")}
		_, err := featureAvailabilityFlagSettle(ctx, f, lookup, nil, "On", time.Second, time.Millisecond)
		require.ErrorContains(t, err, "boom")
	})
}

func TestFeatureAvailabilityFlagResource_createSendsPatchAndBuildsStateFromStaleRead(t *testing.T) {
	f := &featureAvailabilityFakeClient{
		patchResp: featureAvailabilityTestFlag("Undefined", "On"), // stale write response
		getResponses: []*featureavailabilityapi.FeatureFlag{
			featureAvailabilityTestFlag("Undefined", "On"),
			featureAvailabilityTestFlag("Off", "Off"),
		},
	}
	r := featureAvailabilityTestResource(f)
	sch := featureAvailabilityTestSchema(t).Schema
	plan := featureAvailabilityTestPlan(featureAvailabilityTestModel("Off"))
	plan.SetAtApplicationLevelAlso = types.BoolValue(true)
	plan.UserEmail = types.StringValue("someone@example.invalid")

	resp := frameworkresource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), frameworkresource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: featureAvailabilityTestRaw(t, plan)}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.patches, 1)
	require.Equal(t, "Test.Flag", *f.patches[0].Name)
	require.Equal(t, "Off", *f.patches[0].State.State)
	require.Equal(t, "someone@example.invalid", *f.patches[0].UserEmail)
	require.True(t, *f.patches[0].SetAtApplicationLevelAlso)
	require.Equal(t, []string{"email", "email"}, f.getKind)

	var got featureAvailabilityFlagResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, "Test.Flag", got.ID.ValueString())
	require.Equal(t, "Off", got.ExplicitState.ValueString())
	require.Equal(t, "Off", got.EffectiveState.ValueString())
	require.Equal(t, "a flag", got.Description.ValueString())
	require.True(t, got.SetAtApplicationLevelAlso.ValueBool(), "the write-time option is kept as configured")
}

func TestFeatureAvailabilityFlagResource_createPatchErrorIsReturned(t *testing.T) {
	f := &featureAvailabilityFakeClient{patchErr: featureAvailabilityTestStatusErr(http.StatusForbidden)}
	r := featureAvailabilityTestResource(f)
	sch := featureAvailabilityTestSchema(t).Schema
	resp := frameworkresource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), frameworkresource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: featureAvailabilityTestRaw(t, featureAvailabilityTestPlan(featureAvailabilityTestModel("On")))}}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Empty(t, f.getKind, "no read follows a failed write")
}

func featureAvailabilityTestState(t *testing.T, m featureAvailabilityFlagResourceModel) tfsdk.State {
	t.Helper()
	sch := featureAvailabilityTestSchema(t).Schema
	return tfsdk.State{Schema: sch, Raw: featureAvailabilityTestRaw(t, m)}
}

func featureAvailabilityTestStored(explicit string) featureAvailabilityFlagResourceModel {
	m := featureAvailabilityTestModel(explicit)
	m.ID = types.StringValue("Test.Flag")
	m.EffectiveState = types.StringValue("On")
	m.Description = types.StringValue("a flag")
	return m
}

func TestFeatureAvailabilityFlagResource_read(t *testing.T) {
	ctx := context.Background()

	t.Run("refreshes the states", func(t *testing.T) {
		f := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Off", "Off")}}
		resp := frameworkresource.ReadResponse{State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On"))}
		featureAvailabilityTestResource(f).Read(ctx, frameworkresource.ReadRequest{State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On"))}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got featureAvailabilityFlagResourceModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		require.Equal(t, "Off", got.ExplicitState.ValueString())
		require.Equal(t, "Off", got.EffectiveState.ValueString())
	})

	t.Run("404 removes the resource", func(t *testing.T) {
		f := &featureAvailabilityFakeClient{getErr: featureAvailabilityTestStatusErr(http.StatusNotFound)}
		resp := frameworkresource.ReadResponse{State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On"))}
		featureAvailabilityTestResource(f).Read(ctx, frameworkresource.ReadRequest{State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On"))}, &resp)
		require.False(t, resp.Diagnostics.HasError())
		require.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
	})

	t.Run("another error is a diagnostic, not a removal", func(t *testing.T) {
		f := &featureAvailabilityFakeClient{getErr: featureAvailabilityTestStatusErr(http.StatusForbidden)}
		resp := frameworkresource.ReadResponse{State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On"))}
		featureAvailabilityTestResource(f).Read(ctx, frameworkresource.ReadRequest{State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On"))}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		require.False(t, resp.State.Raw.IsNull())
	})
}

func TestFeatureAvailabilityFlagResource_updateAndDelete(t *testing.T) {
	ctx := context.Background()

	f := &featureAvailabilityFakeClient{
		patchResp:    featureAvailabilityTestFlag("Off", "Off"),
		getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Off", "Off")},
	}
	r := featureAvailabilityTestResource(f)
	sch := featureAvailabilityTestSchema(t).Schema
	plan := featureAvailabilityTestStored("Off")
	plan.EffectiveState = types.StringUnknown()
	uresp := frameworkresource.UpdateResponse{State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On"))}
	r.Update(ctx, frameworkresource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: sch, Raw: featureAvailabilityTestRaw(t, plan)},
		State: featureAvailabilityTestState(t, featureAvailabilityTestStored("On")),
	}, &uresp)
	require.False(t, uresp.Diagnostics.HasError(), "%v", uresp.Diagnostics)
	require.Equal(t, "Off", *f.patches[0].State.State)
	require.Empty(t, f.getKind, "the write response already showed the new state")

	// Delete resets to Undefined, for the same user and application-level option.
	stored := featureAvailabilityTestStored("Off")
	stored.UserEmail = types.StringValue("someone@example.invalid")
	stored.SetAtApplicationLevelAlso = types.BoolValue(true)
	dresp := frameworkresource.DeleteResponse{}
	r.Delete(ctx, frameworkresource.DeleteRequest{State: featureAvailabilityTestState(t, stored)}, &dresp)
	require.False(t, dresp.Diagnostics.HasError())
	require.Len(t, f.patches, 2)
	require.Equal(t, "Undefined", *f.patches[1].State.State)
	require.Equal(t, "someone@example.invalid", *f.patches[1].UserEmail)
	require.True(t, *f.patches[1].SetAtApplicationLevelAlso)

	// A flag that is already gone is a successful delete; any other error is not.
	f.patchErr = featureAvailabilityTestStatusErr(http.StatusNotFound)
	gone := frameworkresource.DeleteResponse{}
	r.Delete(ctx, frameworkresource.DeleteRequest{State: featureAvailabilityTestState(t, stored)}, &gone)
	require.False(t, gone.Diagnostics.HasError())
	f.patchErr = featureAvailabilityTestStatusErr(http.StatusForbidden)
	denied := frameworkresource.DeleteResponse{}
	r.Delete(ctx, frameworkresource.DeleteRequest{State: featureAvailabilityTestState(t, stored)}, &denied)
	require.True(t, denied.Diagnostics.HasError())
}

func TestFeatureAvailabilityFlagResource_importState(t *testing.T) {
	ctx := context.Background()
	r := NewFeatureAvailabilityFlagResource().(*FeatureAvailabilityFlagResource)
	sch := featureAvailabilityTestSchema(t).Schema
	resp := frameworkresource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.ImportState(ctx, frameworkresource.ImportStateRequest{ID: "Test.Flag"}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id, name types.String
	require.False(t, resp.State.GetAttribute(ctx, path.Root("id"), &id).HasError())
	require.False(t, resp.State.GetAttribute(ctx, path.Root("name"), &name).HasError())
	require.Equal(t, "Test.Flag", id.ValueString())
	require.Equal(t, "Test.Flag", name.ValueString())

	empty := frameworkresource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.ImportState(ctx, frameworkresource.ImportStateRequest{ID: ""}, &empty)
	require.True(t, empty.Diagnostics.HasError())
}

func TestFeatureAvailabilityFlagDataSource_read(t *testing.T) {
	ctx := context.Background()
	var sresp datasource.SchemaResponse
	NewFeatureAvailabilityFlagDataSource().Schema(ctx, datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	sch := sresp.Schema
	objType := sch.Type().TerraformType(ctx)
	null := tftypes.NewValue(tftypes.String, nil)
	config := func(name, email, id string) tfsdk.Config {
		s := func(v string) tftypes.Value {
			if v == "" {
				return null
			}
			return tftypes.NewValue(tftypes.String, v)
		}
		return tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, map[string]tftypes.Value{
			"id": null, "name": s(name), "user_email": s(email), "user_id": s(id),
			"explicit_state": null, "effective_state": null, "description": null,
		})}
	}
	read := func(f *featureAvailabilityFakeClient, cfg tfsdk.Config) datasource.ReadResponse {
		d := &FeatureAvailabilityFlagDataSource{client: &client.AggregatedClient{FeatureAvailabilityClient: f}}
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: cfg}, &resp)
		return resp
	}

	f := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Undefined", "On")}}
	resp := read(f, config("Test.Flag", "", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got featureAvailabilityFlagDataModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	require.Equal(t, "Test.Flag", got.ID.ValueString())
	require.Equal(t, "Undefined", got.ExplicitState.ValueString())
	require.Equal(t, "On", got.EffectiveState.ValueString())
	require.Equal(t, "a flag", got.Description.ValueString())

	byID := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Off", "On")}}
	resp = read(byID, config("Test.Flag", "", uuid.NewString()))
	require.False(t, resp.Diagnostics.HasError())
	require.Equal(t, []string{"id"}, byID.getKind)

	byEmail := &featureAvailabilityFakeClient{getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Off", "On")}}
	resp = read(byEmail, config("Test.Flag", "someone@example.invalid", ""))
	require.False(t, resp.Diagnostics.HasError())
	require.Equal(t, []string{"email"}, byEmail.getKind)

	missing := &featureAvailabilityFakeClient{getErr: featureAvailabilityTestStatusErr(http.StatusNotFound)}
	resp = read(missing, config("Nope.Flag", "", ""))
	require.True(t, resp.Diagnostics.HasError(), "a missing flag is an error for a data source")
}
