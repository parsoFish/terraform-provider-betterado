//go:build all || serviceendpoint_generic_v2

package serviceendpoint

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	gv2Owner   = uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	gv2ShareA  = uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	gv2ShareB  = uuid.MustParse("cccccccc-cccc-cccc-cccc-cccccccccccc")
	gv2EpID    = uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd")
	gv2NotFind = azuredevops.WrappedError{StatusCode: converter.Int(404)}
)

// ── harness ───────────────────────────────────────────────────────────────────

func gv2Resource(t *testing.T) (*ServiceEndpointGenericV2Resource, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	se := azdosdkmocks.NewMockServiceendpointClient(ctrl)
	co := azdosdkmocks.NewMockCoreClient(ctrl)
	r := &ServiceEndpointGenericV2Resource{
		client:          &client.AggregatedClient{ServiceEndpointClient: se, CoreClient: co, Ctx: context.Background()},
		sharingTimeout:  300 * time.Millisecond,
		sharingInterval: 10 * time.Millisecond,
	}
	return r, se
}

func gv2Schema(t *testing.T) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&ServiceEndpointGenericV2Resource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp, resp.Schema.Type().TerraformType(context.Background())
}

func gv2StrMap(t *testing.T, m map[string]string) types.Map {
	t.Helper()
	v, diags := types.MapValueFrom(context.Background(), types.StringType, m)
	require.False(t, diags.HasError())
	return v
}

func gv2StrSet(t *testing.T, ids ...string) types.Set {
	t.Helper()
	v, diags := types.SetValueFrom(context.Background(), types.StringType, append([]string{}, ids...))
	require.False(t, diags.HasError())
	return v
}

// gv2Planned is the model Terraform hands to Create: configured values known,
// every computed attribute unknown.
func gv2Planned(t *testing.T) serviceEndpointGenericV2Model {
	t.Helper()
	return serviceEndpointGenericV2Model{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(gv2Owner.String()),
		Name:                types.StringValue("ep-name"),
		Description:         types.StringValue("ep description"),
		Type:                types.StringValue("generic"),
		ServerURL:           types.StringValue("https://example.com"),
		AuthorizationScheme: types.StringValue("UsernamePassword"),
		AuthorizationParams: gv2StrMap(t, map[string]string{"username": "alice", "password": "secret"}),
		Parameters:          types.MapUnknown(types.StringType),
		SharedProjectIDs:    types.SetNull(types.StringType),
		IsReady:             types.BoolUnknown(),
		IsShared:            types.BoolUnknown(),
		Owner:               types.StringUnknown(),
		CreatedBy:           types.ObjectUnknown(seGenericV2CreatedByAttrTypes),
	}
}

// gv2Stored is a model as held in state after a successful apply.
func gv2Stored(t *testing.T, shared types.Set) serviceEndpointGenericV2Model {
	m := gv2Planned(t)
	m.ID = types.StringValue(gv2EpID.String())
	m.Parameters = gv2StrMap(t, map[string]string{})
	m.SharedProjectIDs = shared
	m.IsReady = types.BoolValue(true)
	m.IsShared = types.BoolValue(!shared.IsNull() && len(shared.Elements()) > 0)
	m.Owner = types.StringValue("library")
	m.CreatedBy = types.ObjectNull(seGenericV2CreatedByAttrTypes)
	return m
}

func gv2PlanOf(t *testing.T, m serviceEndpointGenericV2Model) tfsdk.Plan {
	t.Helper()
	sch, _ := gv2Schema(t)
	plan := tfsdk.Plan{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func gv2StateOf(t *testing.T, m serviceEndpointGenericV2Model) tfsdk.State {
	t.Helper()
	sch, _ := gv2Schema(t)
	st := tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func gv2EmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	sch, typ := gv2Schema(t)
	return tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}
}

func gv2Model(t *testing.T, st tfsdk.State) serviceEndpointGenericV2Model {
	t.Helper()
	var m serviceEndpointGenericV2Model
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func gv2Refs(ids ...uuid.UUID) *[]serviceendpoint.ServiceEndpointProjectReference {
	refs := make([]serviceendpoint.ServiceEndpointProjectReference, 0, len(ids))
	for _, id := range ids {
		id := id
		refs = append(refs, serviceendpoint.ServiceEndpointProjectReference{ProjectReference: &serviceendpoint.ProjectReference{Id: &id}})
	}
	return &refs
}

func gv2Endpoint(refs ...uuid.UUID) *serviceendpoint.ServiceEndpoint {
	id := gv2EpID
	ready, shared := true, len(refs) > 1
	return &serviceendpoint.ServiceEndpoint{
		Id: &id, Name: converter.String("ep-name"), Description: converter.String("ep description"),
		Type: converter.String("generic"), Url: converter.String("https://example.com"),
		Owner: converter.String("library"), IsReady: &ready, IsShared: &shared,
		CreatedBy: &webapi.IdentityRef{Id: converter.String("user-1"), DisplayName: converter.String("A User"), UniqueName: converter.String("a@example.com")},
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("UsernamePassword"),
			Parameters: &map[string]string{"username": "alice", "password": ""},
		},
		ServiceEndpointProjectReferences: gv2Refs(refs...),
	}
}

func gv2Create(t *testing.T, r *ServiceEndpointGenericV2Resource, m serviceEndpointGenericV2Model) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: gv2EmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: gv2PlanOf(t, m)}, resp)
	return resp
}

func gv2Update(t *testing.T, r *ServiceEndpointGenericV2Resource, plan, state serviceEndpointGenericV2Model) *resource.UpdateResponse {
	t.Helper()
	resp := &resource.UpdateResponse{State: gv2StateOf(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: gv2PlanOf(t, plan), State: gv2StateOf(t, state)}, resp)
	return resp
}

func gv2SetValues(t *testing.T, s types.Set) []string {
	t.Helper()
	var out []string
	require.False(t, s.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func gv2RefIDs(refs *[]serviceendpoint.ServiceEndpointProjectReference) []string {
	out := []string{}
	if refs == nil {
		return out
	}
	for _, r := range *refs {
		out = append(out, r.ProjectReference.Id.String())
	}
	return out
}

// ── schema and validators ─────────────────────────────────────────────────────

func TestGenericV2_ServerURLAcceptsAnyScheme(t *testing.T) {
	sch, _ := gv2Schema(t)
	attr := sch.Schema.Attributes["server_url"]
	run := func(value string) bool {
		failed := false
		for _, v := range attr.(interface{ StringValidators() []validator.String }).StringValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("server_url"), ConfigValue: types.StringValue(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	for _, ok := range []string{"https://github.com", "http://h", "ssh://host:22", "svn://repo/trunk", "tcp:fabric:19000", "git+ssh://h/x"} {
		assert.False(t, run(ok), ok)
	}
	for _, bad := range []string{"", "github.com", "://x", "http:", "1http://x", "https //x"} {
		assert.True(t, run(bad), "%q", bad)
	}
}

func TestGenericV2_SchemaAdditions(t *testing.T) {
	sch, _ := gv2Schema(t)
	a := sch.Schema.Attributes
	assert.True(t, a["shared_project_ids"].IsOptional())
	assert.False(t, a["shared_project_ids"].IsComputed())
	for _, n := range []string{"is_ready", "is_shared", "owner", "created_by"} {
		assert.True(t, a[n].IsComputed(), n)
		assert.False(t, a[n].IsOptional(), n)
	}
	assert.True(t, a["authorization_parameters"].IsSensitive())
	// no attribute is renamed or removed
	for _, n := range []string{"id", "project_id", "name", "description", "type", "server_url", "authorization_scheme", "authorization_parameters", "parameters"} {
		assert.Contains(t, a, n)
	}
}

func TestGenericV2_ValidateConfigRejectsOwningProject(t *testing.T) {
	sch, _ := gv2Schema(t)
	validate := func(shared types.Set) bool {
		m := gv2Planned(t)
		m.SharedProjectIDs = shared
		cfg := tfsdk.Config{Schema: sch.Schema, Raw: gv2PlanOf(t, m).Raw}
		resp := &resource.ValidateConfigResponse{}
		(&ServiceEndpointGenericV2Resource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: cfg}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, validate(types.SetNull(types.StringType)))
	assert.False(t, validate(gv2StrSet(t, gv2ShareA.String())))
	assert.True(t, validate(gv2StrSet(t, gv2ShareA.String(), gv2Owner.String())))

	// an element that is not known yet (a project created in the same configuration) is skipped, not an error
	withUnknown, diags := types.SetValue(types.StringType, []attr.Value{types.StringUnknown(), types.StringValue(gv2ShareA.String())})
	require.False(t, diags.HasError())
	assert.False(t, validate(withUnknown))
}

// ── create ────────────────────────────────────────────────────────────────────

func TestGenericV2_CreateSharesWithEveryProject(t *testing.T) {
	r, se := gv2Resource(t)
	var sent *serviceendpoint.ServiceEndpoint
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			sent = a.Endpoint
			return gv2Endpoint(gv2Owner, gv2ShareA, gv2ShareB), nil
		},
	)
	// the write's own response already lists the sharing: no read is expected

	m := gv2Planned(t)
	m.SharedProjectIDs = gv2StrSet(t, gv2ShareB.String(), gv2ShareA.String())
	resp := gv2Create(t, r, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []string{gv2Owner.String(), gv2ShareA.String(), gv2ShareB.String()}, gv2RefIDs(sent.ServiceEndpointProjectReferences), "owner first, then the shared projects")
	assert.Equal(t, "ep-name", *(*sent.ServiceEndpointProjectReferences)[2].Name)

	got := gv2Model(t, resp.State)
	assert.Equal(t, gv2EpID.String(), got.ID.ValueString())
	assert.ElementsMatch(t, []string{gv2ShareA.String(), gv2ShareB.String()}, gv2SetValues(t, got.SharedProjectIDs))
	assert.True(t, got.IsShared.ValueBool())
	assert.True(t, got.IsReady.ValueBool())
	assert.Equal(t, "library", got.Owner.ValueString())
	assert.Equal(t, "A User", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.False(t, got.Parameters.IsUnknown(), "an unknown must never reach state")
	assert.Empty(t, got.Parameters.Elements())
}

func TestGenericV2_CreateWaitsForStaleSharing(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil)
	gomock.InOrder(
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, gv2NotFind),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA), nil),
	)
	m := gv2Planned(t)
	m.SharedProjectIDs = gv2StrSet(t, gv2ShareA.String())
	resp := gv2Create(t, r, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, gv2Model(t, resp.State).IsShared.ValueBool(), "computed values come from the confirmed reading")
}

func TestGenericV2_CreateSharingTimeoutKeepsEndpointInState(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil).MinTimes(1)
	m := gv2Planned(t)
	m.SharedProjectIDs = gv2StrSet(t, gv2ShareA.String())
	resp := gv2Create(t, r, m)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "expected")
	assert.False(t, resp.State.Raw.IsNull(), "the created endpoint stays in state so the next apply repairs it")
}

func TestGenericV2_CreateWithoutAuthParamsLeavesNothingUnknown(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil)
	m := gv2Planned(t)
	m.AuthorizationParams = types.MapUnknown(types.StringType)
	resp := gv2Create(t, r, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := gv2Model(t, resp.State)
	assert.False(t, got.AuthorizationParams.IsUnknown())
	assert.False(t, got.Parameters.IsUnknown())
}

func TestGenericV2_CreateError(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := gv2Create(t, r, gv2Planned(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.True(t, resp.State.Raw.IsNull())
}

// ── update ────────────────────────────────────────────────────────────────────

func TestGenericV2_UpdateTakesStateFromTheWriteNotFromARead(t *testing.T) {
	r, se := gv2Resource(t)
	// A rename: the response of the write carries the new name. No read is expected
	// (a GET straight after the write could still return the old name).
	renamed := gv2Endpoint(gv2Owner)
	renamed.Name = converter.String("renamed")
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(renamed, nil)

	state := gv2Stored(t, types.SetNull(types.StringType))
	plan := gv2Stored(t, types.SetNull(types.StringType))
	plan.Name = types.StringValue("renamed")
	plan.IsReady, plan.IsShared, plan.Owner = types.BoolUnknown(), types.BoolUnknown(), types.StringUnknown()
	plan.CreatedBy = types.ObjectUnknown(seGenericV2CreatedByAttrTypes)

	resp := gv2Update(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := gv2Model(t, resp.State)
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.False(t, got.IsReady.IsUnknown())
	assert.False(t, got.CreatedBy.IsUnknown())
}

func TestGenericV2_UpdateUnsharesRemovedProjectsAndWaits(t *testing.T) {
	r, se := gv2Resource(t)
	var removed []string
	gomock.InOrder(
		se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
				assert.Equal(t, []string{gv2Owner.String()}, gv2RefIDs(a.Endpoint.ServiceEndpointProjectReferences), "the update names only the owning project")
				return gv2Endpoint(gv2Owner, gv2ShareA, gv2ShareB), nil // not yet reflecting the change
			},
		),
		se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a serviceendpoint.DeleteServiceEndpointArgs) error {
				removed = *a.ProjectIds
				assert.Equal(t, gv2EpID, *a.EndpointId)
				return nil
			},
		),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA, gv2ShareB), nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareB), nil),
	)
	state := gv2Stored(t, gv2StrSet(t, gv2ShareA.String(), gv2ShareB.String()))
	plan := gv2Stored(t, gv2StrSet(t, gv2ShareB.String()))
	plan.IsShared, plan.IsReady = types.BoolUnknown(), types.BoolUnknown()

	resp := gv2Update(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{gv2ShareA.String()}, removed)
	assert.Equal(t, []string{gv2ShareB.String()}, gv2SetValues(t, gv2Model(t, resp.State).SharedProjectIDs))
}

func TestGenericV2_UpdateSharesAddedProjects(t *testing.T) {
	r, se := gv2Resource(t)
	gomock.InOrder(
		se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA), nil),
		se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a serviceendpoint.ShareServiceEndpointArgs) error {
				assert.Equal(t, gv2EpID, *a.EndpointId)
				assert.Equal(t, []string{gv2ShareB.String()}, gv2RefIDs(a.EndpointProjectReferences), "only the project not yet shared")
				assert.Equal(t, "ep-name", *(*a.EndpointProjectReferences)[0].Name)
				return nil
			},
		),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA), nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA, gv2ShareB), nil),
	)
	state := gv2Stored(t, gv2StrSet(t, gv2ShareA.String()))
	plan := gv2Stored(t, gv2StrSet(t, gv2ShareA.String(), gv2ShareB.String()))
	resp := gv2Update(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.ElementsMatch(t, []string{gv2ShareA.String(), gv2ShareB.String()}, gv2SetValues(t, gv2Model(t, resp.State).SharedProjectIDs))
}

func TestGenericV2_UpdateShareFailureIsReported(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil)
	se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).Return(errors.New("denied"))
	resp := gv2Update(t, r, gv2Stored(t, gv2StrSet(t, gv2ShareA.String())), gv2Stored(t, types.SetNull(types.StringType)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
	assert.True(t, gv2Model(t, resp.State).SharedProjectIDs.IsNull(), "state keeps what is actually shared")
}

func TestGenericV2_SharingWaitRequiresIsSharedToAgree(t *testing.T) {
	// a create response lists the project but still says isShared=false: wait for a reading that agrees
	r, se := gv2Resource(t)
	stale := gv2Endpoint(gv2Owner, gv2ShareA)
	notShared := false
	stale.IsShared = &notShared
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(stale, nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA), nil)
	m := gv2Planned(t)
	m.SharedProjectIDs = gv2StrSet(t, gv2ShareA.String())
	resp := gv2Create(t, r, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, gv2Model(t, resp.State).IsShared.ValueBool())
}

func TestGenericV2_UpdateRemoveAllSharing(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA), nil)
	se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner), nil)

	state := gv2Stored(t, gv2StrSet(t, gv2ShareA.String()))
	plan := gv2Stored(t, types.SetNull(types.StringType))
	resp := gv2Update(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, gv2Model(t, resp.State).SharedProjectIDs.IsNull())
	assert.False(t, gv2Model(t, resp.State).IsShared.ValueBool())
}

func TestGenericV2_UpdateUnshareFailureIsReported(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2Endpoint(gv2Owner, gv2ShareA), nil)
	se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(errors.New("denied"))

	resp := gv2Update(t, r, gv2Stored(t, types.SetNull(types.StringType)), gv2Stored(t, gv2StrSet(t, gv2ShareA.String())))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
	assert.Equal(t, []string{gv2ShareA.String()}, gv2SetValues(t, gv2Model(t, resp.State).SharedProjectIDs), "state keeps what is still shared")
}

// ── delete ────────────────────────────────────────────────────────────────────

func TestGenericV2_DeleteRemovesFromEveryProject(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a serviceendpoint.DeleteServiceEndpointArgs) error {
			assert.Equal(t, []string{gv2Owner.String(), gv2ShareA.String()}, *a.ProjectIds)
			return nil
		},
	)
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: gv2StateOf(t, gv2Stored(t, gv2StrSet(t, gv2ShareA.String())))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGenericV2_DeleteErrorsAndAlreadyGone(t *testing.T) {
	r, se := gv2Resource(t)
	se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(gv2NotFind)
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType)))}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "an endpoint that is already gone is deleted")

	se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
	resp = &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: gv2StateOf(t, gv2Stored(t, types.SetNull(types.StringType)))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// A project_id written in any form the validator accepts reaches the service in canonical form.
func TestGenericV2_ProjectIDReachesTheServiceInCanonicalForm(t *testing.T) {
	braced := "{" + strings.ToUpper(gv2Owner.String()) + "}"
	hex32 := strings.ReplaceAll(gv2Owner.String(), "-", "")
	for name, form := range map[string]string{"braced upper case": braced, "32 hex digits": hex32} {
		t.Run(name, func(t *testing.T) {
			r, se := gv2Resource(t)
			stored := gv2Stored(t, types.SetNull(types.StringType))
			stored.ProjectID = types.StringValue(form)

			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a serviceendpoint.GetServiceEndpointDetailsArgs) (*serviceendpoint.ServiceEndpoint, error) {
					assert.Equal(t, gv2Owner.String(), *a.Project)
					return nil, gv2NotFind
				},
			)
			read := &resource.ReadResponse{State: gv2StateOf(t, stored)}
			r.Read(context.Background(), resource.ReadRequest{State: gv2StateOf(t, stored)}, read)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a serviceendpoint.DeleteServiceEndpointArgs) error {
					assert.Equal(t, []string{gv2Owner.String()}, *a.ProjectIds)
					return nil
				},
			)
			del := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: gv2StateOf(t, stored)}, del)
			require.False(t, del.Diagnostics.HasError(), "%v", del.Diagnostics)
		})
	}
}
