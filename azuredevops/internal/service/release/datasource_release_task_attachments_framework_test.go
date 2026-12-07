//go:build all || release

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestReleaseTaskAttachmentsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseTaskAttachmentsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_task_attachments", resp.TypeName)
}

func TestReleaseTaskAttachmentsDataSource_Configure(t *testing.T) {
	releaseRuntimeTestConfigure(t, NewReleaseTaskAttachmentsDataSource().(datasource.DataSourceWithConfigure))
}

func releaseTaskAttachmentsTestInput(plan string) *releaseTaskAttachmentsDataModel {
	return &releaseTaskAttachmentsDataModel{
		ProjectID:     types.StringValue("Contoso Web"),
		ReleaseID:     types.Int64Value(12),
		EnvironmentID: types.Int64Value(8),
		AttemptID:     types.Int64Value(1),
		PlanID:        types.StringValue(plan),
		Type:          types.StringValue("summary"),
	}
}

func TestReleaseTaskAttachmentsDataSource_ReadMapsEveryAttachment(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}

	plan, record, timeline := uuid.New(), uuid.New(), uuid.New()
	project, releaseID, environmentID, attemptID, attachmentType := "Contoso Web", 12, 8, 1, "summary"
	created := time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)
	sdk.EXPECT().
		GetReleaseTaskAttachments(gomock.Any(), releaseapi.GetReleaseTaskAttachmentsArgs{
			Project: &project, ReleaseId: &releaseID, EnvironmentId: &environmentID, AttemptId: &attemptID, PlanId: &plan, Type: &attachmentType,
		}).
		Return(&[]releaseapi.ReleaseTaskAttachment{
			{
				Name:       converter.String("coverage.md"),
				Type:       converter.String("summary"),
				RecordId:   &record,
				TimelineId: &timeline,
				CreatedOn:  &azuredevops.Time{Time: created},
				ModifiedOn: &azuredevops.Time{Time: created.Add(time.Minute)},
				ModifiedBy: &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
			},
			{Name: converter.String("bare.txt")},
		}, nil)

	var out releaseTaskAttachmentsDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseTaskAttachmentsDataSource(), clients, releaseTaskAttachmentsTestInput(plan.String()), &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-task-attachments-Contoso Web-12-8-1-"+plan.String()+"-summary", out.ID.ValueString())
	require.Len(t, out.Attachments, 2)
	first := out.Attachments[0]
	assert.Equal(t, "coverage.md", first.Name.ValueString())
	assert.Equal(t, "summary", first.Type.ValueString())
	assert.Equal(t, record.String(), first.RecordID.ValueString())
	assert.Equal(t, timeline.String(), first.TimelineID.ValueString())
	assert.Equal(t, "2026-12-07T11:00:00Z", first.CreatedOn.ValueString())
	assert.Equal(t, "2026-12-07T11:01:00Z", first.ModifiedOn.ValueString())
	assert.Equal(t, "Ada Lovelace", first.ModifiedBy.ValueString())
	second := out.Attachments[1]
	assert.Equal(t, "bare.txt", second.Name.ValueString())
	assert.False(t, second.RecordID.IsNull(), "an absent value is empty, not null")
	assert.Empty(t, second.RecordID.ValueString())
}

func TestReleaseTaskAttachmentsDataSource_ReadOfAnEmptyTypeIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}
	sdk.EXPECT().GetReleaseTaskAttachments(gomock.Any(), gomock.Any()).Return(&[]releaseapi.ReleaseTaskAttachment{}, nil)

	var out releaseTaskAttachmentsDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseTaskAttachmentsDataSource(), clients, releaseTaskAttachmentsTestInput(uuid.NewString()), &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Attachments)
	assert.Empty(t, out.Attachments)
}

func TestReleaseTaskAttachmentsDataSource_ReadRejectsAPlanIDThatIsNotAUUID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl) // no call is expected
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}

	resp := releaseRuntimeTestRead(t, NewReleaseTaskAttachmentsDataSource(), clients, releaseTaskAttachmentsTestInput("not-a-uuid"), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not-a-uuid")
}

func TestReleaseTaskAttachmentsDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}
	sdk.EXPECT().GetReleaseTaskAttachments(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseRuntimeTestRead(t, NewReleaseTaskAttachmentsDataSource(), clients, releaseTaskAttachmentsTestInput(uuid.NewString()), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
