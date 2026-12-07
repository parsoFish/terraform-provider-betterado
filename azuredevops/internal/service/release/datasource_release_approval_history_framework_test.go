//go:build all || data_release_approval_history

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseinstancereads"
)

func TestReleaseApprovalHistoryDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseApprovalHistoryDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_approval_history", resp.TypeName)
}

func TestReleaseApprovalHistoryDataSource_Configure(t *testing.T) {
	releaseDataSourceTestConfigure(t, NewReleaseApprovalHistoryDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseApprovalHistoryDataSource_ReadMapsTheApprovalAndItsHistory(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseinstancereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseInstanceReadsClient: reads, Ctx: context.Background()}

	projectID := uuid.NewString()
	stepID := 31
	created := time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)
	approvalType := releaseapi.ApprovalTypeValues.PreDeploy
	status := releaseapi.ApprovalStatusValues.Approved
	reads.EXPECT().
		GetApprovalHistory(gomock.Any(), releaseinstancereads.GetApprovalHistoryArgs{Project: &projectID, ApprovalStepId: &stepID}).
		Return(&releaseapi.ReleaseApproval{
			Id:           converter.Int(stepID),
			ApprovalType: &approvalType,
			Status:       &status,
			Approver:     &webapi.IdentityRef{DisplayName: converter.String("[Fabrikam]\\Release Approvers")},
			ApprovedBy:   &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
			Attempt:      converter.Int(2),
			Rank:         converter.Int(1),
			Revision:     converter.Int(4),
			IsAutomated:  converter.Bool(false),
			Comments:     converter.String("ship it"),
			CreatedOn:    &azuredevops.Time{Time: created},
			ModifiedOn:   &azuredevops.Time{Time: created.Add(time.Hour)},
			History: &[]releaseapi.ReleaseApprovalHistory{
				{
					Revision:   converter.Int(1),
					Approver:   &webapi.IdentityRef{DisplayName: converter.String("Grace Hopper")},
					ChangedBy:  &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
					Comments:   converter.String("reassigned"),
					CreatedOn:  &azuredevops.Time{Time: created},
					ModifiedOn: &azuredevops.Time{Time: created.Add(time.Minute)},
				},
				{Revision: converter.Int(2)},
			},
		}, nil)

	var out releaseApprovalHistoryDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseApprovalHistoryDataSource(), clients, &releaseApprovalHistoryDataModel{
		ProjectID:      types.StringValue(projectID),
		ApprovalStepID: types.Int64Value(int64(stepID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-approval-history-"+projectID+"-31", out.ID.ValueString())
	assert.Equal(t, "preDeploy", out.ApprovalType.ValueString())
	assert.Equal(t, "approved", out.Status.ValueString())
	assert.Equal(t, "[Fabrikam]\\Release Approvers", out.Approver.ValueString())
	assert.Equal(t, "Ada Lovelace", out.ApprovedBy.ValueString())
	assert.Equal(t, int64(2), out.Attempt.ValueInt64())
	assert.Equal(t, int64(1), out.Rank.ValueInt64())
	assert.Equal(t, int64(4), out.Revision.ValueInt64())
	assert.False(t, out.IsAutomated.ValueBool())
	assert.Equal(t, "ship it", out.Comments.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", out.CreatedOn.ValueString())
	assert.Equal(t, "2026-03-04T06:06:07Z", out.ModifiedOn.ValueString())

	require.Len(t, out.History, 2)
	assert.Equal(t, int64(1), out.History[0].Revision.ValueInt64())
	assert.Equal(t, "Grace Hopper", out.History[0].Approver.ValueString())
	assert.Equal(t, "Ada Lovelace", out.History[0].ChangedBy.ValueString())
	assert.Equal(t, "reassigned", out.History[0].Comments.ValueString())
	assert.Equal(t, "2026-03-04T05:07:07Z", out.History[0].ModifiedOn.ValueString())
	assert.Equal(t, int64(2), out.History[1].Revision.ValueInt64())
	assert.False(t, out.History[1].Comments.IsNull(), "an absent value is empty, not null")
	assert.Empty(t, out.History[1].CreatedOn.ValueString())
}

// The service answers an approval step that has no history with a record whose fields are all zero.
func TestReleaseApprovalHistoryDataSource_ReadOfAnEmptyRecordHasNoNullAndNoHistory(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseinstancereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseInstanceReadsClient: reads, Ctx: context.Background()}
	undefinedType := releaseapi.ApprovalTypeValues.Undefined
	undefinedStatus := releaseapi.ApprovalStatusValues.Undefined
	reads.EXPECT().GetApprovalHistory(gomock.Any(), gomock.Any()).Return(&releaseapi.ReleaseApproval{
		Id: converter.Int(0), ApprovalType: &undefinedType, Status: &undefinedStatus,
	}, nil)

	var out releaseApprovalHistoryDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseApprovalHistoryDataSource(), clients, &releaseApprovalHistoryDataModel{
		ProjectID: types.StringValue(uuid.NewString()), ApprovalStepID: types.Int64Value(5),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "undefined", out.Status.ValueString())
	assert.False(t, out.CreatedOn.IsNull())
	assert.Empty(t, out.CreatedOn.ValueString())
	assert.Empty(t, out.Approver.ValueString())
	assert.NotNil(t, out.History)
	assert.Empty(t, out.History)
}

func TestReleaseApprovalHistoryDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseinstancereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseInstanceReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetApprovalHistory(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseDataSourceTestRead(t, NewReleaseApprovalHistoryDataSource(), clients, &releaseApprovalHistoryDataModel{
		ProjectID: types.StringValue(uuid.NewString()), ApprovalStepID: types.Int64Value(5),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
