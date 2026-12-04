//go:build all || git

package git

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitPullRequestDataTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGitPullRequestDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func TestGitPullRequestDataSource_schemaMirrorsTheResource(t *testing.T) {
	ds := gitPullRequestDataTestSchema(t)
	res := gitPullRequestTestSchema(t)
	for name := range res.Attributes {
		assert.Contains(t, ds.Attributes, name, "the data source has no attribute %q", name)
	}
	assert.Len(t, ds.Attributes, len(res.Attributes))

	assert.True(t, ds.Attributes["pull_request_id"].IsRequired())
	for _, name := range []string{"project_id", "repository_id"} {
		assert.True(t, ds.Attributes[name].IsOptional() && ds.Attributes[name].IsComputed(), name)
	}
	for name, a := range ds.Attributes {
		if name == "pull_request_id" || name == "project_id" || name == "repository_id" {
			continue
		}
		assert.True(t, a.IsComputed() && !a.IsRequired() && !a.IsOptional(), "%s is read-only", name)
	}
}

func gitPullRequestDataTestRead(t *testing.T, cfg gitPullRequestModel, setup func(gitMock *azdosdkmocks.MockGitClient)) *datasource.ReadResponse {
	t.Helper()
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	setup(gitMock)
	d := &gitPullRequestDataSource{clients: &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}}

	s := gitPullRequestDataTestSchema(t)
	config := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &cfg).HasError())
	config.Raw = state.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	return resp
}

// gitPullRequestDataTestConfig is a configuration that sets what the caller gives and leaves the rest null.
func gitPullRequestDataTestConfig(project, repository string) gitPullRequestModel {
	cfg := gitPullRequestModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), RepositoryID: types.StringNull(), PullRequestID: types.Int64Value(gitPullRequestTestID),
		SourceBranch: types.StringNull(), TargetBranch: types.StringNull(), Title: types.StringNull(), Description: types.StringNull(),
		IsDraft: types.BoolNull(), Status: types.StringNull(), AutoComplete: types.BoolNull(),
		CompletionOptions: types.ObjectNull(gitPullRequestCompletionAttrTypes), Labels: types.SetNull(types.StringType),
		ArtifactID: types.StringNull(), AutoCompleteSetBy: types.ObjectNull(gitPullRequestIdentityAttrTypes),
		CreatedBy: types.ObjectNull(gitPullRequestIdentityAttrTypes), CreationDate: types.StringNull(),
		ClosedBy: types.ObjectNull(gitPullRequestIdentityAttrTypes), ClosedDate: types.StringNull(), CommitIDs: types.ListNull(types.StringType),
		HasMultipleMergeBases: types.BoolNull(), LastMergeCommitID: types.StringNull(), SourceRepositoryID: types.StringNull(),
		MergeOptions: types.ObjectNull(gitPullRequestMergeOptionsAttrTypes), Properties: types.MapNull(types.StringType),
		WorkItemIDs: types.SetNull(types.Int64Type), Reviewers: types.ListNull(types.ObjectType{AttrTypes: gitPullRequestReviewerAttrTypes}),
		LastMergeSourceCommitID: types.StringNull(), LastMergeTargetCommitID: types.StringNull(), MergeFailureMessage: types.StringNull(),
		MergeFailureType: types.StringNull(), MergeStatus: types.StringNull(), SupportsIterations: types.BoolNull(),
	}
	if project != "" {
		cfg.ProjectID = types.StringValue(project)
	}
	if repository != "" {
		cfg.RepositoryID = types.StringValue(repository)
	}
	return cfg
}

func gitPullRequestDataTestParts(t *testing.T, gitMock *azdosdkmocks.MockGitClient) {
	gitMock.EXPECT().GetPullRequestLabels(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetPullRequestLabelsArgs) (*[]core.WebApiTagDefinition, error) {
			assert.Equal(t, testRepoUUID.String(), *args.RepositoryId, "the parts are addressed by the repository the service reported")
			return &[]core.WebApiTagDefinition{{Name: converter.String("label")}}, nil
		},
	)
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{{Id: converter.String("6")}}, nil)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(map[string]interface{}{
		"value": map[string]interface{}{"mine": map[string]interface{}{"$value": "v"}},
	}, nil)
}

func TestGitPullRequestDataSource_readByRepository(t *testing.T) {
	resp := gitPullRequestDataTestRead(t, gitPullRequestDataTestConfig("the-project", testRepoUUID.String()), func(gitMock *azdosdkmocks.MockGitClient) {
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.GetPullRequestArgs) (*git.GitPullRequest, error) {
				assert.Equal(t, "the-project", *args.Project)
				assert.Equal(t, testRepoUUID.String(), *args.RepositoryId)
				assert.Equal(t, gitPullRequestTestID, *args.PullRequestId)
				return gitPullRequestTestAPI(), nil
			},
		)
		gitPullRequestDataTestParts(t, gitMock)
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testRepoUUID.String()+"/42", got.ID.ValueString())
	assert.Equal(t, "the-project", got.ProjectID.ValueString(), "the configured spelling of the project stays")
	assert.Equal(t, "A title", got.Title.ValueString())
	assert.Equal(t, "succeeded", got.MergeStatus.ValueString())
	assert.Equal(t, gitPullRequestTestStringMap(map[string]string{"mine": "v"}), got.Properties)
	assert.True(t, got.WorkItemIDs.Equal(gitPullRequestTestIntSet(6)))
	assert.Equal(t, 1, len(got.Labels.Elements()))
}

func TestGitPullRequestDataSource_readByIDAloneTakesProjectAndRepositoryFromTheService(t *testing.T) {
	resp := gitPullRequestDataTestRead(t, gitPullRequestDataTestConfig("", ""), func(gitMock *azdosdkmocks.MockGitClient) {
		gitMock.EXPECT().GetPullRequestById(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.GetPullRequestByIdArgs) (*git.GitPullRequest, error) {
				assert.Equal(t, gitPullRequestTestID, *args.PullRequestId)
				assert.Nil(t, args.Project)
				return gitPullRequestTestAPI(), nil
			},
		)
		gitPullRequestDataTestParts(t, gitMock)
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testRepoUUID.String(), got.RepositoryID.ValueString())
	assert.Equal(t, testProjectUUID.String(), got.ProjectID.ValueString())
	assert.Equal(t, int64(gitPullRequestTestID), got.PullRequestID.ValueInt64())
}

func TestGitPullRequestDataSource_aMissingPullRequestIsAnError(t *testing.T) {
	resp := gitPullRequestDataTestRead(t, gitPullRequestDataTestConfig("", testRepoUUID.String()), func(gitMock *azdosdkmocks.MockGitClient) {
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)})
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestGitPullRequestDataSource_anAnswerWithoutARepositoryIsAnError(t *testing.T) {
	resp := gitPullRequestDataTestRead(t, gitPullRequestDataTestConfig("", ""), func(gitMock *azdosdkmocks.MockGitClient) {
		pr := gitPullRequestTestAPI()
		pr.Repository = nil
		gitMock.EXPECT().GetPullRequestById(gomock.Any(), gomock.Any()).Return(pr, nil)
	})
	require.True(t, resp.Diagnostics.HasError())
}

func TestGitPullRequestDataSource_aFailedPartIsAnError(t *testing.T) {
	resp := gitPullRequestDataTestRead(t, gitPullRequestDataTestConfig("", ""), func(gitMock *azdosdkmocks.MockGitClient) {
		gitMock.EXPECT().GetPullRequestById(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
		gitMock.EXPECT().GetPullRequestLabels(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)})
	})
	require.True(t, resp.Diagnostics.HasError())
}
