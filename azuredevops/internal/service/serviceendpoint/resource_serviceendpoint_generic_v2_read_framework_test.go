//go:build all || serviceendpoint_generic_v2

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gv2Read(t *testing.T, r *ServiceEndpointGenericV2Resource, state tfsdk.State) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func TestGenericV2_ReadRefreshesNonSecretAuthParameters(t *testing.T) {
	r, se := gv2Resource(t)
	ep := gv2Endpoint(gv2Owner)
	ep.Authorization.Parameters = &map[string]string{"username": "changed-outside", "password": ""}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)

	resp := gv2Read(t, r, gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType))))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := seGenericV2MapToStringMap(context.Background(), gv2Model(t, resp.State).AuthorizationParams)
	assert.Equal(t, map[string]string{"username": "changed-outside", "password": "secret"}, got,
		"a reported parameter is refreshed; a secret the service never returns keeps its value")
}

func TestGenericV2_ReadKeepsAuthParametersTheServiceOmits(t *testing.T) {
	r, se := gv2Resource(t)
	ep := gv2Endpoint(gv2Owner)
	ep.Authorization.Parameters = nil
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)

	resp := gv2Read(t, r, gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType))))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"username": "alice", "password": "secret"},
		seGenericV2MapToStringMap(context.Background(), gv2Model(t, resp.State).AuthorizationParams))
}

func TestGenericV2_ReadDetectsClearedData(t *testing.T) {
	r, se := gv2Resource(t)
	ep := gv2Endpoint(gv2Owner)
	ep.Data = nil // data cleared outside Terraform
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)

	state := gv2Stored(t, types.SetNull(types.StringType))
	state.Parameters = gv2StrMap(t, map[string]string{"stale": "value"})
	resp := gv2Read(t, r, gv2StateOf(t, state))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, gv2Model(t, resp.State).Parameters.Elements(), "stale data must not persist in state")
}

func TestGenericV2_ReadReportsSharingAndEnvelope(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA, gv2ShareB), nil).Times(3)

	// never configured and now shared: the difference surfaces
	resp := gv2Read(t, r, gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType))))
	got := gv2Model(t, resp.State)
	assert.ElementsMatch(t, []string{gv2ShareA.String(), gv2ShareB.String()}, gv2SetValues(t, got.SharedProjectIDs), "the owning project is not listed")
	assert.True(t, got.IsShared.ValueBool())
	assert.True(t, got.IsReady.ValueBool())
	assert.Equal(t, "library", got.Owner.ValueString())
	assert.Equal(t, "a@example.com", got.CreatedBy.Attributes()["unique_name"].(types.String).ValueString())

	// a configured spelling in capitals is kept when the same projects are shared
	upper := gv2Stored(t, gv2StrSet(t, "BBBBBBBB-BBBB-BBBB-BBBB-BBBBBBBBBBBB", gv2ShareB.String()))
	resp = gv2Read(t, r, gv2StateOf(t, upper))
	assert.True(t, gv2Model(t, resp.State).SharedProjectIDs.Equal(upper.SharedProjectIDs))

	// sharing removed outside Terraform from a configured set
	resp = gv2Read(t, r, gv2StateOf(t, gv2Stored(t, gv2StrSet(t, gv2ShareA.String()))))
	assert.ElementsMatch(t, []string{gv2ShareA.String(), gv2ShareB.String()}, gv2SetValues(t, gv2Model(t, resp.State).SharedProjectIDs))
}

func TestGenericV2_ReadNothingSharedKeepsNullOrEmpty(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil).Times(2)

	resp := gv2Read(t, r, gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType))))
	assert.True(t, gv2Model(t, resp.State).SharedProjectIDs.IsNull())

	resp = gv2Read(t, r, gv2StateOf(t, gv2Stored(t, gv2StrSet(t))))
	got := gv2Model(t, resp.State).SharedProjectIDs
	assert.False(t, got.IsNull())
	assert.Empty(t, got.Elements())
}

func TestGenericV2_ReadGoneAndErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		ep      *serviceendpoint.ServiceEndpoint
		err     error
		removed bool
		failed  bool
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}, removed: true},
		"empty body": {removed: true},
		"500":        {err: azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")}, failed: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, se := gv2Resource(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.ep, tc.err)
			resp := gv2Read(t, r, gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType))))
			assert.Equal(t, tc.failed, resp.Diagnostics.HasError())
			assert.Equal(t, tc.removed, resp.State.Raw.IsNull())
		})
	}
}

// ── import ────────────────────────────────────────────────────────────────────

func TestGenericV2_ImportThenReadAdoptsReportedParameters(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a serviceendpoint.GetServiceEndpointDetailsArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, gv2EpID, *a.EndpointId)
			assert.Equal(t, gv2Owner.String(), *a.Project)
			return gv2Endpoint(gv2Owner, gv2ShareA), nil
		},
	)

	sch, typ := gv2Schema(t)
	imp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: gv2Owner.String() + "/" + gv2EpID.String()}, imp)
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

	resp := gv2Read(t, r, imp.State)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := gv2Model(t, resp.State)
	assert.Equal(t, gv2Owner.String(), got.ProjectID.ValueString())
	assert.Equal(t, "ep-name", got.Name.ValueString())
	assert.Equal(t, "generic", got.Type.ValueString())
	assert.Equal(t, map[string]string{"username": "alice"}, seGenericV2MapToStringMap(context.Background(), got.AuthorizationParams),
		"secrets stay out: the service never returns them")
	assert.Equal(t, []string{gv2ShareA.String()}, gv2SetValues(t, got.SharedProjectIDs))
}

func TestGenericV2_ImportRejectsBadID(t *testing.T) {
	r, _ := gv2Resource(t)
	sch, typ := gv2Schema(t)
	for _, bad := range []string{"", gv2EpID.String(), "p/not-a-uuid", "p/" + gv2EpID.String() + "/x"} {
		imp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, imp)
		assert.True(t, imp.Diagnostics.HasError(), "id %q", bad)
	}
}

func TestGenericV2_OwnerIsOneSpellingForWritesAndReads(t *testing.T) {
	r, se := gv2Resource(t)
	ep := gv2Endpoint(gv2Owner)
	ep.Owner = converter.String("Library") // what a read returns
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	resp := gv2Read(t, r, gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType))))
	assert.Equal(t, "library", gv2Model(t, resp.State).Owner.ValueString())
}
