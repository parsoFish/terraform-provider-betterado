//go:build all || data_release_definition_history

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
)

func TestReleaseDefinitionHistoryDataSource_Configure(t *testing.T) {
	releaseDataSourceTestConfigure(t, NewReleaseDefinitionHistoryDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseDefinitionHistoryDataSource_ReadExposesRevisionIdentityAndAPIVersion(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}

	projectID := uuid.NewString()
	defID := 7
	changedAt := time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)
	change := releaseapi.AuditActionValues.Update
	releaseClient.EXPECT().
		GetReleaseDefinitionHistory(clients.Ctx, releaseapi.GetReleaseDefinitionHistoryArgs{Project: &projectID, DefinitionId: &defID}).
		Return(&[]releaseapi.ReleaseDefinitionRevision{
			{
				ApiVersion: converter.String("7.1"),
				Revision:   converter.Int(2),
				ChangedBy: &webapi.IdentityRef{
					DisplayName: converter.String("Ada Lovelace"),
					Id:          converter.String("2d6f0b88-3c1a-4a5e-9f5b-1d7d0a3b9c11"),
					UniqueName:  converter.String("ada@fabrikam.example"),
				},
				ChangedDate: &azuredevops.Time{Time: changedAt},
				ChangeType:  &change,
				Comment:     converter.String("tightened approvals"),
			},
			{Revision: converter.Int(1)},
		}, nil)

	var out releaseDefinitionHistoryDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseDefinitionHistoryDataSource(), clients, &releaseDefinitionHistoryDataModel{
		ProjectID:           types.StringValue(projectID),
		ReleaseDefinitionID: types.Int64Value(int64(defID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	require.Len(t, out.Revisions, 2)
	first := out.Revisions[0]
	assert.Equal(t, int64(2), first.Revision.ValueInt64())
	assert.Equal(t, "7.1", first.APIVersion.ValueString())
	assert.Equal(t, "Ada Lovelace", first.ChangedBy.ValueString())
	assert.Equal(t, "2d6f0b88-3c1a-4a5e-9f5b-1d7d0a3b9c11", first.ChangedByID.ValueString())
	assert.Equal(t, "ada@fabrikam.example", first.ChangedByUniqueName.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", first.ChangedDate.ValueString())
	assert.Equal(t, "update", first.ChangeType.ValueString())
	assert.Equal(t, "tightened approvals", first.Comment.ValueString())

	// A revision the service reports without an identity or api-version leaves the new attributes empty, not null.
	second := out.Revisions[1]
	assert.Equal(t, int64(1), second.Revision.ValueInt64())
	assert.False(t, second.APIVersion.IsNull())
	assert.Empty(t, second.APIVersion.ValueString())
	assert.False(t, second.ChangedByID.IsNull())
	assert.Empty(t, second.ChangedByID.ValueString())
	assert.Empty(t, second.ChangedByUniqueName.ValueString())
}

func TestReleaseDefinitionHistoryDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}
	releaseClient.EXPECT().GetReleaseDefinitionHistory(clients.Ctx, gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseDataSourceTestRead(t, NewReleaseDefinitionHistoryDataSource(), clients, &releaseDefinitionHistoryDataModel{
		ProjectID:           types.StringValue(uuid.NewString()),
		ReleaseDefinitionID: types.Int64Value(3),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
