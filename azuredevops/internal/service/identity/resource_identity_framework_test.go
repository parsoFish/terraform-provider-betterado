//go:build all || identity

package identity

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rsschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func identityRSSchema(t *testing.T) rsschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewIdentityResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func identityRSModel(name string, props map[string]string) identityResourceModel {
	m := identityResourceModel{
		ID:                  types.StringNull(),
		IdentityID:          types.StringValue(identityDSTestID),
		CustomDisplayName:   types.StringNull(),
		Properties:          types.MapNull(types.StringType),
		AllowMetadataUpdate: types.BoolNull(),
		Descriptor:          types.StringNull(),
		SubjectDescriptor:   types.StringNull(),
		ProviderDisplayName: types.StringNull(),
	}
	if name != "" {
		m.CustomDisplayName = types.StringValue(name)
	}
	if props != nil {
		m.Properties, _ = types.MapValueFrom(context.Background(), types.StringType, props)
	}
	return m
}

func identityRSPlan(t *testing.T, m identityResourceModel) tfsdk.Plan {
	t.Helper()
	s := identityRSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Plan{Schema: s, Raw: st.Raw}
}

func identityRSState(t *testing.T, m identityResourceModel) tfsdk.State {
	t.Helper()
	s := identityRSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func identityRSEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := identityRSSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func identityRSResource(mock *azdosdkmocks.MockIdentityClient) *identityResource {
	return &identityResource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}
}

func identityRSFastPolling(t *testing.T) {
	t.Helper()
	oldTimeout, oldInterval := identitySettingsPollTimeout, identitySettingsPollInterval
	identitySettingsPollTimeout, identitySettingsPollInterval = 200*time.Millisecond, time.Millisecond
	t.Cleanup(func() { identitySettingsPollTimeout, identitySettingsPollInterval = oldTimeout, oldInterval })
}

func identityRSRecord(name string, props map[string]string) *identity.Identity {
	id := uuid.MustParse(identityDSTestID)
	rec := &identity.Identity{
		Id:                  &id,
		Descriptor:          converter.String(identityDSTestDescriptor),
		SubjectDescriptor:   converter.String(identityDSTestSubject),
		ProviderDisplayName: converter.String("[Fabrikam]\\Contoso Web Team"),
	}
	if name != "" {
		rec.CustomDisplayName = converter.String(name)
	}
	bag := map[string]interface{}{
		"SchemaClassName": map[string]interface{}{"$type": "System.String", "$value": "Group"},
	}
	for k, v := range props {
		bag[k] = identityRecordStringProperty(v)
	}
	rec.Properties = bag
	return rec
}

func identityRSCreate(t *testing.T, r *identityResource, plan identityResourceModel) (*resource.CreateResponse, identityResourceModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: identityRSEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: identityRSPlan(t, plan)}, resp)
	var got identityResourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func identityRSProps(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestIdentityResource_Schema(t *testing.T) {
	s := identityRSSchema(t)
	assert.True(t, s.Attributes["identity_id"].IsRequired())
	assert.True(t, s.Attributes["id"].IsComputed())
	assert.True(t, s.Attributes["custom_display_name"].IsOptional())
	assert.True(t, s.Attributes["custom_display_name"].IsComputed())
	assert.True(t, s.Attributes["properties"].IsOptional())
	assert.True(t, s.Attributes["allow_metadata_update"].IsOptional())
	for _, n := range []string{"descriptor", "subject_descriptor", "provider_display_name"} {
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestIdentityResource_CreateWritesNameAndProperties(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	id := uuid.MustParse(identityDSTestID)

	gomock.InOrder(
		// existence check before the write
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil),
		mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args identity.UpdateIdentityArgs) error {
				assert.Equal(t, id, *args.IdentityId)
				assert.Equal(t, "Contoso Web", *args.Identity.CustomDisplayName)
				props, ok := args.Identity.Properties.(map[string]interface{})
				require.True(t, ok)
				assert.Equal(t, identityRecordStringProperty("blue"), props["Colour"])
				return nil
			},
		),
		// the service still serves the old settings straight after the write
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil),
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue"}), nil),
	)

	resp, got := identityRSCreate(t, identityRSResource(mock), identityRSModel("Contoso Web", map[string]string{"Colour": "blue"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, identityDSTestID, got.ID.ValueString())
	assert.Equal(t, "Contoso Web", got.CustomDisplayName.ValueString())
	assert.Equal(t, map[string]string{"Colour": "blue"}, identityRSProps(t, got.Properties))
	assert.Equal(t, identityDSTestDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, identityDSTestSubject, got.SubjectDescriptor.ValueString())
	assert.Equal(t, "[Fabrikam]\\Contoso Web Team", got.ProviderDisplayName.ValueString())
}

func TestIdentityResource_CreateStaleReadTimesOut(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil).AnyTimes()

	resp, _ := identityRSCreate(t, identityRSResource(mock), identityRSModel("Contoso Web", nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show")
}

func TestIdentityResource_CreateWithoutSettingsWritesNothing(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Existing Name", nil), nil)

	resp, got := identityRSCreate(t, identityRSResource(mock), identityRSModel("", nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Existing Name", got.CustomDisplayName.ValueString(), "an unset name reports the name the identity has")
	assert.True(t, got.Properties.IsNull())
}

func TestIdentityResource_CreateUnknownIdentity(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{}, nil)

	resp, _ := identityRSCreate(t, identityRSResource(mock), identityRSModel("Contoso Web", nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestIdentityResource_CreateWriteError(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil)
	mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(errors.New("access denied"))

	resp, _ := identityRSCreate(t, identityRSResource(mock), identityRSModel("Contoso Web", nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "access denied")
}

func TestIdentityResource_CreateBatchSurfacesNotUpdated(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	id := uuid.MustParse(identityDSTestID)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil)
	mock.EXPECT().UpdateIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.UpdateIdentitiesArgs) (*[]identity.IdentityUpdateData, error) {
			require.NotNil(t, args.AllowMetaDataUpdate)
			assert.True(t, *args.AllowMetaDataUpdate)
			require.Len(t, *args.Identities.Value, 1)
			return &[]identity.IdentityUpdateData{{Id: &id, Index: converter.Int(0), Updated: converter.Bool(false)}}, nil
		},
	)

	plan := identityRSModel("Contoso Web", nil)
	plan.AllowMetadataUpdate = types.BoolValue(true)
	resp, _ := identityRSCreate(t, identityRSResource(mock), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "updated=false")
}

func TestIdentityResource_CreateBatch(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	id := uuid.MustParse(identityDSTestID)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil)
	mock.EXPECT().UpdateIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.IdentityUpdateData{{Id: &id, Updated: converter.Bool(true)}}, nil)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", nil), nil)

	plan := identityRSModel("Contoso Web", nil)
	plan.AllowMetadataUpdate = types.BoolValue(true)
	resp, got := identityRSCreate(t, identityRSResource(mock), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Contoso Web", got.CustomDisplayName.ValueString())
	assert.True(t, got.AllowMetadataUpdate.ValueBool())
}

func identityRSUpdate(t *testing.T, r *identityResource, plan, prior identityResourceModel) (*resource.UpdateResponse, identityResourceModel) {
	t.Helper()
	resp := &resource.UpdateResponse{State: identityRSState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: identityRSPlan(t, plan), State: identityRSState(t, prior)}, resp)
	var got identityResourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func identityRSPrior(name string, props map[string]string) identityResourceModel {
	m := identityRSModel(name, props)
	m.ID = types.StringValue(identityDSTestID)
	m.Descriptor = types.StringValue(identityDSTestDescriptor)
	m.SubjectDescriptor = types.StringValue(identityDSTestSubject)
	m.ProviderDisplayName = types.StringValue("[Fabrikam]\\Contoso Web Team")
	return m
}

func TestIdentityResource_UpdateChangesNameAndDropsProperty(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	gomock.InOrder(
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue", "Size": "L"}), nil),
		mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args identity.UpdateIdentityArgs) error {
				assert.Equal(t, "AdventureWorks", *args.Identity.CustomDisplayName)
				props := args.Identity.Properties.(map[string]interface{})
				assert.Equal(t, identityRecordStringProperty("red"), props["Colour"])
				assert.Equal(t, identityRecordClearedProperty(), props["Size"], "a dropped property is written as null")
				return nil
			},
		),
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue", "Size": "L"}), nil),
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("AdventureWorks", map[string]string{"Colour": "red"}), nil),
	)

	prior := identityRSPrior("Contoso Web", map[string]string{"Colour": "blue", "Size": "L"})
	plan := identityRSModel("AdventureWorks", map[string]string{"Colour": "red"})
	plan.ID, plan.Descriptor = prior.ID, prior.Descriptor
	resp, got := identityRSUpdate(t, identityRSResource(mock), plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "AdventureWorks", got.CustomDisplayName.ValueString())
	assert.Equal(t, map[string]string{"Colour": "red"}, identityRSProps(t, got.Properties))
}

func TestIdentityResource_UpdateWithoutChangeWritesNothing(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue"}), nil).Times(2)

	prior := identityRSPrior("Contoso Web", map[string]string{"Colour": "blue"})
	plan := identityRSModel("Contoso Web", map[string]string{"Colour": "blue"})
	plan.AllowMetadataUpdate = types.BoolValue(true) // only the routing flag changed
	resp, _ := identityRSUpdate(t, identityRSResource(mock), plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_ReadFiltersToManagedProperties(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentityArgs) (*identity.Identity, error) {
			require.NotNil(t, args.Properties)
			assert.Equal(t, "Colour,Missing", *args.Properties)
			return identityRSRecord("Contoso Web", map[string]string{"Colour": "blue", "Other": "x"}), nil
		},
	)

	state := identityRSPrior("Contoso Web", map[string]string{"Colour": "green", "Missing": "y"})
	resp := &resource.ReadResponse{State: identityRSState(t, state)}
	identityRSResource(mock).Read(context.Background(), resource.ReadRequest{State: identityRSState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got identityResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, map[string]string{"Colour": "blue"}, identityRSProps(t, got.Properties), "drift is reported, unmanaged and absent names are not")
}

func TestIdentityResource_ReadLeavesUnmanagedPropertiesNull(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue"}), nil)

	state := identityRSPrior("Contoso Web", nil)
	resp := &resource.ReadResponse{State: identityRSState(t, state)}
	identityRSResource(mock).Read(context.Background(), resource.ReadRequest{State: identityRSState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got identityResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Properties.IsNull())
	assert.Equal(t, "Contoso Web", got.CustomDisplayName.ValueString())
}

func TestIdentityResource_ReadGone(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	cases := map[string]func(*azdosdkmocks.MockIdentityClient){
		"null body": func(m *azdosdkmocks.MockIdentityClient) {
			m.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{}, nil)
		},
		"404": func(m *azdosdkmocks.MockIdentityClient) {
			m.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, notFound)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
			setup(mock)
			state := identityRSPrior("Contoso Web", nil)
			resp := &resource.ReadResponse{State: identityRSState(t, state)}
			identityRSResource(mock).Read(context.Background(), resource.ReadRequest{State: identityRSState(t, state)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
		})
	}
}

func TestIdentityResource_ReadErrorIsNotGone(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	state := identityRSPrior("Contoso Web", nil)
	resp := &resource.ReadResponse{State: identityRSState(t, state)}
	identityRSResource(mock).Read(context.Background(), resource.ReadRequest{State: identityRSState(t, state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestIdentityResource_DeleteClearsSettings(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	gomock.InOrder(
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue"}), nil),
		mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args identity.UpdateIdentityArgs) error {
				assert.Equal(t, "", *args.Identity.CustomDisplayName, "an empty name clears the override")
				props := args.Identity.Properties.(map[string]interface{})
				assert.Equal(t, identityRecordClearedProperty(), props["Colour"])
				return nil
			},
		),
	)

	state := identityRSPrior("Contoso Web", map[string]string{"Colour": "blue"})
	resp := &resource.DeleteResponse{State: identityRSState(t, state)}
	identityRSResource(mock).Delete(context.Background(), resource.DeleteRequest{State: identityRSState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_DeleteOfGoneIdentity(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{}, nil)

	state := identityRSPrior("Contoso Web", nil)
	resp := &resource.DeleteResponse{State: identityRSState(t, state)}
	identityRSResource(mock).Delete(context.Background(), resource.DeleteRequest{State: identityRSState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_DeleteWriteError(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", nil), nil)
	mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(errors.New("access denied"))

	state := identityRSPrior("Contoso Web", nil)
	resp := &resource.DeleteResponse{State: identityRSState(t, state)}
	identityRSResource(mock).Delete(context.Background(), resource.DeleteRequest{State: identityRSState(t, state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestIdentityResource_DeleteWithNothingManagedWritesNothing(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	state := identityRSPrior("", nil)
	state.CustomDisplayName = types.StringValue("")
	resp := &resource.DeleteResponse{State: identityRSState(t, state)}
	identityRSResource(mock).Delete(context.Background(), resource.DeleteRequest{State: identityRSState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_ImportState(t *testing.T) {
	r := identityRSResource(nil)

	resp := &resource.ImportStateResponse{State: identityRSEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: identityDSTestID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id, identityID types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("identity_id"), &identityID).HasError())
	assert.Equal(t, identityDSTestID, id.ValueString())
	assert.Equal(t, identityDSTestID, identityID.ValueString())

	bad := &resource.ImportStateResponse{State: identityRSEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-a-uuid"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestIdentityResource_ClientNotConfigured(t *testing.T) {
	r := &identityResource{}
	resp := &resource.CreateResponse{State: identityRSEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: identityRSPlan(t, identityRSModel("x", nil))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestIdentitySettingsBody(t *testing.T) {
	base := identityDSFullRecord()
	base.CustomDisplayName = converter.String("Old")
	base.Properties = map[string]interface{}{
		"Keep": identityRecordStringProperty("kept"),
		"Edit": identityRecordStringProperty("old"),
		"Drop": identityRecordStringProperty("gone"),
	}

	body := identitySettingsBody(base, identitySettings{
		customDisplayName: converter.String("New"),
		set:               map[string]string{"Edit": "new", "Add": "added"},
		clear:             []string{"Drop"},
	})

	assert.Equal(t, "New", *body.CustomDisplayName)
	assert.Equal(t, base.Id, body.Id)
	assert.Equal(t, base.Descriptor, body.Descriptor)
	assert.Nil(t, body.Members, "membership is not sent")
	assert.Nil(t, body.MemberOf)
	assert.Nil(t, body.MemberIds)
	props := body.Properties.(map[string]interface{})
	assert.Equal(t, identityRecordStringProperty("kept"), props["Keep"])
	assert.Equal(t, identityRecordStringProperty("new"), props["Edit"])
	assert.Equal(t, identityRecordStringProperty("added"), props["Add"])
	assert.Equal(t, identityRecordClearedProperty(), props["Drop"])

	// The identity it was built from is left as it was.
	assert.Equal(t, "Old", *base.CustomDisplayName)
	assert.NotNil(t, base.Members)
	assert.Equal(t, identityRecordStringProperty("old"), base.Properties.(map[string]interface{})["Edit"])
}
