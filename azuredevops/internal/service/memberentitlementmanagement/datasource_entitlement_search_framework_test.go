//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestEntitlementSearchDataSources_Metadata(t *testing.T) {
	for typeName, ds := range map[string]datasource.DataSource{
		"betterado_user_entitlements":   NewUserEntitlementsDataSource(),
		"betterado_member_entitlements": NewMemberEntitlementsDataSource(),
	} {
		var resp datasource.MetadataResponse
		ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		assert.Equal(t, typeName, resp.TypeName)
		entitlementReadsTestConfigure(t, ds)
	}
}

func entitlementSearchTestRow(id, name string) entitlementreads.Entitlement {
	subject := &entitlementreads.GraphMember{
		DisplayName:   converter.String(name),
		PrincipalName: converter.String(name + "@example.invalid"),
		SubjectKind:   converter.String("user"),
		Origin:        converter.String("aad"),
	}
	return entitlementreads.Entitlement{
		Id:               converter.String(id),
		DateCreated:      converter.String("2026-01-02T03:04:05Z"),
		LastAccessedDate: converter.String("0001-01-01T00:00:00Z"),
		AccessLevel: &entitlementreads.AccessLevel{
			AccountLicenseType: converter.String("express"),
			LicenseDisplayName: converter.String("Basic"),
			Status:             converter.String("active"),
		},
		User: subject,
		ProjectEntitlements: &[]entitlementreads.ProjectEntitlement{{
			AssignmentSource: converter.String("unknown"),
			Group:            &entitlementreads.Group{DisplayName: converter.String("Project Contributors"), GroupType: converter.String("projectContributor")},
			ProjectRef:       &entitlementreads.Ref{Id: converter.String("p-1"), Name: converter.String("Fabrikam")},
			TeamRefs:         &[]entitlementreads.Ref{{Id: converter.String("t-1"), Name: converter.String("Fabrikam Team")}},
		}},
		Extensions: &[]entitlementreads.Extension{{Id: converter.String("ms.feed"), Name: converter.String("Feed"), Source: converter.String("account"), AssignmentSource: converter.String("implicit")}},
		GroupAssignments: &[]entitlementreads.GroupAssignment{{
			Id:          converter.String("ga-1"),
			Group:       &entitlementreads.GraphMember{DisplayName: converter.String("Contoso Group"), Descriptor: converter.String("vssgp.x")},
			LicenseRule: &entitlementreads.AccessLevel{LicenseDisplayName: converter.String("Basic")},
		}},
	}
}

func TestUserEntitlementsDataSource_Read_FollowsEveryPage(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}

	first := entitlementreads.SearchEntitlementsArgs{
		Filter:  converter.String("licenseId eq 'Account-Express'"),
		OrderBy: converter.String("name desc"),
		Select:  converter.String("projects,extensions,groupRules"),
	}
	second := first
	second.ContinuationToken = converter.String("page-2")
	gomock.InOrder(
		reads.EXPECT().SearchUserEntitlements(clients.Ctx, first).Return(&entitlementreads.EntitlementPage{
			ContinuationToken: converter.String("page-2"),
			TotalCount:        converter.Int(2),
			Members:           &[]entitlementreads.Entitlement{entitlementSearchTestRow("u-1", "Ada")},
			Items:             &[]entitlementreads.Entitlement{entitlementSearchTestRow("u-1", "Ada")},
		}, nil),
		reads.EXPECT().SearchUserEntitlements(clients.Ctx, second).Return(&entitlementreads.EntitlementPage{
			Items: &[]entitlementreads.Entitlement{entitlementSearchTestRow("u-2", "Bob")},
		}, nil),
	)

	var out userEntitlementsDataModel
	resp := entitlementReadsTestRead(t, NewUserEntitlementsDataSource(), clients, &userEntitlementsDataModel{
		Filter:  types.StringValue("licenseId eq 'Account-Express'"),
		OrderBy: types.StringValue("name desc"),
		Select:  types.StringValue("projects,extensions,groupRules"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "user-entitlements", out.ID.ValueString())
	assert.Equal(t, int64(2), out.TotalCount.ValueInt64(), "the total comes from the first page")
	require.Len(t, out.Entitlements, 2)
	row := out.Entitlements[0]
	assert.Equal(t, "u-1", row.ID.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", row.DateCreated.ValueString())
	assert.Equal(t, "0001-01-01T00:00:00Z", row.LastAccessedDate.ValueString())
	require.NotNil(t, row.AccessLevel)
	assert.Equal(t, "Basic", row.AccessLevel.LicenseDisplayName.ValueString())
	require.NotNil(t, row.Member)
	assert.Equal(t, "Ada", row.Member.DisplayName.ValueString())
	assert.Equal(t, "aad", row.Member.Origin.ValueString())
	require.Len(t, row.ProjectEntitlements, 1)
	assert.Equal(t, "Fabrikam", row.ProjectEntitlements[0].ProjectName.ValueString())
	assert.Equal(t, "Project Contributors", row.ProjectEntitlements[0].GroupDisplayName.ValueString())
	require.Len(t, row.ProjectEntitlements[0].TeamRefs, 1)
	assert.Equal(t, "Fabrikam Team", row.ProjectEntitlements[0].TeamRefs[0].Name.ValueString())
	require.Len(t, row.Extensions, 1)
	assert.Equal(t, "ms.feed", row.Extensions[0].ID.ValueString())
	require.Len(t, row.GroupAssignments, 1)
	assert.Equal(t, "Contoso Group", row.GroupAssignments[0].GroupDisplayName.ValueString())
	require.NotNil(t, row.GroupAssignments[0].LicenseRule)
	assert.Equal(t, "u-2", out.Entitlements[1].ID.ValueString())
}

func TestUserEntitlementsDataSource_Read_NoMatchYieldsEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().SearchUserEntitlements(clients.Ctx, entitlementreads.SearchEntitlementsArgs{}).
		Return(&entitlementreads.EntitlementPage{TotalCount: converter.Int(0)}, nil).Times(1)

	var out userEntitlementsDataModel
	resp := entitlementReadsTestRead(t, NewUserEntitlementsDataSource(), clients, &userEntitlementsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Entitlements)
	assert.Empty(t, out.Entitlements)
	assert.Equal(t, int64(0), out.TotalCount.ValueInt64())
}

func TestUserEntitlementsDataSource_Read_EmptyListsOfARow(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().SearchUserEntitlements(clients.Ctx, entitlementreads.SearchEntitlementsArgs{}).
		Return(&entitlementreads.EntitlementPage{Items: &[]entitlementreads.Entitlement{{Id: converter.String("u-1")}}}, nil).Times(1)

	var out userEntitlementsDataModel
	resp := entitlementReadsTestRead(t, NewUserEntitlementsDataSource(), clients, &userEntitlementsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.Len(t, out.Entitlements, 1)
	row := out.Entitlements[0]
	assert.Nil(t, row.Member, "a row without a member has a null member")
	assert.Nil(t, row.AccessLevel)
	assert.NotNil(t, row.Extensions)
	assert.NotNil(t, row.GroupAssignments)
	assert.NotNil(t, row.ProjectEntitlements)
}

func TestUserEntitlementsDataSource_Read_ServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().SearchUserEntitlements(clients.Ctx, gomock.Any()).Return(nil, errors.New("Invalid filter")).Times(1)

	resp := entitlementReadsTestRead(t, NewUserEntitlementsDataSource(), clients, &userEntitlementsDataModel{
		Filter: types.StringValue("nonsense"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Invalid filter")
}

func TestMemberEntitlementsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}

	row := entitlementSearchTestRow("m-1", "Ada")
	row.Member, row.User = row.User, nil // the member search names the subject "member"
	reads.EXPECT().SearchMemberEntitlements(clients.Ctx, entitlementreads.SearchEntitlementsArgs{Filter: converter.String("name eq 'Ada'")}).
		Return(&entitlementreads.EntitlementPage{
			TotalCount: converter.Int(1),
			Items:      &[]entitlementreads.Entitlement{row},
		}, nil).Times(1)

	var out memberEntitlementsDataModel
	resp := entitlementReadsTestRead(t, NewMemberEntitlementsDataSource(), clients, &memberEntitlementsDataModel{
		Filter: types.StringValue("name eq 'Ada'"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "member-entitlements", out.ID.ValueString())
	assert.Equal(t, int64(1), out.TotalCount.ValueInt64())
	require.Len(t, out.Members, 1)
	assert.Equal(t, "m-1", out.Members[0].ID.ValueString())
	require.NotNil(t, out.Members[0].Member)
	assert.Equal(t, "Ada", out.Members[0].Member.DisplayName.ValueString())
}

func TestMemberEntitlementsDataSource_Read_ServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().SearchMemberEntitlements(clients.Ctx, gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	resp := entitlementReadsTestRead(t, NewMemberEntitlementsDataSource(), clients, &memberEntitlementsDataModel{}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestEntitlementSearchDataSources_InputsRejectEmpty(t *testing.T) {
	for _, ds := range []datasource.DataSource{NewUserEntitlementsDataSource(), NewMemberEntitlementsDataSource()} {
		for _, attribute := range []string{"filter", "order_by", "select"} {
			assert.True(t, entitlementReadsTestValidate(t, ds, attribute, ""), attribute)
			assert.False(t, entitlementReadsTestValidate(t, ds, attribute, "name"), attribute)
		}
	}
}

func TestEntitlementReadsSearchAll_RepeatedTokenIsAnError(t *testing.T) {
	calls := 0
	_, _, err := entitlementReadsSearchAll(context.Background(), func(context.Context, entitlementreads.SearchEntitlementsArgs) (*entitlementreads.EntitlementPage, error) {
		calls++
		return &entitlementreads.EntitlementPage{ContinuationToken: converter.String("same")}, nil
	}, entitlementreads.SearchEntitlementsArgs{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "repeated")
	assert.Equal(t, 2, calls)
}

func TestEntitlementReadsSearchAll_PageCap(t *testing.T) {
	calls := 0
	_, _, err := entitlementReadsSearchAll(context.Background(), func(context.Context, entitlementreads.SearchEntitlementsArgs) (*entitlementreads.EntitlementPage, error) {
		calls++
		return &entitlementreads.EntitlementPage{ContinuationToken: converter.String(fmt.Sprintf("page-%d", calls))}, nil
	}, entitlementreads.SearchEntitlementsArgs{})
	require.Error(t, err)
	assert.Equal(t, entitlementReadsMaxPages, calls)
}

func TestEntitlementReadsSearchAll_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := entitlementReadsSearchAll(ctx, func(context.Context, entitlementreads.SearchEntitlementsArgs) (*entitlementreads.EntitlementPage, error) {
		t.Fatal("must not search with a cancelled context")
		return nil, nil
	}, entitlementreads.SearchEntitlementsArgs{})
	require.ErrorIs(t, err, context.Canceled)
}

func TestEntitlementReadsSearchAll_NilPageIsAnError(t *testing.T) {
	_, _, err := entitlementReadsSearchAll(context.Background(), func(context.Context, entitlementreads.SearchEntitlementsArgs) (*entitlementreads.EntitlementPage, error) {
		return nil, nil
	}, entitlementreads.SearchEntitlementsArgs{})
	require.Error(t, err)
}
