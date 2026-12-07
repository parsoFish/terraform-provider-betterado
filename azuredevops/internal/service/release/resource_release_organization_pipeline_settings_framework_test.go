//go:build all || release

package release

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseorgsettings"
)

// releaseOrgPipelineSettingsFakeClient is a scripted releaseorgsettings.Client: reads
// are answered from reads in order (the last one repeats), writes go to onUpdate.
type releaseOrgPipelineSettingsFakeClient struct {
	reads    []*releaseapi.OrgPipelineReleaseSettings
	readErr  error
	nextRead int
	updates  []bool
	onUpdate func(enforce bool) (*releaseapi.OrgPipelineReleaseSettings, error)
}

func (f *releaseOrgPipelineSettingsFakeClient) GetOrgPipelineReleaseSettings(context.Context) (*releaseapi.OrgPipelineReleaseSettings, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	i := f.nextRead
	if i >= len(f.reads) {
		i = len(f.reads) - 1
	} else {
		f.nextRead++
	}
	return f.reads[i], nil
}

func (f *releaseOrgPipelineSettingsFakeClient) UpdateOrgPipelineReleaseSettings(_ context.Context, args releaseorgsettings.UpdateOrgPipelineReleaseSettingsArgs) (*releaseapi.OrgPipelineReleaseSettings, error) {
	enforce := *args.NewSettings.OrgEnforceJobAuthScope
	f.updates = append(f.updates, enforce)
	if f.onUpdate == nil {
		return nil, nil
	}
	return f.onUpdate(enforce)
}

func releaseOrgPipelineSettingsServed(enforce, manage bool) *releaseapi.OrgPipelineReleaseSettings {
	return &releaseapi.OrgPipelineReleaseSettings{OrgEnforceJobAuthScope: &enforce, HasManagePipelinePoliciesPermission: &manage}
}

func releaseOrgPipelineSettingsTestResource(f *releaseOrgPipelineSettingsFakeClient) *releaseOrgPipelineSettingsResource {
	return &releaseOrgPipelineSettingsResource{client: &client.AggregatedClient{ReleaseOrgSettingsClient: f, Ctx: context.Background()}}
}

func releaseOrgPipelineSettingsFastSettle(t *testing.T) {
	t.Helper()
	timeout, interval := releaseOrgPipelineSettingsSettleTimeout, releaseOrgPipelineSettingsSettleInterval
	releaseOrgPipelineSettingsSettleTimeout, releaseOrgPipelineSettingsSettleInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() {
		releaseOrgPipelineSettingsSettleTimeout, releaseOrgPipelineSettingsSettleInterval = timeout, interval
	})
}

type releaseOrgPipelineSettingsFakePrivate map[string][]byte

func (p releaseOrgPipelineSettingsFakePrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return p[key], nil
}

func (p releaseOrgPipelineSettingsFakePrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	p[key] = value
	return nil
}

func releaseOrgPipelineSettingsPlan(enforce types.Bool) releaseOrgPipelineSettingsModel {
	return releaseOrgPipelineSettingsModel{
		ID:                                  types.StringUnknown(),
		OrgEnforceJobAuthScope:              enforce,
		HasManagePipelinePoliciesPermission: types.BoolUnknown(),
	}
}

func TestReleaseOrgPipelineSettings_Schema(t *testing.T) {
	var resp resource.SchemaResponse
	NewReleaseOrganizationPipelineSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())

	enforce := resp.Schema.Attributes["org_enforce_job_auth_scope"].(schema.BoolAttribute)
	assert.True(t, enforce.Optional)
	assert.True(t, enforce.Computed, "an unset value is the organization's")
	manage := resp.Schema.Attributes["has_manage_pipeline_policies_permission"].(schema.BoolAttribute)
	assert.True(t, manage.Computed)
	assert.False(t, manage.Optional)

	var meta resource.MetadataResponse
	NewReleaseOrganizationPipelineSettingsResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_release_organization_pipeline_settings", meta.TypeName)

	var dsResp datasource.SchemaResponse
	NewReleaseOrganizationPipelineSettingsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &dsResp)
	require.False(t, dsResp.Diagnostics.HasError(), "%v", dsResp.Diagnostics)
	for _, name := range []string{"id", "org_enforce_job_auth_scope", "has_manage_pipeline_policies_permission"} {
		assert.True(t, dsResp.Schema.Attributes[name].IsComputed(), name)
	}
}

func TestReleaseOrgPipelineSettings_Create_WritesThePlanAndTakesTheWriteResponse(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{
		reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(false, true)},
		onUpdate: func(enforce bool) (*releaseapi.OrgPipelineReleaseSettings, error) {
			return releaseOrgPipelineSettingsServed(enforce, true), nil
		},
	}
	private := releaseOrgPipelineSettingsFakePrivate{}
	diags, model := releaseOrgPipelineSettingsTestResource(f).create(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolValue(true)), private)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, model)
	assert.Equal(t, []bool{true}, f.updates)
	assert.Equal(t, releaseOrgPipelineSettingsID, model.ID.ValueString())
	assert.True(t, model.OrgEnforceJobAuthScope.ValueBool())
	assert.True(t, model.HasManagePipelinePoliciesPermission.ValueBool())
	assert.JSONEq(t, "false", string(private[releaseOrgPipelineSettingsOriginalKey]), "the organization's value before is kept for Delete")
}

// The service lags behind a write: the write response and the first reads still carry
// the old value. Create polls until the value shows and never builds state from the
// stale one.
func TestReleaseOrgPipelineSettings_Create_WaitsForAStaleRead(t *testing.T) {
	releaseOrgPipelineSettingsFastSettle(t)
	f := &releaseOrgPipelineSettingsFakeClient{
		reads: []*releaseapi.OrgPipelineReleaseSettings{
			releaseOrgPipelineSettingsServed(false, true), // the original
			releaseOrgPipelineSettingsServed(false, true), // stale
			releaseOrgPipelineSettingsServed(false, true), // stale
			releaseOrgPipelineSettingsServed(true, true),
		},
		onUpdate: func(bool) (*releaseapi.OrgPipelineReleaseSettings, error) {
			return releaseOrgPipelineSettingsServed(false, true), nil
		},
	}
	diags, model := releaseOrgPipelineSettingsTestResource(f).create(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolValue(true)), releaseOrgPipelineSettingsFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, model)
	assert.True(t, model.OrgEnforceJobAuthScope.ValueBool())
}

func TestReleaseOrgPipelineSettings_Create_FillsAPermissionTheWriteResponseLacks(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{
		reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(false, true)},
		onUpdate: func(enforce bool) (*releaseapi.OrgPipelineReleaseSettings, error) {
			return &releaseapi.OrgPipelineReleaseSettings{OrgEnforceJobAuthScope: &enforce}, nil
		},
	}
	diags, model := releaseOrgPipelineSettingsTestResource(f).create(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolValue(true)), releaseOrgPipelineSettingsFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, model.OrgEnforceJobAuthScope.ValueBool())
	assert.False(t, model.HasManagePipelinePoliciesPermission.IsNull())
	assert.False(t, model.HasManagePipelinePoliciesPermission.IsUnknown())
}

// A value the service never applies (an organization policy pins it) is an error and the
// resource is still stored with what the service holds, so a destroy restores the original.
func TestReleaseOrgPipelineSettings_Create_UnappliedValueTimesOut(t *testing.T) {
	releaseOrgPipelineSettingsFastSettle(t)
	f := &releaseOrgPipelineSettingsFakeClient{
		reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(false, true)},
		onUpdate: func(bool) (*releaseapi.OrgPipelineReleaseSettings, error) {
			return releaseOrgPipelineSettingsServed(false, true), nil
		},
	}
	diags, model := releaseOrgPipelineSettingsTestResource(f).create(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolValue(true)), releaseOrgPipelineSettingsFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "org_enforce_job_auth_scope")
	require.NotNil(t, model)
	assert.False(t, model.OrgEnforceJobAuthScope.ValueBool())
	assert.False(t, model.HasManagePipelinePoliciesPermission.IsUnknown())
}

func TestReleaseOrgPipelineSettings_Create_UnsetValueWritesNothing(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(true, false)}}
	diags, model := releaseOrgPipelineSettingsTestResource(f).create(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolUnknown()), releaseOrgPipelineSettingsFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, f.updates)
	assert.True(t, model.OrgEnforceJobAuthScope.ValueBool(), "an unset value is the organization's")
	assert.False(t, model.HasManagePipelinePoliciesPermission.ValueBool())
}

func TestReleaseOrgPipelineSettings_Create_ErrorsBeforeTheWriteStoreNothing(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{readErr: errors.New("securityNamespace is null")}
	diags, model := releaseOrgPipelineSettingsTestResource(f).create(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolValue(true)), releaseOrgPipelineSettingsFakePrivate{})
	require.True(t, diags.HasError())
	assert.Nil(t, model)
	assert.Empty(t, f.updates)

	f = &releaseOrgPipelineSettingsFakeClient{
		reads:    []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(false, true)},
		onUpdate: func(bool) (*releaseapi.OrgPipelineReleaseSettings, error) { return nil, errors.New("forbidden") },
	}
	diags, model = releaseOrgPipelineSettingsTestResource(f).create(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolValue(true)), releaseOrgPipelineSettingsFakePrivate{})
	require.True(t, diags.HasError())
	assert.Nil(t, model, "a failed write changed nothing: nothing to track")
}

func TestReleaseOrgPipelineSettings_Apply_ContextCancelStopsThePoll(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(false, true)}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	enforce := true
	_, err := releaseOrgPipelineSettingsApply(ctx, f, &enforce)
	require.Error(t, err)
}

func TestReleaseOrgPipelineSettings_Delete_RestoresTheOriginalValue(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{
		reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(true, true)},
		onUpdate: func(enforce bool) (*releaseapi.OrgPipelineReleaseSettings, error) {
			return releaseOrgPipelineSettingsServed(enforce, true), nil
		},
	}
	private := releaseOrgPipelineSettingsFakePrivate{releaseOrgPipelineSettingsOriginalKey: []byte("false")}
	diags := releaseOrgPipelineSettingsTestResource(f).restore(context.Background(), private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []bool{false}, f.updates)
}

func TestReleaseOrgPipelineSettings_Delete_LeavesAnUnchangedOrUnrecordedValue(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(false, true)}}
	r := releaseOrgPipelineSettingsTestResource(f)

	diags := r.restore(context.Background(), releaseOrgPipelineSettingsFakePrivate{releaseOrgPipelineSettingsOriginalKey: []byte("false")})
	require.False(t, diags.HasError())
	diags = r.restore(context.Background(), releaseOrgPipelineSettingsFakePrivate{}) // imported: nothing recorded
	require.False(t, diags.HasError())
	assert.Empty(t, f.updates)

	diags = r.restore(context.Background(), releaseOrgPipelineSettingsFakePrivate{releaseOrgPipelineSettingsOriginalKey: []byte("nope")})
	assert.True(t, diags.HasError(), "a corrupt record is an error, not a silent skip")
}

func releaseOrgPipelineSettingsSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewReleaseOrganizationPipelineSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp.Schema
}

func TestReleaseOrgPipelineSettings_Read_NotFoundRemovesTheResource(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: releaseOrgPipelineSettingsIntPtr(http.StatusNotFound)}
	r := releaseOrgPipelineSettingsTestResource(&releaseOrgPipelineSettingsFakeClient{readErr: notFound})
	s := releaseOrgPipelineSettingsSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	resp := resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	state := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, state.Set(context.Background(), releaseOrgPipelineSettingsFlatten(releaseOrgPipelineSettingsServed(true, true))).HasError())
	resp.State = state
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 is a deletion outside Terraform")
}

func TestReleaseOrgPipelineSettings_Read_OtherErrorsAreReturned(t *testing.T) {
	badRequest := azuredevops.WrappedError{StatusCode: releaseOrgPipelineSettingsIntPtr(http.StatusBadRequest)}
	r := releaseOrgPipelineSettingsTestResource(&releaseOrgPipelineSettingsFakeClient{readErr: badRequest})
	s := releaseOrgPipelineSettingsSchema(t)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), releaseOrgPipelineSettingsFlatten(releaseOrgPipelineSettingsServed(true, true))).HasError())
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error that is not a 404 never removes the resource")
}

func TestReleaseOrgPipelineSettings_Import(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(true, false)}}
	r := releaseOrgPipelineSettingsTestResource(f)
	s := releaseOrgPipelineSettingsSchema(t)

	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: releaseOrgPipelineSettingsID}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got releaseOrgPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, releaseOrgPipelineSettingsID, got.ID.ValueString())
	assert.True(t, got.OrgEnforceJobAuthScope.ValueBool())
	assert.False(t, got.HasManagePipelinePoliciesPermission.ValueBool())

	bad := resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "something-else"}, &bad)
	assert.True(t, bad.Diagnostics.HasError(), "there is one set of settings: any other id is refused")
}

func releaseOrgPipelineSettingsIntPtr(i int) *int { return &i }

func TestReleaseOrgPipelineSettings_Update_WaitsForAStaleRead(t *testing.T) {
	releaseOrgPipelineSettingsFastSettle(t)
	f := &releaseOrgPipelineSettingsFakeClient{
		reads: []*releaseapi.OrgPipelineReleaseSettings{
			releaseOrgPipelineSettingsServed(true, true), // stale
			releaseOrgPipelineSettingsServed(false, true),
		},
		onUpdate: func(bool) (*releaseapi.OrgPipelineReleaseSettings, error) { return nil, nil }, // the write returns no body
	}
	r := releaseOrgPipelineSettingsTestResource(f)
	s := releaseOrgPipelineSettingsSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), releaseOrgPipelineSettingsPlan(types.BoolValue(false))).HasError())
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got releaseOrgPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.OrgEnforceJobAuthScope.ValueBool())
	assert.Equal(t, []bool{false}, f.updates)
}

func TestReleaseOrgPipelineSettingsDataSource_Read(t *testing.T) {
	f := &releaseOrgPipelineSettingsFakeClient{reads: []*releaseapi.OrgPipelineReleaseSettings{releaseOrgPipelineSettingsServed(true, false)}}
	d := &releaseOrgPipelineSettingsDataSource{client: &client.AggregatedClient{ReleaseOrgSettingsClient: f, Ctx: context.Background()}}
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got releaseOrgPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, releaseOrgPipelineSettingsID, got.ID.ValueString())
	assert.True(t, got.OrgEnforceJobAuthScope.ValueBool())
	assert.False(t, got.HasManagePipelinePoliciesPermission.ValueBool())

	failing := &releaseOrgPipelineSettingsDataSource{client: &client.AggregatedClient{ReleaseOrgSettingsClient: &releaseOrgPipelineSettingsFakeClient{readErr: errors.New("boom")}, Ctx: context.Background()}}
	bad := datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	failing.Read(context.Background(), datasource.ReadRequest{}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}
