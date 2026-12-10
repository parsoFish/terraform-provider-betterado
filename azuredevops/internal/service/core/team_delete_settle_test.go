//go:build all || core

package core

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func teamDeleteTestResource(t *testing.T) (*TeamResource, *azdosdkmocks.MockCoreClient, *azdosdkmocks.MockDashboardClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	coreMock := azdosdkmocks.NewMockCoreClient(ctrl)
	dashMock := azdosdkmocks.NewMockDashboardClient(ctrl)
	return &TeamResource{client: &client.AggregatedClient{CoreClient: coreMock, DashboardClient: dashMock, Ctx: context.Background()}}, coreMock, dashMock
}

func TestSettleTeamDeleted_WaitsUntilTheTeamAndItsDashboardsAreGone(t *testing.T) {
	r, coreMock, dashMock := teamDeleteTestResource(t)
	id := uuid.New()
	listed := &[]adocore.WebApiTeam{{Id: &id}}
	gone := &[]adocore.WebApiTeam{}
	gomock.InOrder(
		coreMock.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(listed, nil),
		coreMock.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(gone, nil).MinTimes(2),
	)
	served := &[]dashboard.Dashboard{{}}
	gomock.InOrder(
		dashMock.EXPECT().GetDashboardsByProject(gomock.Any(), gomock.Any()).Return(served, nil),
		dashMock.EXPECT().GetDashboardsByProject(gomock.Any(), gomock.Any()).Return(&[]dashboard.Dashboard{}, nil).MinTimes(2),
	)

	diags := r.settleTeamDeleted(context.Background(), "project", id.String(), 5*time.Second, time.Millisecond)

	assert.Empty(t, diags, "a team that goes is not reported")
}

func TestSettleTeamDeleted_ATeamThatKeepsReadingIsAWarningNotAnError(t *testing.T) {
	r, coreMock, _ := teamDeleteTestResource(t)
	id := uuid.New()
	coreMock.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(&[]adocore.WebApiTeam{{Id: &id}}, nil).AnyTimes()

	diags := r.settleTeamDeleted(context.Background(), "project", id.String(), 30*time.Millisecond, time.Millisecond)

	require.Len(t, diags, 1)
	assert.False(t, diags.HasError(), "the service accepted the delete: failing would leave a team the user cannot remove from state")
	assert.Equal(t, 1, diags.WarningsCount())
	assert.Contains(t, diags[0].Detail(), "timed out")
}
