//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const userDSDescriptor = "aad.dXNlcg"

func userDSSchemaFor(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	NewUserDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func runUserDS(t *testing.T, mock *azdosdkmocks.MockGraphClient) (*datasource.ReadResponse, userDataSourceModel) {
	t.Helper()
	s := userDSSchemaFor(t).Schema
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	cfgState := tfsdk.State{Schema: s, Raw: raw}
	cfg := userDataSourceModel{
		ID: types.StringNull(), Descriptor: types.StringValue(userDSDescriptor), DisplayName: types.StringNull(),
		Domain: types.StringNull(), MailAddress: types.StringNull(), Origin: types.StringNull(),
		OriginID: types.StringNull(), PrincipalName: types.StringNull(), SubjectKind: types.StringNull(),
		DirectoryAlias: types.StringNull(), IsDeletedInOrigin: types.BoolNull(), MetaType: types.StringNull(),
		UserID: types.StringNull(), LegacyDescriptor: types.StringNull(),
	}
	require.False(t, cfgState.Set(context.Background(), &cfg).HasError())

	d := &userDataSource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)
	var got userDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func userDSAPIUser() *graph.GraphUser {
	return &graph.GraphUser{
		Descriptor:    converter.String(userDSDescriptor),
		SubjectKind:   converter.String("user"),
		PrincipalName: converter.String("jane@example.invalid"),
		MailAddress:   converter.String("jane@example.invalid"),
		Origin:        converter.String("aad"),
		OriginId:      converter.String("origin-1"),
		DisplayName:   converter.String("Jane"),
		Domain:        converter.String("tenant"),
	}
}

func TestUserDataSource_Schema_NewComputedAttributes(t *testing.T) {
	s := userDSSchemaFor(t).Schema
	for _, n := range []string{"directory_alias", "is_deleted_in_origin", "meta_type", "user_id", "legacy_descriptor"} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
		assert.False(t, a.IsRequired(), n)
	}
}

func TestUserDataSource_Read_FillsTheNewAttributes(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	u := userDSAPIUser()
	u.DirectoryAlias = converter.String("jane")
	u.IsDeletedInOrigin = converter.Bool(true)
	u.MetaType = converter.String("guest")
	u.LegacyDescriptor = converter.String("Microsoft.IdentityModel.Claims.ClaimsIdentity;x")
	mock.EXPECT().GetUser(gomock.Any(), graph.GetUserArgs{UserDescriptor: converter.String(userDSDescriptor)}).Return(u, nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), graph.GetStorageKeyArgs{SubjectDescriptor: converter.String(userDSDescriptor)}).
		Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil)

	resp, got := runUserDS(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "jane", got.DirectoryAlias.ValueString())
	assert.True(t, got.IsDeletedInOrigin.ValueBool())
	assert.False(t, got.IsDeletedInOrigin.IsNull())
	assert.Equal(t, "guest", got.MetaType.ValueString())
	assert.Equal(t, testStorageKey.String(), got.UserID.ValueString())
	assert.Equal(t, "Microsoft.IdentityModel.Claims.ClaimsIdentity;x", got.LegacyDescriptor.ValueString())
	assert.Equal(t, "Jane", got.DisplayName.ValueString(), "existing attributes keep working")
}

func TestUserDataSource_Read_AbsentFieldsAreNull(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(userDSAPIUser(), nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil)

	resp, got := runUserDS(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	// The service leaves these out for a user that is not backed by Entra ID.
	assert.True(t, got.DirectoryAlias.IsNull())
	assert.True(t, got.IsDeletedInOrigin.IsNull())
	assert.True(t, got.MetaType.IsNull())
	assert.True(t, got.LegacyDescriptor.IsNull())
	assert.False(t, got.UserID.IsNull())
}

func TestUserDataSource_Read_StorageKeyErrorIsReported(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(userDSAPIUser(), nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, errors.New("storage key boom"))

	resp, _ := runUserDS(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "storage key boom")
}

func TestUserDataSource_Read_MissingStorageKeyValueIsNull(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(userDSAPIUser(), nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{}, nil)

	resp, got := runUserDS(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.UserID.IsNull())
}

func TestUserDataSource_Read_UserErrorIsReported(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(nil, errors.New("user boom"))

	resp, _ := runUserDS(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "user boom")
}
