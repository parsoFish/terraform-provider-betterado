//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const build06EndpointUUID = "5b9a6a8c-4c46-4f5e-8f8b-0a3a6f4c1d11"

func TestBuildSourceProvidersDataSource_FlattensCapabilitiesAndTriggers(t *testing.T) {
	env := build06NewEnv(t)
	ci := build.DefinitionTriggerTypeValues.ContinuousIntegration
	interval := 15
	env.mock.EXPECT().ListSourceProviders(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.ListSourceProvidersArgs) (*[]build.SourceProviderAttributes, error) {
			assert.Equal(t, "proj", *args.Project)
			return &[]build.SourceProviderAttributes{
				{
					Name:                  build06StringPtr("TfsGit"),
					SupportedCapabilities: &map[string]bool{"queryBranches": false, "queryPullRequest": true},
					SupportedTriggers: &[]build.SupportedTrigger{{
						Type:                   &ci,
						NotificationType:       build06StringPtr("polling"),
						DefaultPollingInterval: &interval,
						SupportedCapabilities:  &map[string]build.SupportLevel{"branchFilters": build.SupportLevelValues.Required},
					}},
				},
				{Name: build06StringPtr("Bare")},
			}, nil
		},
	)

	resp, s := build06Read(t, &BuildSourceProvidersDataSource{client: env.client}, &buildSourceProvidersModel{ProjectID: types.StringValue("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSourceProvidersModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	_ = s

	assert.Equal(t, "proj", got.ID.ValueString())
	require.Len(t, got.Providers, 2)
	tfs := got.Providers[0]
	assert.Equal(t, "TfsGit", tfs.Name.ValueString())
	assert.Equal(t, map[string]bool{"queryBranches": false, "queryPullRequest": true}, tfs.SupportedCapabilities)
	require.Len(t, tfs.SupportedTriggers, 1)
	assert.Equal(t, "continuousIntegration", tfs.SupportedTriggers[0].Type.ValueString())
	assert.Equal(t, "polling", tfs.SupportedTriggers[0].NotificationType.ValueString())
	assert.Equal(t, int64(15), tfs.SupportedTriggers[0].DefaultPollingInterval.ValueInt64())
	assert.Equal(t, map[string]string{"branchFilters": "required"}, tfs.SupportedTriggers[0].SupportedCapabilities)

	bare := got.Providers[1]
	assert.NotNil(t, bare.SupportedCapabilities, "a provider without capabilities reads as an empty map")
	assert.Empty(t, bare.SupportedTriggers)
}

func TestBuildSourceProvidersDataSource_ReturnsAnAPIError(t *testing.T) {
	env := build06NewEnv(t)
	env.mock.EXPECT().ListSourceProviders(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := build06Read(t, &BuildSourceProvidersDataSource{client: env.client}, &buildSourceProvidersModel{ProjectID: types.StringValue("proj")})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestBuildSourceRepositoriesDataSource_PassesTheLookupAndFlattens(t *testing.T) {
	env := build06NewEnv(t)
	env.mock.EXPECT().ListRepositories(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.ListRepositoriesArgs) (*build.SourceRepositories, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, "GitHub", *args.ProviderName)
			require.NotNil(t, args.ServiceEndpointId)
			assert.Equal(t, uuid.MustParse(build06EndpointUUID), *args.ServiceEndpointId)
			assert.Nil(t, args.Repository)
			require.NotNil(t, args.ResultSet)
			assert.Equal(t, build.ResultSetValues.Top, *args.ResultSet)
			return &build.SourceRepositories{Repositories: &[]build.SourceRepository{
				{
					Id: build06StringPtr("r1"), Name: build06StringPtr("web"), FullName: build06StringPtr("contoso/web"),
					DefaultBranch: build06StringPtr("refs/heads/main"), Url: build06StringPtr("https://example.invalid/web"),
					SourceProviderName: build06StringPtr("GitHub"), Properties: &map[string]string{"isFork": "False"},
				},
				{Id: build06StringPtr("r2")},
			}}, nil
		},
	)

	cfg := &buildSourceRepositoriesModel{
		ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("GitHub"),
		ServiceEndpointID: types.StringValue(build06EndpointUUID), ResultSet: types.StringValue("top"),
	}
	resp, _ := build06Read(t, &BuildSourceRepositoriesDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSourceRepositoriesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())

	assert.Equal(t, "proj/GitHub/"+build06EndpointUUID, got.ID.ValueString())
	require.Len(t, got.Repositories, 2)
	r := got.Repositories[0]
	assert.Equal(t, "r1", r.ID.ValueString())
	assert.Equal(t, "web", r.Name.ValueString())
	assert.Equal(t, "contoso/web", r.FullName.ValueString())
	assert.Equal(t, "refs/heads/main", r.DefaultBranch.ValueString())
	assert.Equal(t, "https://example.invalid/web", r.URL.ValueString())
	assert.Equal(t, "GitHub", r.SourceProviderName.ValueString())
	assert.Equal(t, map[string]string{"isFork": "False"}, r.Properties)
	assert.NotNil(t, got.Repositories[1].Properties)
	assert.True(t, got.Repositories[1].Name.IsNull())
}

func TestBuildSourceRepositoriesDataSource_NoRepositoriesIsAnEmptyList(t *testing.T) {
	env := build06NewEnv(t)
	env.mock.EXPECT().ListRepositories(gomock.Any(), gomock.Any()).Return(&build.SourceRepositories{}, nil)
	cfg := &buildSourceRepositoriesModel{ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("TfsGit")}
	resp, _ := build06Read(t, &BuildSourceRepositoriesDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSourceRepositoriesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.NotNil(t, got.Repositories)
	assert.Empty(t, got.Repositories)
	assert.Equal(t, "proj/TfsGit", got.ID.ValueString())
}

func TestBuildSourceRepositoriesDataSource_RejectsABadServiceEndpointAndReturnsAPIErrors(t *testing.T) {
	env := build06NewEnv(t)
	bad := &buildSourceRepositoriesModel{ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("GitHub"), ServiceEndpointID: types.StringValue("not-a-uuid")}
	resp, _ := build06Read(t, &BuildSourceRepositoriesDataSource{client: env.client}, bad)
	assert.True(t, resp.Diagnostics.HasError(), "a malformed service connection ID is refused before any call")

	env.mock.EXPECT().ListRepositories(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ok := &buildSourceRepositoriesModel{ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("TfsGit")}
	resp, _ = build06Read(t, &BuildSourceRepositoriesDataSource{client: env.client}, ok)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestBuildSourceBranchesDataSource_PassesTheLookupAndKeepsTheServiceOrder(t *testing.T) {
	env := build06NewEnv(t)
	env.mock.EXPECT().ListBranches(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.ListBranchesArgs) (*[]string, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, "TfsGit", *args.ProviderName)
			assert.Equal(t, "repo-id", *args.Repository)
			assert.Equal(t, "refs/heads/main", *args.BranchName)
			assert.Nil(t, args.ServiceEndpointId)
			return &[]string{"refs/heads/main", "refs/heads/a"}, nil
		},
	)
	cfg := &buildSourceBranchesModel{
		ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("TfsGit"),
		Repository: types.StringValue("repo-id"), BranchName: types.StringValue("refs/heads/main"),
	}
	resp, _ := build06Read(t, &BuildSourceBranchesDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSourceBranchesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{"refs/heads/main", "refs/heads/a"}, got.Branches)
	assert.Equal(t, "proj/TfsGit/repo-id/refs/heads/main", got.ID.ValueString())
}

func TestBuildSourceBranchesDataSource_NoBranchesIsAnEmptyListAndErrorsAreReturned(t *testing.T) {
	env := build06NewEnv(t)
	cfg := &buildSourceBranchesModel{ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("TfsGit")}

	env.mock.EXPECT().ListBranches(gomock.Any(), gomock.Any()).Return(&[]string{}, nil)
	resp, _ := build06Read(t, &BuildSourceBranchesDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSourceBranchesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.NotNil(t, got.Branches)
	assert.Empty(t, got.Branches)

	env.mock.EXPECT().ListBranches(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ = build06Read(t, &BuildSourceBranchesDataSource{client: env.client}, cfg)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestBuildSourcePullRequestDataSource_FlattensThePullRequest(t *testing.T) {
	env := build06NewEnv(t)
	draft := true
	env.mock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetPullRequestArgs) (*build.PullRequest, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, "TfsGit", *args.ProviderName)
			assert.Equal(t, "14", *args.PullRequestId)
			assert.Equal(t, "repo-id", *args.RepositoryId)
			assert.Nil(t, args.ServiceEndpointId)
			return &build.PullRequest{
				Id: build06StringPtr("14"), Title: build06StringPtr("Add the thing"), Description: build06StringPtr("why"),
				CurrentState: build06StringPtr("Active"), Draft: &draft,
				SourceBranchRef: build06StringPtr("refs/heads/feature"), TargetBranchRef: build06StringPtr("refs/heads/main"),
				SourceRepositoryOwner: build06StringPtr("contoso"),
				Author: &webapi.IdentityRef{
					Id: build06StringPtr("u1"), DisplayName: build06StringPtr("Ada"), UniqueName: build06StringPtr("ada@example.invalid"),
				},
			}, nil
		},
	)
	cfg := &buildSourcePullRequestModel{
		ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("TfsGit"),
		PullRequestID: types.StringValue("14"), RepositoryID: types.StringValue("repo-id"),
	}
	resp, _ := build06Read(t, &BuildSourcePullRequestDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSourcePullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())

	assert.Equal(t, "proj/TfsGit/14", got.ID.ValueString())
	assert.Equal(t, "Add the thing", got.Title.ValueString())
	assert.Equal(t, "why", got.Description.ValueString())
	assert.Equal(t, "Active", got.CurrentState.ValueString())
	assert.True(t, got.Draft.ValueBool())
	assert.Equal(t, "refs/heads/feature", got.SourceBranchRef.ValueString())
	assert.Equal(t, "refs/heads/main", got.TargetBranchRef.ValueString())
	assert.Equal(t, "contoso", got.SourceRepositoryOwner.ValueString())
	assert.True(t, got.TargetRepositoryOwner.IsNull())
	require.NotNil(t, got.Author)
	assert.Equal(t, "Ada", got.Author.DisplayName.ValueString())
	assert.Equal(t, "ada@example.invalid", got.Author.UniqueName.ValueString())
	assert.Equal(t, "u1", got.Author.ID.ValueString())
}

func TestBuildSourcePullRequestDataSource_LeavesUnreportedFieldsNullAndReturnsErrors(t *testing.T) {
	env := build06NewEnv(t)
	cfg := &buildSourcePullRequestModel{
		ProjectID: types.StringValue("proj"), ProviderName: types.StringValue("TfsGit"), PullRequestID: types.StringValue("14"),
	}

	env.mock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(&build.PullRequest{Id: build06StringPtr("14")}, nil)
	resp, _ := build06Read(t, &BuildSourcePullRequestDataSource{client: env.client}, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSourcePullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Nil(t, got.Author)
	assert.True(t, got.Draft.IsNull())
	assert.True(t, got.Title.IsNull())

	env.mock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ = build06Read(t, &BuildSourcePullRequestDataSource{client: env.client}, cfg)
	assert.True(t, resp.Diagnostics.HasError())

	env.mock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp, _ = build06Read(t, &BuildSourcePullRequestDataSource{client: env.client}, cfg)
	assert.True(t, resp.Diagnostics.HasError(), "a nil pull request is an error, not an empty result")
}
