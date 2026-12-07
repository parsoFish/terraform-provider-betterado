//go:build all || serviceendpoint_envelope

package serviceendpoint

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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
	envProjectID  = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	envEndpointID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

// fastPolling makes the readiness wait quick for a test and restores it.
func fastPolling(t *testing.T, timeout time.Duration) {
	t.Helper()
	oldTimeout, oldInterval := envelopeReadyTimeout, envelopeReadyInterval
	envelopeReadyTimeout, envelopeReadyInterval = timeout, time.Millisecond
	t.Cleanup(func() { envelopeReadyTimeout, envelopeReadyInterval = oldTimeout, oldInterval })
}

// returnedEndpoint is what the service answers for the test endpoint.
func returnedEndpoint() *serviceendpoint.ServiceEndpoint {
	// the service answers a write with 7 fractional digits, a read with 3
	created := time.Date(2026, 7, 3, 11, 22, 38, 553123400, time.UTC)
	modified := time.Date(2026, 7, 4, 8, 0, 0, 0, time.UTC)
	return &serviceendpoint.ServiceEndpoint{
		Id:                         &envEndpointID,
		Name:                       converter.String("ep"),
		Description:                converter.String("Managed by Terraform"),
		Type:                       converter.String("aws"),
		Owner:                      converter.String("Library"),
		IsReady:                    converter.Bool(true),
		IsShared:                   converter.Bool(false),
		IsOutdated:                 converter.Bool(false),
		IsDisabled:                 converter.Bool(false),
		CreationDate:               &azuredevops.Time{Time: created},
		ModificationDate:           &azuredevops.Time{Time: modified},
		ServiceManagementReference: nil,
		CreatedBy: &webapi.IdentityRef{
			Id: converter.String("creator-id"), DisplayName: converter.String("Creator"),
			UniqueName: converter.String("creator@example.com"), Descriptor: converter.String("msa.abc"),
		},
		ModifiedBy: &webapi.IdentityRef{Id: converter.String("modifier-id"), DisplayName: converter.String("Modifier")},
		Data:       &map[string]string{"creationMode": "Manual"},
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("UsernamePassword"),
			Parameters: &map[string]string{"username": "AKIA"},
		},
		// a write's response carries no project name
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &envProjectID},
				Name:             converter.String("ep"),
				Description:      converter.String("Managed by Terraform"),
			},
		},
	}
}

// storedEndpoint is the endpoint as a read returns it: the same object with
// timestamps at the service's coarser storage grain.
func storedEndpoint() *serviceendpoint.ServiceEndpoint {
	ep := returnedEndpoint()
	ep.CreationDate = &azuredevops.Time{Time: time.Date(2026, 7, 3, 11, 22, 38, 550000000, time.UTC)}
	ep.ModificationDate = &azuredevops.Time{Time: time.Date(2026, 7, 4, 8, 0, 0, 3000000, time.UTC)}
	ep.ModifiedBy = &webapi.IdentityRef{Id: converter.String("modifier-from-read"), DisplayName: converter.String("Modifier")}
	ep.ServiceEndpointProjectReferences = &[]serviceendpoint.ServiceEndpointProjectReference{
		{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &envProjectID, Name: converter.String("proj")},
			Name:             converter.String("ep"),
		},
	}
	return ep
}

func envMocks(t *testing.T) (*azdosdkmocks.MockServiceendpointClient, *client.AggregatedClient) {
	t.Helper()
	se := azdosdkmocks.NewMockServiceendpointClient(gomock.NewController(t))
	return se, &client.AggregatedClient{ServiceEndpointClient: se, Ctx: context.Background()}
}

func wrapAws(t *testing.T, agg *client.AggregatedClient) *envelopeResource {
	t.Helper()
	return wrapResource(t, NewServiceEndpointAwsResource(), false, agg)
}

func wrapResource(t *testing.T, inner resource.Resource, deleteSP bool, agg *client.AggregatedClient) *envelopeResource {
	t.Helper()
	w := newEnvelopeResource(inner, deleteSP)
	var resp resource.ConfigureResponse
	w.Configure(context.Background(), resource.ConfigureRequest{ProviderData: agg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return w
}

func outerSchema(t *testing.T, w *envelopeResource) (resource.SchemaResponse, tftypes.Object) {
	t.Helper()
	var resp resource.SchemaResponse
	w.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp, resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
}

// objectOf builds an object of the given type from the given values; every other attribute is null.
func objectOf(t *testing.T, typ tftypes.Object, values map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	all := make(map[string]tftypes.Value, len(typ.AttributeTypes))
	for name, at := range typ.AttributeTypes {
		all[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		require.Contains(t, typ.AttributeTypes, k)
		all[k] = v
	}
	return tftypes.NewValue(typ, all)
}

func str(v string) tftypes.Value   { return tftypes.NewValue(tftypes.String, v) }
func flag(v bool) tftypes.Value    { return tftypes.NewValue(tftypes.Bool, v) }
func unknownString() tftypes.Value { return tftypes.NewValue(tftypes.String, tftypes.UnknownValue) }

func unknownBool() tftypes.Value { return tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue) }

func awsPlanValues(extra map[string]tftypes.Value) map[string]tftypes.Value {
	v := map[string]tftypes.Value{
		"id":                    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"project_id":            str(envProjectID.String()),
		"service_endpoint_name": str("ep"),
		"description":           str("Managed by Terraform"),
		"access_key_id":         str("AKIA"),
		"secret_access_key":     str("secret"),
		"session_token":         str(""),
		"role_to_assume":        str(""),
		"role_session_name":     str(""),
		"external_id":           str(""),
		"use_oidc":              flag(false),
	}
	for k, val := range extra {
		v[k] = val
	}
	return v
}

func create(t *testing.T, w *envelopeResource, planValues map[string]tftypes.Value) *resource.CreateResponse {
	t.Helper()
	sch, typ := outerSchema(t, w)
	plan := tfsdk.Plan{Schema: sch.Schema, Raw: objectOf(t, typ, planValues)}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	w.Create(context.Background(), resource.CreateRequest{Plan: plan, Config: tfsdk.Config{Schema: sch.Schema, Raw: plan.Raw}}, resp)
	return resp
}

func getString(t *testing.T, state tfsdk.State, name string) types.String {
	t.Helper()
	var v types.String
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func getBool(t *testing.T, state tfsdk.State, name string) types.Bool {
	t.Helper()
	var v types.Bool
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func getObject(t *testing.T, state tfsdk.State, name string) types.Object {
	t.Helper()
	var v types.Object
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func attrString(o types.Object, key string) string {
	return o.Attributes()[key].(types.String).ValueString()
}

// ── schema ───────────────────────────────────────────────────────────────────

func TestEnvelope_SchemaAddsTheEnvelopeAndKeepsTheResourcesOwn(t *testing.T) {
	w := wrapAws(t, nil)
	sch, _ := outerSchema(t, w)
	inner := NewServiceEndpointAwsResource()
	var innerResp resource.SchemaResponse
	inner.Schema(context.Background(), resource.SchemaRequest{}, &innerResp)

	for name, a := range innerResp.Schema.Attributes {
		got, ok := sch.Schema.Attributes[name]
		require.True(t, ok, "the resource's own attribute %s is kept", name)
		assert.Equal(t, a, got, name)
	}
	for _, name := range []string{
		envAttrIsReady, envAttrIsShared, envAttrIsOutdated, envAttrIsDisabled, envAttrOwner, envAttrServiceMgmtReference,
		envAttrCreatedBy, envAttrModifiedBy, envAttrReadersGroup, envAttrOperationStatus, envAttrCreationDate,
		envAttrModificationDate, envAttrProjectReferences, envAttrData,
	} {
		_, ok := sch.Schema.Attributes[name]
		assert.True(t, ok, "envelope attribute %s", name)
	}
	_, hasDeleteSP := sch.Schema.Attributes[envAttrDeleteServicePrincipal]
	assert.False(t, hasDeleteSP, "delete_service_principal belongs to azurerm and azurecr only")

	// writable ones are optional, the others computed only
	for _, name := range []string{envAttrOwner, envAttrIsDisabled, envAttrServiceMgmtReference} {
		assert.True(t, sch.Schema.Attributes[name].IsOptional(), name)
	}
	for _, name := range []string{
		envAttrIsReady, envAttrIsShared, envAttrIsOutdated, envAttrCreatedBy, envAttrModifiedBy,
		envAttrReadersGroup, envAttrOperationStatus, envAttrCreationDate, envAttrModificationDate, envAttrProjectReferences, envAttrData,
	} {
		assert.True(t, sch.Schema.Attributes[name].IsComputed(), name)
		assert.False(t, sch.Schema.Attributes[name].IsOptional(), name)
	}
	assert.False(t, sch.Schema.Attributes[envAttrServiceMgmtReference].IsComputed())
}

func TestEnvelope_SchemaDeleteServicePrincipalOnlyWhereAsked(t *testing.T) {
	for _, tc := range []struct {
		name  string
		inner resource.Resource
	}{
		{"azurerm", NewServiceEndpointAzureRMResource()},
		{"azurecr", NewServiceEndpointAzureCRResource()},
	} {
		sch, _ := outerSchema(t, newEnvelopeResource(tc.inner, true))
		a, ok := sch.Schema.Attributes[envAttrDeleteServicePrincipal]
		require.True(t, ok, tc.name)
		assert.True(t, a.IsOptional(), tc.name)
	}
}

func TestEnvelope_AResourcesOwnAttributeWins(t *testing.T) {
	// generic_v2 names its data map "parameters", but an inner "data" attribute
	// must never be replaced by the envelope's.
	ds := &envelopeDataSource{inner: NewServiceEndpointGenericV2DataSource()}
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	var inner datasource.SchemaResponse
	NewServiceEndpointGenericV2DataSource().Schema(context.Background(), datasource.SchemaRequest{}, &inner)
	assert.Equal(t, inner.Schema.Attributes["data"], resp.Schema.Attributes["data"])
	assert.NotContains(t, ds.extras, "data")
	// generic_v2 also declares is_ready itself, so the envelope adds the rest.
	assert.NotContains(t, ds.extras, envAttrIsReady)
	assert.Contains(t, ds.extras, envAttrIsOutdated)
}

func TestEnvelopeAppliesTo(t *testing.T) {
	const pkg = "github.com/x/azuredevops/internal/service/serviceendpoint"
	assert.True(t, envelopeAppliesTo(pkg, "serviceendpoint_aws"))
	assert.False(t, envelopeAppliesTo(pkg, "serviceendpoints"))
	assert.False(t, envelopeAppliesTo(pkg, "serviceendpoint_types"))
	assert.False(t, envelopeAppliesTo(pkg, "serviceendpoint_share"))
	assert.False(t, envelopeAppliesTo("github.com/x/azuredevops/internal/service/permissions", "serviceendpoint_permissions"))
	assert.False(t, envelopeAppliesTo(pkg, "project"))
}

// ── create ───────────────────────────────────────────────────────────────────

func TestEnvelope_CreateSendsWritableValuesAndStoresTheWritesOwnResponse(t *testing.T) {
	se, agg := envMocks(t)
	var sent *serviceendpoint.ServiceEndpoint
	response := returnedEndpoint()
	response.Owner = converter.String("AgentCloud")
	response.IsDisabled = converter.Bool(true)
	response.ServiceManagementReference = converter.String("tree-123")
	// The read that follows supplies the timestamps only. It answers with the
	// old values of everything else, as a stale read would: none may reach state.
	stale := storedEndpoint()
	stale.Owner = converter.String("Library")
	stale.IsDisabled = converter.Bool(false)
	stale.ServiceManagementReference = nil
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(stale, nil)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			sent = args.Endpoint
			return response, nil
		},
	)

	resp := create(t, wrapAws(t, agg), awsPlanValues(map[string]tftypes.Value{
		envAttrOwner:                str("agentcloud"),
		envAttrIsDisabled:           flag(true),
		envAttrServiceMgmtReference: str("tree-123"),
		envAttrIsReady:              unknownBool(),
	}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, "agentcloud", *sent.Owner)
	assert.True(t, *sent.IsDisabled)
	assert.Equal(t, "tree-123", *sent.ServiceManagementReference)
	assert.Equal(t, "ep", *sent.Name, "the resource's own request is kept")

	st := resp.State
	assert.Equal(t, envEndpointID.String(), getString(t, st, "id").ValueString())
	assert.Equal(t, "agentcloud", getString(t, st, envAttrOwner).ValueString(), "owner is lower-cased")
	assert.True(t, getBool(t, st, envAttrIsDisabled).ValueBool())
	assert.Equal(t, "tree-123", getString(t, st, envAttrServiceMgmtReference).ValueString())
	assert.True(t, getBool(t, st, envAttrIsReady).ValueBool())
	assert.False(t, getBool(t, st, envAttrIsShared).ValueBool())
	assert.False(t, getBool(t, st, envAttrIsOutdated).ValueBool())
	assert.Equal(t, "2026-07-03T11:22:38.55Z", getString(t, st, envAttrCreationDate).ValueString(), "timestamps are the stored ones a read returns")
	assert.Equal(t, "2026-07-04T08:00:00.003Z", getString(t, st, envAttrModificationDate).ValueString())
	createdBy := getObject(t, st, envAttrCreatedBy)
	assert.Equal(t, "creator-id", attrString(createdBy, "id"))
	assert.Equal(t, "Creator", attrString(createdBy, "display_name"))
	assert.Equal(t, "creator@example.com", attrString(createdBy, "unique_name"))
	assert.Equal(t, "msa.abc", attrString(createdBy, "descriptor"))
	assert.Equal(t, "Modifier", attrString(getObject(t, st, envAttrModifiedBy), "display_name"))
	assert.True(t, getObject(t, st, envAttrReadersGroup).IsNull())
	assert.True(t, getObject(t, st, envAttrOperationStatus).IsNull())

	var refs types.List
	require.False(t, st.GetAttribute(context.Background(), path.Root(envAttrProjectReferences), &refs).HasError())
	require.Len(t, refs.Elements(), 1)
	ref := refs.Elements()[0].(types.Object)
	assert.Equal(t, envProjectID.String(), attrString(ref, "project_id"))
	assert.Equal(t, "proj", attrString(ref, "project_name"))
	assert.Equal(t, "ep", attrString(ref, "name"))

	var data types.Map
	require.False(t, st.GetAttribute(context.Background(), path.Root(envAttrData), &data).HasError())
	assert.Equal(t, "Manual", data.Elements()["creationMode"].(types.String).ValueString())

	// the resource's own state is as before
	assert.Equal(t, "ep", getString(t, st, "service_endpoint_name").ValueString())
}

func TestEnvelope_CreateWithoutWritableValuesLeavesTheResourcesRequestAlone(t *testing.T) {
	se, agg := envMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.Equal(t, "library", *args.Endpoint.Owner, "the resource's own owner stays")
			assert.Nil(t, args.Endpoint.IsDisabled)
			assert.Nil(t, args.Endpoint.ServiceManagementReference)
			return returnedEndpoint(), nil
		},
	)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(storedEndpoint(), nil)
	resp := create(t, wrapAws(t, agg), awsPlanValues(map[string]tftypes.Value{
		envAttrOwner: unknownString(), envAttrIsDisabled: unknownBool(),
	}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "library", getString(t, resp.State, envAttrOwner).ValueString())
	assert.True(t, getString(t, resp.State, envAttrServiceMgmtReference).IsNull())
}

func TestEnvelope_CreateWaitsUntilTheEndpointIsReady(t *testing.T) {
	fastPolling(t, time.Second)
	se, agg := envMocks(t)
	notReady := returnedEndpoint()
	notReady.IsReady = converter.Bool(false)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(notReady, nil)
	gomock.InOrder(
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(notReady, nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args serviceendpoint.GetServiceEndpointDetailsArgs) (*serviceendpoint.ServiceEndpoint, error) {
				assert.Equal(t, envEndpointID, *args.EndpointId)
				assert.Equal(t, envProjectID.String(), *args.Project)
				return returnedEndpoint(), nil
			},
		),
	)
	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, getBool(t, resp.State, envAttrIsReady).ValueBool())
}

func TestEnvelope_CreateReportsAFailedOperationAndStillTracksTheEndpoint(t *testing.T) {
	fastPolling(t, time.Second)
	se, agg := envMocks(t)
	failed := returnedEndpoint()
	failed.IsReady = converter.Bool(false)
	failed.OperationStatus = map[string]interface{}{"state": "Failed", "statusMessage": "the service principal could not be created"}
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(failed, nil)

	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "the service principal could not be created")
	// state is stored with the error, so Terraform taints the object instead of orphaning it
	require.False(t, resp.State.Raw.IsNull())
	assert.Equal(t, envEndpointID.String(), getString(t, resp.State, "id").ValueString())
	status := getObject(t, resp.State, envAttrOperationStatus)
	assert.Equal(t, "Failed", attrString(status, "state"))
	assert.Equal(t, "the service principal could not be created", attrString(status, "status_message"))
}

func TestEnvelope_CreateTimesOutWaitingForReady(t *testing.T) {
	fastPolling(t, 20*time.Millisecond)
	se, agg := envMocks(t)
	notReady := returnedEndpoint()
	notReady.IsReady = converter.Bool(false)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(notReady, nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(notReady, nil).MinTimes(1)

	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.False(t, resp.State.Raw.IsNull(), "the endpoint exists, so it is tracked")
}

func TestEnvelope_CreateReadErrorWhileWaitingIsAnError(t *testing.T) {
	fastPolling(t, time.Second)
	se, agg := envMocks(t)
	notReady := returnedEndpoint()
	notReady.IsReady = converter.Bool(false)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(notReady, nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestEnvelope_CreateAPIErrorStoresNothing(t *testing.T) {
	se, agg := envMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("duplicate name"))
	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "duplicate name")
	assert.True(t, resp.State.Raw.IsNull())
}

// ── read ─────────────────────────────────────────────────────────────────────

func awsState(t *testing.T, w *envelopeResource, extra map[string]tftypes.Value) (tfsdk.State, tftypes.Object) {
	t.Helper()
	sch, typ := outerSchema(t, w)
	values := awsPlanValues(extra)
	values["id"] = str(envEndpointID.String())
	return tfsdk.State{Schema: sch.Schema, Raw: objectOf(t, typ, values)}, typ
}

func TestEnvelope_ReadSetsTheEnvelopeFromTheEndpoint(t *testing.T) {
	se, agg := envMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(returnedEndpoint(), nil)
	w := wrapAws(t, agg)
	state, _ := awsState(t, w, nil)
	resp := &resource.ReadResponse{State: state}
	w.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "library", getString(t, resp.State, envAttrOwner).ValueString())
	assert.True(t, getBool(t, resp.State, envAttrIsReady).ValueBool())
	assert.Equal(t, "creator-id", attrString(getObject(t, resp.State, envAttrCreatedBy), "id"))
}

func TestEnvelope_ReadErrorIsReturnedAndStateKept(t *testing.T) {
	se, agg := envMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	w := wrapAws(t, agg)
	state, _ := awsState(t, w, nil)
	resp := &resource.ReadResponse{State: state}
	w.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503")
}

func TestEnvelope_ReadRemovesAnEndpointTheResourceReportsGone(t *testing.T) {
	se, agg := envMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil)
	w := wrapAws(t, agg)
	state, _ := awsState(t, w, nil)
	resp := &resource.ReadResponse{State: state}
	w.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

// ── update ───────────────────────────────────────────────────────────────────

func TestEnvelope_UpdateSendsThePlannedValuesAndKeepsWhatIsStable(t *testing.T) {
	se, agg := envMocks(t)
	w := wrapAws(t, agg)
	priorState, _ := awsState(t, w, map[string]tftypes.Value{
		envAttrOwner: str("library"), envAttrIsDisabled: flag(false),
	})
	response := returnedEndpoint()
	response.IsDisabled = converter.Bool(true)
	response.CreatedBy = nil  // an update response that omits the creator must not blank it
	response.ModifiedBy = nil // and one that does not name the modifier takes it from the read
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(storedEndpoint(), nil)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			assert.True(t, *args.Endpoint.IsDisabled)
			assert.Equal(t, "library", *args.Endpoint.Owner)
			assert.Equal(t, envEndpointID, *args.EndpointId)
			return response, nil
		},
	)

	// the prior state's created_by, so we can see it survive
	creator := types.ObjectValueMust(envIdentityAttrTypes, map[string]attr.Value{
		"id": types.StringValue("creator-id"), "display_name": types.StringValue("Creator"),
		"unique_name": types.StringNull(), "descriptor": types.StringNull(),
	})
	require.False(t, priorState.SetAttribute(context.Background(), path.Root(envAttrCreatedBy), creator).HasError())

	sch, typ := outerSchema(t, w)
	planValues := awsPlanValues(map[string]tftypes.Value{envAttrOwner: str("library"), envAttrIsDisabled: flag(true)})
	planValues["id"] = str(envEndpointID.String())
	plan := tfsdk.Plan{Schema: sch.Schema, Raw: objectOf(t, typ, planValues)}
	// UseStateForUnknown: the planned creator is the prior state's
	require.False(t, plan.SetAttribute(context.Background(), path.Root(envAttrCreatedBy), creator).HasError())
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: plan.Raw}}
	w.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: priorState, Config: tfsdk.Config{Schema: sch.Schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.True(t, getBool(t, resp.State, envAttrIsDisabled).ValueBool())
	assert.Equal(t, "creator-id", attrString(getObject(t, resp.State, envAttrCreatedBy), "id"))
	assert.Equal(t, "modifier-from-read", attrString(getObject(t, resp.State, envAttrModifiedBy), "id"))
	assert.Equal(t, "2026-07-04T08:00:00.003Z", getString(t, resp.State, envAttrModificationDate).ValueString())
}

// ── delete ───────────────────────────────────────────────────────────────────

func TestEnvelope_DeleteAsksForDeepDeletionOnlyWhenSet(t *testing.T) {
	for name, tc := range map[string]struct {
		set      bool
		wantDeep bool
	}{"set": {true, true}, "unset": {false, false}} {
		t.Run(name, func(t *testing.T) {
			se, agg := envMocks(t)
			w := wrapResource(t, NewServiceEndpointAzureRMResource(), true, agg)
			sch, typ := outerSchema(t, w)
			state := tfsdk.State{Schema: sch.Schema, Raw: objectOf(t, typ, map[string]tftypes.Value{
				"id": str(envEndpointID.String()), "project_id": str(envProjectID.String()),
				envAttrDeleteServicePrincipal: flag(tc.set),
			})}
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.DeleteServiceEndpointArgs) error {
					if tc.wantDeep {
						require.NotNil(t, args.Deep)
						assert.True(t, *args.Deep)
					} else {
						assert.Nil(t, args.Deep)
					}
					assert.Equal(t, envEndpointID, *args.EndpointId)
					return nil
				},
			)
			resp := &resource.DeleteResponse{State: state}
			w.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

// ── import, plan, validation: forwarded to the resource ──────────────────────

func TestEnvelope_ImportStateIsForwardedAndSetsTheDeleteDefault(t *testing.T) {
	_, agg := envMocks(t)
	w := wrapResource(t, NewServiceEndpointGenericResource(), false, agg)
	sch, typ := outerSchema(t, w)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	w.ImportState(context.Background(), resource.ImportStateRequest{ID: envProjectID.String() + "/" + envEndpointID.String()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, envEndpointID.String(), getString(t, resp.State, "id").ValueString())
	assert.Equal(t, envProjectID.String(), getString(t, resp.State, "project_id").ValueString())
	assert.True(t, getString(t, resp.State, envAttrOwner).IsNull(), "Read fills the envelope")
}

func TestEnvelope_ImportStateOfAResourceWithoutImportIsAnError(t *testing.T) {
	w := wrapAws(t, nil)
	sch, typ := outerSchema(t, w)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	w.ImportState(context.Background(), resource.ImportStateRequest{ID: "x"}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestEnvelope_ModifyPlanIsForwardedWithoutTheEnvelope(t *testing.T) {
	// azurerm derives service_principal_id in ModifyPlan; the wrapper must hand
	// it a plan of its own attributes only and keep its change.
	w := newEnvelopeResource(NewServiceEndpointAzureRMResource(), true)
	sch, typ := outerSchema(t, w)
	_, ok := interface{}(w).(resource.ResourceWithModifyPlan)
	require.True(t, ok)
	planRaw := objectOf(t, typ, map[string]tftypes.Value{
		"project_id": str(envProjectID.String()),
		envAttrOwner: unknownString(),
	})
	resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch.Schema, Raw: planRaw}}
	w.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
		Plan:   tfsdk.Plan{Schema: sch.Schema, Raw: planRaw},
		State:  tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)},
		Config: tfsdk.Config{Schema: sch.Schema, Raw: planRaw},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, getOwnerUnknown(t, resp.Plan), "the envelope's planned values are untouched")
	assert.Equal(t, envProjectID.String(), planString(t, resp.Plan, "project_id"))
}

func getOwnerUnknown(t *testing.T, p tfsdk.Plan) bool {
	t.Helper()
	var v types.String
	require.False(t, p.GetAttribute(context.Background(), path.Root(envAttrOwner), &v).HasError())
	return v.IsUnknown()
}

func planString(t *testing.T, p tfsdk.Plan, name string) string {
	t.Helper()
	var v types.String
	require.False(t, p.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	return v.ValueString()
}

// ── data source ──────────────────────────────────────────────────────────────

func TestEnvelope_DataSourceAddsTheEnvelopeFromTheLookedUpEndpoint(t *testing.T) {
	se, agg := envMocks(t)
	se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{*returnedEndpoint()}, nil)

	ds := &envelopeDataSource{inner: NewServiceEndpointGenericV2DataSource()}
	var cfgResp datasource.ConfigureResponse
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError())

	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	typ := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	configRaw := objectOf(t, typ, map[string]tftypes.Value{"project_id": str(envProjectID.String()), "name": str("ep")})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: configRaw}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: configRaw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, envEndpointID.String(), getString(t, resp.State, "id").ValueString())
	assert.Equal(t, "library", getString(t, resp.State, envAttrOwner).ValueString())
	assert.True(t, getBool(t, resp.State, envAttrIsReady).ValueBool())
	assert.Equal(t, "creator-id", attrString(getObject(t, resp.State, envAttrCreatedBy), "id"))
	var data types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("data"), &data).HasError())
	assert.Equal(t, "Manual", data.Elements()["creationMode"].(types.String).ValueString(), "the data source's own data map is kept")
}

// ── the wrapped client ───────────────────────────────────────────────────────

func TestEnvelope_ClientWithoutACallPassesThrough(t *testing.T) {
	se, agg := envMocks(t)
	wrapped := withEnvelopeClient(agg)
	require.NotSame(t, agg, wrapped)
	assert.Same(t, se, agg.ServiceEndpointClient, "the original client is not changed")
	assert.Same(t, wrapped, withEnvelopeClient(wrapped), "wrapping twice does not nest")

	ep := &serviceendpoint.ServiceEndpoint{Owner: converter.String("library")}
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), serviceendpoint.CreateServiceEndpointArgs{Endpoint: ep}).Return(ep, nil)
	got, err := wrapped.ServiceEndpointClient.CreateServiceEndpoint(context.Background(), serviceendpoint.CreateServiceEndpointArgs{Endpoint: ep})
	require.NoError(t, err)
	assert.Same(t, ep, got)
}

func TestEnvelope_ClientDoesNotMutateTheRequest(t *testing.T) {
	se, agg := envMocks(t)
	call := &envelopeCall{overrides: envelopeOverrides{owner: converter.String("agentcloud")}}
	ctx := withEnvelopeCall(context.Background(), call)
	req := &serviceendpoint.ServiceEndpoint{Owner: converter.String("library")}
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(returnedEndpoint(), nil)
	_, err := withEnvelopeClient(agg).ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{Endpoint: req})
	require.NoError(t, err)
	assert.Equal(t, "library", *req.Owner, "the caller's object is copied, not changed")
}

// ── the timestamps' read ─────────────────────────────────────────────────────

func TestEnvelope_CreateWaitsForTheEndpointToBeReadableForItsTimestamps(t *testing.T) {
	fastPolling(t, time.Second)
	se, agg := envMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(returnedEndpoint(), nil)
	gomock.InOrder(
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(storedEndpoint(), nil),
	)
	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "2026-07-03T11:22:38.55Z", getString(t, resp.State, envAttrCreationDate).ValueString())
}

func TestEnvelope_CreateKeepsTheWritesTimestampsWhenTheEndpointStaysUnreadable(t *testing.T) {
	oldVisible := envelopeVisibleTimeout
	envelopeVisibleTimeout = 20 * time.Millisecond
	t.Cleanup(func() { envelopeVisibleTimeout = oldVisible })
	fastPolling(t, time.Second)
	se, agg := envMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(returnedEndpoint(), nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil).MinTimes(1)
	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.False(t, resp.Diagnostics.HasError(), "a timestamp is not worth failing the apply: %v", resp.Diagnostics)
	assert.Equal(t, "2026-07-03T11:22:38.553Z", getString(t, resp.State, envAttrCreationDate).ValueString())
	assert.Equal(t, envEndpointID.String(), getString(t, resp.State, "id").ValueString())
}

func TestEnvelope_CreateKeepsTheWritesTimestampsWhenTheReadFails(t *testing.T) {
	fastPolling(t, time.Second)
	se, agg := envMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(returnedEndpoint(), nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	resp := create(t, wrapAws(t, agg), awsPlanValues(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "2026-07-03T11:22:38.553Z", getString(t, resp.State, envAttrCreationDate).ValueString())
}
