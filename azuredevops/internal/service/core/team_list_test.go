//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func listedTeam(id uuid.UUID, name, description string) adocore.WebApiTeam {
	return adocore.WebApiTeam{Id: &id, Name: converter.String(name), Description: converter.String(description)}
}

func newTeamListClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	m := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &client.AggregatedClient{CoreClient: m}, m
}

// The team list answers with the new name straight after a rename while a GET
// by id keeps the old one for a while: the listed entry is what the resource
// must trust.
func TestFindListedTeam_ReturnsTheListedEntry(t *testing.T) {
	t.Parallel()
	agg, m := newTeamListClient(t)
	id := uuid.New()
	m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(&[]adocore.WebApiTeam{
		listedTeam(uuid.New(), "other", "x"),
		listedTeam(id, "renamed", "new description"),
	}, nil)

	got, err := findListedTeam(context.Background(), agg, "project", id.String())
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "renamed", *got.Name)
	assert.Equal(t, "new description", *got.Description)
}

func TestFindListedTeam_PagesThroughTheList(t *testing.T) {
	t.Parallel()
	agg, m := newTeamListClient(t)
	id := uuid.New()
	first := make([]adocore.WebApiTeam, teamListPageSize)
	for i := range first {
		first[i] = listedTeam(uuid.New(), "filler", "")
	}
	gomock.InOrder(
		m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamsArgs) (*[]adocore.WebApiTeam, error) {
			assert.Equal(t, 0, *a.Skip)
			assert.Equal(t, teamListPageSize, *a.Top)
			return &first, nil
		}),
		m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamsArgs) (*[]adocore.WebApiTeam, error) {
			assert.Equal(t, teamListPageSize, *a.Skip)
			return &[]adocore.WebApiTeam{listedTeam(id, "on page two", "")}, nil
		}),
	)

	got, err := findListedTeam(context.Background(), agg, "project", id.String())
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "on page two", *got.Name)
}

func TestFindListedTeam_AbsentIsErrTeamNotListed(t *testing.T) {
	t.Parallel()
	agg, m := newTeamListClient(t)
	m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(&[]adocore.WebApiTeam{listedTeam(uuid.New(), "other", "")}, nil)

	got, err := findListedTeam(context.Background(), agg, "project", uuid.NewString())
	assert.Nil(t, got)
	assert.ErrorIs(t, err, errTeamNotListed)
}

func TestFindListedTeam_ListErrorIsReturned(t *testing.T) {
	t.Parallel()
	agg, m := newTeamListClient(t)
	boom := errors.New("boom")
	m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(nil, boom)

	_, err := findListedTeam(context.Background(), agg, "project", uuid.NewString())
	assert.ErrorIs(t, err, boom)
	assert.NotErrorIs(t, err, errTeamNotListed)
}

func TestApplyListedTeam(t *testing.T) {
	t.Parallel()
	model := teamModel{}
	applyListedTeam(&model, &adocore.WebApiTeam{Name: converter.String("n")})
	assert.Equal(t, "n", model.Name.ValueString())
	assert.Equal(t, "", model.Description.ValueString(), "an omitted description is the empty string")
}
