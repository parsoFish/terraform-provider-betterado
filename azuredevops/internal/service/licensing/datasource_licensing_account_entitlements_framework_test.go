//go:build all || data_licensing_account_entitlements

package licensing

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func licensingAccountEntitlementsTestUserID(n int) string {
	return fmt.Sprintf("00000000-0000-0000-0000-%012d", n)
}

// licensingAccountEntitlementsTestBatch builds n licences numbered from first.
func licensingAccountEntitlementsTestBatch(first, n int) []licensingreads.AccountEntitlement {
	out := make([]licensingreads.AccountEntitlement, 0, n)
	for i := first; i < first+n; i++ {
		out = append(out, licensingAccountEntitlementTestEntitlement(licensingAccountEntitlementsTestUserID(i)))
	}
	return out
}

func TestLicensingAccountEntitlementsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewLicensingAccountEntitlementsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_licensing_account_entitlements", resp.TypeName)
}

func TestLicensingAccountEntitlementsDataSource_Configure(t *testing.T) {
	licensingAccountEntitlementTestConfigure(t, NewLicensingAccountEntitlementsDataSource().(datasource.DataSourceWithConfigure))
}

func TestLicensingAccountEntitlementsDataSource_Read_List(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	top, skip := licensingAccountEntitlementsPageSize, 0
	batch := licensingAccountEntitlementsTestBatch(1, 2)
	reads.EXPECT().
		ListAccountEntitlements(clients.Ctx, licensingreads.ListAccountEntitlementsArgs{Top: &top, Skip: &skip}).
		Return(&batch, nil).
		Times(1)

	var out licensingAccountEntitlementsDataModel
	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementsDataSource(), clients, &licensingAccountEntitlementsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "all", out.ID.ValueString())
	require.Len(t, out.Entitlements, 2)
	assert.Equal(t, licensingAccountEntitlementsTestUserID(1), out.Entitlements[0].UserID.ValueString())
	assert.Equal(t, "Account-Express", out.Entitlements[0].License.ValueString())
	assert.Equal(t, "Jane Doe", out.Entitlements[0].User.DisplayName.ValueString())
	assert.Equal(t, licensingAccountEntitlementsTestUserID(2), out.Entitlements[1].UserID.ValueString())
}

func TestLicensingAccountEntitlementsDataSource_Read_ListPagesUntilShortPage(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	top := licensingAccountEntitlementsPageSize
	skip0, skip1 := 0, licensingAccountEntitlementsPageSize
	full := licensingAccountEntitlementsTestBatch(1, top)
	short := licensingAccountEntitlementsTestBatch(top+1, 3)
	gomock.InOrder(
		reads.EXPECT().ListAccountEntitlements(clients.Ctx, licensingreads.ListAccountEntitlementsArgs{Top: &top, Skip: &skip0}).Return(&full, nil),
		reads.EXPECT().ListAccountEntitlements(clients.Ctx, licensingreads.ListAccountEntitlementsArgs{Top: &top, Skip: &skip1}).Return(&short, nil),
	)

	var out licensingAccountEntitlementsDataModel
	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementsDataSource(), clients, &licensingAccountEntitlementsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.Len(t, out.Entitlements, top+3)
	assert.Equal(t, licensingAccountEntitlementsTestUserID(top+3), out.Entitlements[top+2].UserID.ValueString())
}

func TestLicensingAccountEntitlementsDataSource_Read_SearchFollowsContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	filter, token := "name eq 'jane'", "page2"
	first := licensingAccountEntitlementsTestBatch(1, 1)
	second := licensingAccountEntitlementsTestBatch(2, 1)
	gomock.InOrder(
		reads.EXPECT().
			SearchAccountEntitlements(clients.Ctx, licensingreads.SearchAccountEntitlementsArgs{Filter: &filter}).
			Return(&licensingreads.SearchPage{AccountEntitlements: &first, ContinuationToken: &token}, nil),
		reads.EXPECT().
			SearchAccountEntitlements(clients.Ctx, licensingreads.SearchAccountEntitlementsArgs{Filter: &filter, ContinuationToken: &token}).
			Return(&licensingreads.SearchPage{AccountEntitlements: &second}, nil),
	)

	var out licensingAccountEntitlementsDataModel
	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementsDataSource(), clients, &licensingAccountEntitlementsDataModel{
		Filter: types.StringValue(filter),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, filter, out.ID.ValueString())
	require.Len(t, out.Entitlements, 2)
	assert.Equal(t, licensingAccountEntitlementsTestUserID(2), out.Entitlements[1].UserID.ValueString())
}

func TestLicensingAccountEntitlementsDataSource_Read_SearchTokenThatDoesNotAdvanceIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	token := "same"
	empty := []licensingreads.AccountEntitlement{}
	reads.EXPECT().
		SearchAccountEntitlements(clients.Ctx, gomock.Any()).
		Return(&licensingreads.SearchPage{AccountEntitlements: &empty, ContinuationToken: &token}, nil).
		Times(2)

	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementsDataSource(), clients, &licensingAccountEntitlementsDataModel{
		Filter: types.StringValue("name eq 'x'"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "twice")
}

func TestLicensingAccountEntitlementsDataSource_Read_NoMatchIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().SearchAccountEntitlements(clients.Ctx, gomock.Any()).Return(&licensingreads.SearchPage{}, nil).Times(1)

	var out licensingAccountEntitlementsDataModel
	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementsDataSource(), clients, &licensingAccountEntitlementsDataModel{
		Filter: types.StringValue("name eq 'nobody'"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Entitlements)
	assert.Empty(t, out.Entitlements)
}

func TestLicensingAccountEntitlementsDataSource_Read_APIErrors(t *testing.T) {
	status := http.StatusBadRequest
	wrapped := azuredevops.WrappedError{StatusCode: &status, Message: licensingAccountEntitlementTestStr("Invalid filter")}
	for name, tc := range map[string]struct {
		input  licensingAccountEntitlementsDataModel
		expect func(reads *azdosdkmocks.MockLicensingreadsClient, ctx context.Context)
	}{
		"list": {
			input: licensingAccountEntitlementsDataModel{},
			expect: func(reads *azdosdkmocks.MockLicensingreadsClient, ctx context.Context) {
				reads.EXPECT().ListAccountEntitlements(ctx, gomock.Any()).Return(nil, wrapped)
			},
		},
		"search": {
			input: licensingAccountEntitlementsDataModel{Filter: types.StringValue("bogus")},
			expect: func(reads *azdosdkmocks.MockLicensingreadsClient, ctx context.Context) {
				reads.EXPECT().SearchAccountEntitlements(ctx, gomock.Any()).Return(nil, wrapped)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
			clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
			tc.expect(reads, clients.Ctx)

			resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementsDataSource(), clients, &tc.input, nil)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, "Error reading account entitlements", resp.Diagnostics.Errors()[0].Summary())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Invalid filter")
		})
	}
}
