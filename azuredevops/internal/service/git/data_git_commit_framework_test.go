//go:build all || git

package git

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitCommitTestRepo   = "11111111-1111-1111-1111-111111111111"
	gitCommitTestCommit = "0123456789abcdef0123456789abcdef01234567"
)

// gitCommitTestRead configures a data source with the mock, builds a config that sets only the
// given attributes and runs Read.
func gitCommitTestRead(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient, set map[string]any) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: agg}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values := map[string]tftypes.Value{}
	for name, attrType := range objType.AttributeTypes {
		if v, set := set[name]; set {
			values[name] = tftypes.NewValue(attrType, v)
		} else {
			values[name] = tftypes.NewValue(attrType, nil)
		}
	}
	raw := tftypes.NewValue(objType, values)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

func gitCommitTestAPITime(s string) *azuredevops.Time {
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &azuredevops.Time{Time: parsed}
}

func gitCommitTestStatus(id int, name, genre string, state git.GitStatusState) git.GitStatus {
	return git.GitStatus{
		Id:           converter.Int(id),
		State:        &state,
		Description:  converter.String("desc " + name),
		TargetUrl:    converter.String("https://ci.test/" + name),
		Context:      &git.GitStatusContext{Name: converter.String(name), Genre: converter.String(genre)},
		CreatedBy:    &webapi.IdentityRef{DisplayName: converter.String("Poster")},
		CreationDate: gitCommitTestAPITime("2026-01-02T03:04:05Z"),
		UpdatedDate:  gitCommitTestAPITime("2026-01-02T04:04:05Z"),
	}
}

func gitCommitTestCommitResponse() *git.GitCommit {
	counts := git.ChangeCountDictionary{"Add": 2, "Edit": 1}
	pushID := 77
	return &git.GitCommit{
		CommitId:         converter.String(gitCommitTestCommit),
		TreeId:           converter.String("tree123"),
		Comment:          converter.String("add things"),
		CommentTruncated: converter.Bool(false),
		Author:           &git.GitUserDate{Name: converter.String("Ann"), Email: converter.String("ann@example.test"), Date: gitCommitTestAPITime("2026-01-02T03:04:05Z")},
		Committer:        &git.GitUserDate{Name: converter.String("Bob"), Email: converter.String("bob@example.test"), Date: gitCommitTestAPITime("2026-01-02T03:05:05Z")},
		Parents:          &[]string{"parent1", "parent2"},
		ChangeCounts:     &counts,
		Push:             &git.GitPushRef{PushId: &pushID, Date: gitCommitTestAPITime("2026-01-02T03:06:05Z"), PushedBy: &webapi.IdentityRef{DisplayName: converter.String("Pusher")}},
		WorkItems:        &[]webapi.ResourceRef{{Id: converter.String("42"), Url: converter.String("https://wit.test/42")}},
		RemoteUrl:        converter.String("https://web.test/commit"),
		Url:              converter.String("https://api.test/commit"),
	}
}

func TestGitCommitDataSource_schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewGitCommitDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.Schema.Attributes["repository_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["commit_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["project_id"].IsOptional())
	for _, n := range []string{"author", "committer", "comment", "comment_truncated", "tree_id", "parents", "change_counts", "push", "work_items", "statuses", "remote_url", "url", "id"} {
		assert.True(t, resp.Schema.Attributes[n].IsComputed(), n)
	}
}

func TestGitCommitDataSource_readFlattensCommitAndStatuses(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetCommitArgs) (*git.GitCommit, error) {
		assert.Equal(t, gitCommitTestCommit, *a.CommitId)
		assert.Equal(t, gitCommitTestRepo, *a.RepositoryId)
		assert.Equal(t, "proj", *a.Project)
		require.NotNil(t, a.ChangeCount, "the change count is what makes the service return the per-type counts")
		return gitCommitTestCommitResponse(), nil
	})
	first := []git.GitStatus{gitCommitTestStatus(1, "build", "ci", git.GitStatusStateValues.Succeeded)}
	gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetStatusesArgs) (*[]git.GitStatus, error) {
		if *a.Skip == 0 {
			return &first, nil
		}
		return &[]git.GitStatus{}, nil
	}).Times(2)

	resp := gitCommitTestRead(t, NewGitCommitDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit, "project_id": "proj",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitCommitDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitCommitTestRepo+"/"+gitCommitTestCommit, got.ID.ValueString())
	assert.Equal(t, "add things", got.Comment.ValueString())
	assert.Equal(t, "tree123", got.TreeID.ValueString())
	assert.False(t, got.CommentTruncated.ValueBool())
	assert.Equal(t, "https://web.test/commit", got.RemoteURL.ValueString())

	var author gitCommitUserModel
	require.False(t, got.Author.As(context.Background(), &author, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Ann", author.Name.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", author.Date.ValueString())
	var committer gitCommitUserModel
	require.False(t, got.Committer.As(context.Background(), &committer, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "bob@example.test", committer.Email.ValueString())

	var parents []string
	require.False(t, got.Parents.ElementsAs(context.Background(), &parents, false).HasError())
	assert.Equal(t, []string{"parent1", "parent2"}, parents)

	var counts map[string]int64
	require.False(t, got.ChangeCounts.ElementsAs(context.Background(), &counts, false).HasError())
	assert.Equal(t, map[string]int64{"Add": 2, "Edit": 1}, counts)

	var push gitCommitPushModel
	require.False(t, got.Push.As(context.Background(), &push, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, int64(77), push.PushID.ValueInt64())
	assert.Equal(t, "Pusher", push.PushedBy.ValueString())

	var workItems []gitCommitWorkItemModel
	require.False(t, got.WorkItems.ElementsAs(context.Background(), &workItems, false).HasError())
	require.Len(t, workItems, 1)
	assert.Equal(t, "42", workItems[0].ID.ValueString())

	var statuses []gitCommitStatusModel
	require.False(t, got.Statuses.ElementsAs(context.Background(), &statuses, false).HasError())
	require.Len(t, statuses, 1)
	assert.Equal(t, "build", statuses[0].ContextName.ValueString())
	assert.Equal(t, "ci", statuses[0].ContextGenre.ValueString())
	assert.Equal(t, "succeeded", statuses[0].State.ValueString())
	assert.Equal(t, "Poster", statuses[0].CreatedBy.ValueString())
	assert.Equal(t, int64(1), statuses[0].ID.ValueInt64())
}

func TestGitCommitDataSource_readCommitWithoutOptionalParts(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetCommitArgs) (*git.GitCommit, error) {
		assert.Nil(t, a.Project, "no project in the config means none in the request")
		return &git.GitCommit{CommitId: converter.String(gitCommitTestCommit)}, nil
	})
	gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).Return(&[]git.GitStatus{}, nil)

	resp := gitCommitTestRead(t, NewGitCommitDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitCommitDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.CommentTruncated.IsNull(), "an absent flag reads as false, not as unknown")
	assert.False(t, got.CommentTruncated.ValueBool())
	assert.True(t, got.Author.IsNull())
	assert.True(t, got.Push.IsNull())
	assert.Equal(t, 0, len(got.Parents.Elements()))
	assert.Equal(t, 0, len(got.Statuses.Elements()))
	assert.Equal(t, 0, len(got.ChangeCounts.Elements()))
}

func TestGitCommitDataSource_readErrors(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	cases := map[string]struct {
		commitErr   error
		statusErr   error
		wantSummary string
	}{
		"commit not found":     {commitErr: notFound, wantSummary: "Commit not found"},
		"commit failure":       {commitErr: errors.New("boom"), wantSummary: "Error reading commit"},
		"statuses unreachable": {statusErr: errors.New("statuses boom"), wantSummary: "Error reading commit statuses"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			if tc.commitErr != nil {
				gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(nil, tc.commitErr)
			} else {
				gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(&git.GitCommit{}, nil)
				gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).Return(nil, tc.statusErr)
			}
			resp := gitCommitTestRead(t, NewGitCommitDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
				"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.wantSummary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

func TestGitCommitDataSource_configureRejectsWrongProviderData(t *testing.T) {
	var resp datasource.ConfigureResponse
	NewGitCommitDataSource().(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "nope"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestGitCommitDataSource_readWithoutClientFails(t *testing.T) {
	var diags diag.Diagnostics
	resp := &datasource.ReadResponse{Diagnostics: diags}
	NewGitCommitDataSource().Read(context.Background(), datasource.ReadRequest{}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestGitCommitIDValidators_rejectEmpty(t *testing.T) {
	for value, wantErr := range map[string]bool{"": true, gitCommitTestCommit: false} {
		var resp validator.StringResponse
		for _, v := range gitCommitIDValidators() {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		}
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "commit id %q", value)
	}
}
