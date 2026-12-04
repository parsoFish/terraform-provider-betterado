//go:build all || data_group_entitlement_members

package memberentitlementmanagement

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/groupentitlementmembers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const groupEntitlementMembersTestGroup = "11111111-1111-1111-1111-111111111111"

func groupEntitlementMembersTestStr(s string) *string { return &s }

// groupEntitlementMembersTestRead configures the data source with clients,
// reads it for the group id and decodes the resulting state into output.
func groupEntitlementMembersTestRead(t *testing.T, clients *client.AggregatedClient, groupID string, output *groupEntitlementMembersDataModel) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewGroupEntitlementMembersDataSource()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema diagnostics: %v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &groupEntitlementMembersDataModel{GroupID: types.StringValue(groupID)}).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}

	var configureResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: clients}, &configureResp)
	require.False(t, configureResp.Diagnostics.HasError(), "configure diagnostics: %v", configureResp.Diagnostics)

	resp := datasource.ReadResponse{
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)},
	}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, &resp)
	if !resp.Diagnostics.HasError() && output != nil {
		require.False(t, resp.State.Get(ctx, output).HasError())
	}
	return resp
}

func groupEntitlementMembersTestMember(id string) memberentitlementmanagement.UserEntitlement {
	memberID := uuid.MustParse(id)
	license := licensing.AccountLicenseTypeValues.Express
	source := licensing.LicensingSourceValues.Account
	msdn := licensing.MsdnLicenseTypeValues.None
	assignment := licensing.AssignmentSourceValues.GroupRule
	status := accounts.AccountUserStatusValues.Active
	return memberentitlementmanagement.UserEntitlement{
		Id: &memberID,
		AccessLevel: &licensing.AccessLevel{
			AccountLicenseType: &license,
			LicensingSource:    &source,
			MsdnLicenseType:    &msdn,
			AssignmentSource:   &assignment,
			Status:             &status,
			LicenseDisplayName: groupEntitlementMembersTestStr("Basic"),
			StatusMessage:      groupEntitlementMembersTestStr(""),
		},
		DateCreated:      &azuredevops.Time{Time: time.Date(2024, time.June, 19, 8, 45, 14, 0, time.UTC)},
		LastAccessedDate: &azuredevops.Time{},
		User: &graph.GraphUser{
			DisplayName:   groupEntitlementMembersTestStr("Jane Doe"),
			PrincipalName: groupEntitlementMembersTestStr("jane@fabrikam.example"),
			MailAddress:   groupEntitlementMembersTestStr("jane@fabrikam.example"),
			Descriptor:    groupEntitlementMembersTestStr("aad.abc"),
			Origin:        groupEntitlementMembersTestStr("aad"),
			OriginId:      groupEntitlementMembersTestStr("origin-1"),
			SubjectKind:   groupEntitlementMembersTestStr("user"),
			Domain:        groupEntitlementMembersTestStr("tenant"),
		},
	}
}

func TestGroupEntitlementMembersDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewGroupEntitlementMembersDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_group_entitlement_members", resp.TypeName)
}

func TestGroupEntitlementMembersDataSource_Configure(t *testing.T) {
	ds := NewGroupEntitlementMembersDataSource().(datasource.DataSourceWithConfigure)
	var nilResp datasource.ConfigureResponse
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
	require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")
	var wrongResp datasource.ConfigureResponse
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
	require.True(t, wrongResp.Diagnostics.HasError())
}

func TestGroupEntitlementMembersDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockGroupentitlementmembersClient(ctrl)
	clients := &client.AggregatedClient{GroupEntitlementMembersClient: reads, Ctx: context.Background()}
	group := uuid.MustParse(groupEntitlementMembersTestGroup)
	maxResults := groupEntitlementMembersPageSize
	members := []memberentitlementmanagement.UserEntitlement{groupEntitlementMembersTestMember("22222222-2222-2222-2222-222222222222")}
	reads.EXPECT().
		GetGroupMembers(clients.Ctx, groupentitlementmembers.GetGroupMembersArgs{GroupId: &group, MaxResults: &maxResults}).
		Return(&groupentitlementmembers.MembersPage{Members: &members}, nil).
		Times(1)

	var out groupEntitlementMembersDataModel
	resp := groupEntitlementMembersTestRead(t, clients, groupEntitlementMembersTestGroup, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, groupEntitlementMembersTestGroup, out.ID.ValueString())
	require.Len(t, out.Members, 1)
	m := out.Members[0]
	assert.Equal(t, "22222222-2222-2222-2222-222222222222", m.ID.ValueString())
	assert.Equal(t, "express", m.AccountLicenseType.ValueString())
	assert.Equal(t, "account", m.LicensingSource.ValueString())
	assert.Equal(t, "none", m.MsdnLicenseType.ValueString())
	assert.Equal(t, "groupRule", m.AssignmentSource.ValueString())
	assert.Equal(t, "active", m.Status.ValueString())
	assert.Equal(t, "Basic", m.LicenseDisplayName.ValueString())
	assert.Equal(t, "", m.StatusMessage.ValueString())
	assert.Equal(t, "2024-06-19T08:45:14Z", m.DateCreated.ValueString())
	assert.True(t, m.LastAccessedDate.IsNull(), "the zero date means never")
	require.NotNil(t, m.User)
	assert.Equal(t, "Jane Doe", m.User.DisplayName.ValueString())
	assert.Equal(t, "jane@fabrikam.example", m.User.PrincipalName.ValueString())
	assert.Equal(t, "jane@fabrikam.example", m.User.MailAddress.ValueString())
	assert.Equal(t, "aad.abc", m.User.Descriptor.ValueString())
	assert.Equal(t, "aad", m.User.Origin.ValueString())
	assert.Equal(t, "origin-1", m.User.OriginID.ValueString())
	assert.Equal(t, "user", m.User.SubjectKind.ValueString())
	assert.Equal(t, "tenant", m.User.Domain.ValueString())
}

func TestGroupEntitlementMembersDataSource_Read_NoMembersIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockGroupentitlementmembersClient(ctrl)
	clients := &client.AggregatedClient{GroupEntitlementMembersClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetGroupMembers(clients.Ctx, gomock.Any()).Return(&groupentitlementmembers.MembersPage{}, nil).Times(1)

	var out groupEntitlementMembersDataModel
	resp := groupEntitlementMembersTestRead(t, clients, groupEntitlementMembersTestGroup, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Members)
	assert.Empty(t, out.Members)
}

func TestGroupEntitlementMembersDataSource_Read_SparseMember(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockGroupentitlementmembersClient(ctrl)
	clients := &client.AggregatedClient{GroupEntitlementMembersClient: reads, Ctx: context.Background()}
	members := []memberentitlementmanagement.UserEntitlement{{}}
	reads.EXPECT().GetGroupMembers(clients.Ctx, gomock.Any()).Return(&groupentitlementmembers.MembersPage{Members: &members}, nil).Times(1)

	var out groupEntitlementMembersDataModel
	resp := groupEntitlementMembersTestRead(t, clients, groupEntitlementMembersTestGroup, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.Len(t, out.Members, 1)
	assert.True(t, out.Members[0].ID.IsNull())
	assert.True(t, out.Members[0].AccountLicenseType.IsNull())
	assert.Nil(t, out.Members[0].User)
}

func TestGroupEntitlementMembersDataSource_Read_FollowsContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockGroupentitlementmembersClient(ctrl)
	clients := &client.AggregatedClient{GroupEntitlementMembersClient: reads, Ctx: context.Background()}
	group := uuid.MustParse(groupEntitlementMembersTestGroup)
	maxResults := groupEntitlementMembersPageSize
	token := "page2"
	first := []memberentitlementmanagement.UserEntitlement{groupEntitlementMembersTestMember("22222222-2222-2222-2222-222222222222")}
	second := []memberentitlementmanagement.UserEntitlement{groupEntitlementMembersTestMember("33333333-3333-3333-3333-333333333333")}
	gomock.InOrder(
		reads.EXPECT().
			GetGroupMembers(clients.Ctx, groupentitlementmembers.GetGroupMembersArgs{GroupId: &group, MaxResults: &maxResults}).
			Return(&groupentitlementmembers.MembersPage{Members: &first, ContinuationToken: &token}, nil),
		reads.EXPECT().
			GetGroupMembers(clients.Ctx, groupentitlementmembers.GetGroupMembersArgs{GroupId: &group, MaxResults: &maxResults, PagingToken: &token}).
			Return(&groupentitlementmembers.MembersPage{Members: &second}, nil),
	)

	var out groupEntitlementMembersDataModel
	resp := groupEntitlementMembersTestRead(t, clients, groupEntitlementMembersTestGroup, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.Len(t, out.Members, 2)
	assert.Equal(t, "33333333-3333-3333-3333-333333333333", out.Members[1].ID.ValueString())
}

func TestGroupEntitlementMembersDataSource_Read_TokenThatDoesNotAdvanceIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockGroupentitlementmembersClient(ctrl)
	clients := &client.AggregatedClient{GroupEntitlementMembersClient: reads, Ctx: context.Background()}
	token := "same"
	reads.EXPECT().
		GetGroupMembers(clients.Ctx, gomock.Any()).
		Return(&groupentitlementmembers.MembersPage{ContinuationToken: &token}, nil).
		Times(2)

	resp := groupEntitlementMembersTestRead(t, clients, groupEntitlementMembersTestGroup, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "twice")
}

func TestGroupEntitlementMembersDataSource_Read_InvalidGroupID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	clients := &client.AggregatedClient{GroupEntitlementMembersClient: azdosdkmocks.NewMockGroupentitlementmembersClient(ctrl), Ctx: context.Background()}

	resp := groupEntitlementMembersTestRead(t, clients, "not-a-uuid", nil)
	require.True(t, resp.Diagnostics.HasError(), "no API call is expected, and an error must be reported")
	assert.Equal(t, "Invalid group_id", resp.Diagnostics.Errors()[0].Summary())
}

func TestGroupEntitlementMembersDataSource_Read_APIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockGroupentitlementmembersClient(ctrl)
	clients := &client.AggregatedClient{GroupEntitlementMembersClient: reads, Ctx: context.Background()}
	status := http.StatusBadRequest
	reads.EXPECT().GetGroupMembers(clients.Ctx, gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: &status, Message: groupEntitlementMembersTestStr("This id does not belong to a group.")}).Times(1)

	resp := groupEntitlementMembersTestRead(t, clients, groupEntitlementMembersTestGroup, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading group entitlement members", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not belong to a group")
}
