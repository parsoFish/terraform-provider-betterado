//go:build all || identity

package identity

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// identityAdoptionInitPrivate gives a request or response the private state the
// framework would hand a resource (its type is internal, so it is built by
// reflection) and returns it as a store.
func identityAdoptionInitPrivate(t *testing.T, target any) adoption.Store {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName("Private")
	require.True(t, field.IsValid(), "%T has no Private field", target)
	if field.IsNil() {
		field.Set(reflect.New(field.Type().Elem()))
	}
	store, ok := field.Interface().(adoption.Store)
	require.True(t, ok)
	return store
}

func identityAdoptionStr(v string) *string { return &v }

func identityAdoptionRecorded(t *testing.T, store adoption.Store) (identityPrior, bool) {
	t.Helper()
	got, found, diags := adoption.Recorded[identityPrior](context.Background(), store, identityPriorKey)
	require.False(t, diags.HasError(), "%v", diags)
	return got, found
}

// identityAdoptionDelete runs Delete; a non-nil record is what was recorded at
// adoption, nil is an imported resource.
func identityAdoptionDelete(t *testing.T, r *identityResource, state identityResourceModel, record *identityPrior) *resource.DeleteResponse {
	t.Helper()
	req := resource.DeleteRequest{State: identityRSState(t, state)}
	store := identityAdoptionInitPrivate(t, &req)
	if record != nil {
		raw, err := json.Marshal(record)
		require.NoError(t, err)
		require.False(t, store.SetKey(context.Background(), identityPriorKey, raw).HasError())
	}
	resp := &resource.DeleteResponse{State: identityRSState(t, state)}
	r.Delete(context.Background(), req, resp)
	return resp
}

func TestIdentityResource_Create_RecordsWhatTheIdentityCarried(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	// The identity carries a name and "Colour" with the very value the configuration sets.
	gomock.InOrder(
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Old Name", map[string]string{"Colour": "blue", "Other": "x"}), nil),
		mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(nil),
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue", "Size": "big"}), nil),
	)

	resp, _ := identityRSCreate(t, identityRSResource(mock), identityRSModel("Contoso Web", map[string]string{"Colour": "blue", "Size": "big"}))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found := identityAdoptionRecorded(t, resp.Private)
	require.True(t, found)
	require.NotNil(t, prior.DisplayName)
	assert.Equal(t, "Old Name", *prior.DisplayName)
	require.NotNil(t, prior.Properties["Colour"], "a name present with the planned value is still recorded as existing")
	assert.Equal(t, "blue", *prior.Properties["Colour"])
	assert.Contains(t, prior.Properties, "Size")
	assert.Nil(t, prior.Properties["Size"])
	assert.NotContains(t, prior.Properties, "Other")
}

func TestIdentityResource_Create_DoesNotRecordANameItDoesNotManage(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Existing Name", nil), nil)

	resp, _ := identityRSCreate(t, identityRSResource(mock), identityRSModel("", nil))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found := identityAdoptionRecorded(t, resp.Private)
	require.True(t, found)
	assert.Nil(t, prior.DisplayName)
}

func TestIdentityResource_Create_KeepsStateAndRecordWhenTheIdentityNeverShowsTheWrite(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil).AnyTimes()

	resp, _ := identityRSCreate(t, identityRSResource(mock), identityRSModel("Contoso Web", nil))

	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	_, found := identityAdoptionRecorded(t, resp.Private)
	assert.True(t, found, "the record survives the error")
}

func TestIdentityResource_Create_ARefusedWriteTracksNothing(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil)
	mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(errors.New("access denied"))

	resp, _ := identityRSCreate(t, identityRSResource(mock), identityRSModel("Contoso Web", nil))

	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestIdentityResource_Delete_RestoresNameAndPropertiesRemovesWhatDidNotExistAndReadsBack(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	gomock.InOrder(
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue", "Size": "big"}), nil),
		mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args identity.UpdateIdentityArgs) error {
				assert.Equal(t, "Old Name", *args.Identity.CustomDisplayName, "the recorded name is written back, not cleared")
				props := args.Identity.Properties.(map[string]interface{})
				assert.Equal(t, identityRecordStringProperty("red"), props["Colour"])
				assert.Equal(t, identityRecordClearedProperty(), props["Size"], "a property that did not exist is removed")
				return nil
			},
		),
		// the first read-back is stale, the second shows the restore
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", map[string]string{"Colour": "blue", "Size": "big"}), nil),
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Old Name", map[string]string{"Colour": "red"}), nil),
	)

	state := identityRSPrior("Contoso Web", map[string]string{"Colour": "blue", "Size": "big"})
	resp := identityAdoptionDelete(t, identityRSResource(mock), state, &identityPrior{
		DisplayName: identityAdoptionStr("Old Name"),
		Properties:  adoption.Bag{"Colour": identityAdoptionStr("red"), "Size": nil},
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_Delete_RestoresAnEmptyRecordedNameAsAClear(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	gomock.InOrder(
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", nil), nil),
		mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args identity.UpdateIdentityArgs) error {
				assert.Equal(t, "", *args.Identity.CustomDisplayName)
				return nil
			},
		),
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("", nil), nil),
	)

	resp := identityAdoptionDelete(t, identityRSResource(mock), identityRSPrior("Contoso Web", nil), &identityPrior{DisplayName: identityAdoptionStr("")})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_Delete_ReturnsTheAPIMessageWhenTheRestoreIsRefused(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", nil), nil)
	mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(errors.New("access denied"))

	resp := identityAdoptionDelete(t, identityRSResource(mock), identityRSPrior("Contoso Web", nil), &identityPrior{DisplayName: identityAdoptionStr("Old Name")})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "access denied")
}

func TestIdentityResource_Delete_AValueTheServiceDoesNotShowIsAnErrorNamingIt(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Contoso Web", nil), nil).AnyTimes()

	resp := identityAdoptionDelete(t, identityRSResource(mock), identityRSPrior("Contoso Web", nil), &identityPrior{DisplayName: identityAdoptionStr("Old Name")})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestIdentityResource_Delete_OfAGoneIdentityIsNotAnError(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{}, nil)

	resp := identityAdoptionDelete(t, identityRSResource(mock), identityRSPrior("Contoso Web", nil), &identityPrior{DisplayName: identityAdoptionStr("Old Name")})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_Delete_ImportedResourceLeavesTheIdentity(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t)) // no call is expected

	resp := identityAdoptionDelete(t, identityRSResource(mock), identityRSPrior("Contoso Web", map[string]string{"Colour": "blue"}), nil)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityResource_Update_RecordsNamesTheConfigurationAdds(t *testing.T) {
	identityRSFastPolling(t)
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	gomock.InOrder(
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Theirs", map[string]string{"Colour": "blue", "Size": "theirs"}), nil),
		mock.EXPECT().UpdateIdentity(gomock.Any(), gomock.Any()).Return(nil),
		mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(identityRSRecord("Mine", map[string]string{"Colour": "blue", "Size": "mine"}), nil),
	)
	r := identityRSResource(mock)
	prior := identityRSPrior("", map[string]string{"Colour": "blue"})
	plan := identityRSModel("Mine", map[string]string{"Colour": "blue", "Size": "mine"})
	resp := &resource.UpdateResponse{State: identityRSState(t, prior)}
	store := identityAdoptionInitPrivate(t, resp)
	raw, err := json.Marshal(identityPrior{Properties: adoption.Bag{"Colour": identityAdoptionStr("blue")}})
	require.NoError(t, err)
	require.False(t, store.SetKey(context.Background(), identityPriorKey, raw).HasError())

	r.Update(context.Background(), resource.UpdateRequest{Plan: identityRSPlan(t, plan), State: identityRSState(t, prior)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got, found := identityAdoptionRecorded(t, store)
	require.True(t, found)
	require.NotNil(t, got.Properties["Size"])
	assert.Equal(t, "theirs", *got.Properties["Size"], "the value the identity held before the update wrote it")
	require.NotNil(t, got.DisplayName)
	assert.Equal(t, "Theirs", *got.DisplayName, "a name managed from now on is recorded as the identity had it")
}
