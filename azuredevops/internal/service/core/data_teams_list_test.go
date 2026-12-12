//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func teamsListTestClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	m := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &client.AggregatedClient{CoreClient: m}, m
}

func teamsListTestPage(n int) *[]adocore.WebApiTeam {
	page := make([]adocore.WebApiTeam, n)
	for i := range page {
		page[i] = listedTeam(uuid.New(), "t", "")
	}
	return &page
}

// With a project the project's own team list is read, expanding the identity
// and passing the mine filter through.
func TestListTeamsForDataSource_ProjectScopeUsesGetTeams(t *testing.T) {
	t.Parallel()
	agg, m := teamsListTestClient(t)
	m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamsArgs) (*[]adocore.WebApiTeam, error) {
		assert.Equal(t, "proj", *a.ProjectId)
		assert.True(t, *a.Mine)
		assert.True(t, *a.ExpandIdentity)
		assert.Equal(t, 0, *a.Skip)
		return teamsListTestPage(2), nil
	})

	got, err := listTeamsForDataSource(context.Background(), agg, teamsListRequest{ProjectID: "proj", Mine: true})
	require.NoError(t, err)
	assert.Len(t, got, 2)
}

// Without a project the single organisation-wide route is used: no project
// listing and no per-project call.
func TestListTeamsForDataSource_OrganisationScopeUsesGetAllTeams(t *testing.T) {
	t.Parallel()
	agg, m := teamsListTestClient(t)
	m.EXPECT().GetAllTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetAllTeamsArgs) (*[]adocore.WebApiTeam, error) {
		assert.False(t, *a.Mine)
		assert.True(t, *a.ExpandIdentity)
		return teamsListTestPage(3), nil
	})

	got, err := listTeamsForDataSource(context.Background(), agg, teamsListRequest{})
	require.NoError(t, err)
	assert.Len(t, got, 3)
}

// Without top every page is read, so a project with more teams than one page
// holds is not truncated.
func TestListTeamsForDataSource_PagesUntilAShortPage(t *testing.T) {
	t.Parallel()
	agg, m := teamsListTestClient(t)
	gomock.InOrder(
		m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamsArgs) (*[]adocore.WebApiTeam, error) {
			assert.Equal(t, 0, *a.Skip)
			assert.Equal(t, teamListPageSize, *a.Top)
			return teamsListTestPage(teamListPageSize), nil
		}),
		m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamsArgs) (*[]adocore.WebApiTeam, error) {
			assert.Equal(t, teamListPageSize, *a.Skip)
			return teamsListTestPage(5), nil
		}),
	)

	got, err := listTeamsForDataSource(context.Background(), agg, teamsListRequest{ProjectID: "proj"})
	require.NoError(t, err)
	assert.Len(t, got, teamListPageSize+5)
}

func TestListTeamsForDataSource_PagesTheOrganisationRoute(t *testing.T) {
	t.Parallel()
	agg, m := teamsListTestClient(t)
	gomock.InOrder(
		m.EXPECT().GetAllTeams(gomock.Any(), gomock.Any()).Return(teamsListTestPage(teamListPageSize), nil),
		m.EXPECT().GetAllTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetAllTeamsArgs) (*[]adocore.WebApiTeam, error) {
			assert.Equal(t, teamListPageSize, *a.Skip)
			return teamsListTestPage(0), nil
		}),
	)

	got, err := listTeamsForDataSource(context.Background(), agg, teamsListRequest{})
	require.NoError(t, err)
	assert.Len(t, got, teamListPageSize)
}

// top bounds the result and skip is passed through as the first offset.
func TestListTeamsForDataSource_TopAndSkip(t *testing.T) {
	t.Parallel()
	agg, m := teamsListTestClient(t)
	m.EXPECT().GetTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamsArgs) (*[]adocore.WebApiTeam, error) {
		assert.Equal(t, 7, *a.Skip)
		assert.Equal(t, 3, *a.Top)
		return teamsListTestPage(3), nil
	})

	got, err := listTeamsForDataSource(context.Background(), agg, teamsListRequest{ProjectID: "proj", Top: converter.Int(3), Skip: 7})
	require.NoError(t, err)
	assert.Len(t, got, 3)
}

// A top larger than a page is served in pages and stops at top.
func TestListTeamsForDataSource_TopAcrossPages(t *testing.T) {
	t.Parallel()
	agg, m := teamsListTestClient(t)
	gomock.InOrder(
		m.EXPECT().GetAllTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetAllTeamsArgs) (*[]adocore.WebApiTeam, error) {
			assert.Equal(t, teamListPageSize, *a.Top)
			return teamsListTestPage(teamListPageSize), nil
		}),
		m.EXPECT().GetAllTeams(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetAllTeamsArgs) (*[]adocore.WebApiTeam, error) {
			assert.Equal(t, 10, *a.Top)
			assert.Equal(t, teamListPageSize, *a.Skip)
			return teamsListTestPage(10), nil
		}),
	)

	got, err := listTeamsForDataSource(context.Background(), agg, teamsListRequest{Top: converter.Int(teamListPageSize + 10)})
	require.NoError(t, err)
	assert.Len(t, got, teamListPageSize+10)
}

func TestListTeamsForDataSource_ReturnsTheListError(t *testing.T) {
	t.Parallel()
	agg, m := teamsListTestClient(t)
	m.EXPECT().GetAllTeams(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	_, err := listTeamsForDataSource(context.Background(), agg, teamsListRequest{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

// The read-only fields the list returns reach the state element; what the
// service did not return is null, never an empty string.
func TestFlattenTeamsDataSourceItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	id, projectID := uuid.New(), uuid.New()
	team := &adocore.WebApiTeam{
		Id:          &id,
		ProjectId:   &projectID,
		Name:        converter.String("name"),
		Description: converter.String("desc"),
		ProjectName: converter.String("proj"),
		IdentityUrl: converter.String("https://identity"),
		Identity:    &identity.Identity{Descriptor: converter.String("Microsoft.TeamFoundation.Identity;S-1-9-1")},
	}

	obj, diags := flattenTeamsDataSourceItem(ctx, team, "vssgp.abc", []string{"m"}, []string{"a"})
	require.False(t, diags.HasError(), diags)
	attrs := obj.Attributes()
	assert.Equal(t, id.String(), attrs["id"].String()[1:len(attrs["id"].String())-1])
	assert.Contains(t, attrs["descriptor"].String(), "vssgp.abc")
	assert.Contains(t, attrs["project_name"].String(), "proj")
	assert.Contains(t, attrs["identity_url"].String(), "https://identity")
	assert.Contains(t, attrs["identity_descriptor"].String(), "S-1-9-1")

	bare, diags := flattenTeamsDataSourceItem(ctx, &adocore.WebApiTeam{}, "", nil, nil)
	require.False(t, diags.HasError(), diags)
	assert.True(t, bare.Attributes()["project_name"].IsNull())
	assert.True(t, bare.Attributes()["identity_url"].IsNull())
	assert.True(t, bare.Attributes()["identity_descriptor"].IsNull())
}
