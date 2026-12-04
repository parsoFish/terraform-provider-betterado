//go:build all || git

package git

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gittemplates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// gitListingRead runs Read of a data source against the given client and returns the
// response; on success the resulting state is decoded into out.
func gitListingRead(t *testing.T, ds datasource.DataSource, c *client.AggregatedClient, cfg, out any) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	s := schemaResp.Schema

	if c != nil {
		var confResp datasource.ConfigureResponse
		ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: c}, &confResp)
		require.False(t, confResp.Diagnostics.HasError(), "%v", confResp.Diagnostics)
	}

	empty := tftypes.NewValue(s.Type().TerraformType(ctx), nil)
	cfgState := tfsdk.State{Schema: s, Raw: empty}
	require.False(t, cfgState.Set(ctx, cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: empty}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, out).HasError())
	}
	return resp
}

func gitListingNotFoundErr() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func gitListingValidateSchemas(t *testing.T) {
	t.Helper()
	for name, ds := range map[string]datasource.DataSource{
		"forks":     NewGitRepositoryForksDataSource(),
		"items":     NewGitRepositoryItemsDataSource(),
		"refs":      NewGitRepositoryRefsDataSource(),
		"tree":      NewGitRepositoryTreeDataSource(),
		"templates": NewGitTemplatesDataSource(),
	} {
		var resp datasource.SchemaResponse
		ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%s: %v", name, resp.Diagnostics)
		assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError(), name)
	}
}

func TestGitListingDataSources_schemasAreValid(t *testing.T) {
	gitListingValidateSchemas(t)
}

func TestGitListingDataSources_unconfiguredReadFails(t *testing.T) {
	var out gitRepositoryTreeDataModel
	resp := gitListingRead(t, NewGitRepositoryTreeDataSource(), nil, gitTreeConfig("r", "", false), &out)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestGitListingConfigure_rejectsForeignProviderData(t *testing.T) {
	var resp datasource.ConfigureResponse
	NewGitTemplatesDataSource().(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "nope"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// ── forks ─────────────────────────────────────────────────────────────────────

func gitForksConfig(repo, project, collection string) gitRepositoryForksDataModel {
	cfg := gitRepositoryForksDataModel{
		ID: types.StringNull(), RepositoryID: types.StringValue(repo), ProjectID: types.StringNull(),
		CollectionID: types.StringNull(), Forks: types.ListNull(types.ObjectType{AttrTypes: gitRepositoryForkAttrTypes}),
	}
	if project != "" {
		cfg.ProjectID = types.StringValue(project)
	}
	if collection != "" {
		cfg.CollectionID = types.StringValue(collection)
	}
	return cfg
}

func TestGitRepositoryForks_readsForksOfTheConfiguredCollection(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	collection := uuid.New()
	forkID, projectID := uuid.New(), uuid.New()
	gitMock.EXPECT().GetForks(gomock.Any(), git.GetForksArgs{
		RepositoryNameOrId: converter.String("parent"),
		CollectionId:       &collection,
		Project:            converter.String("proj"),
	}).Return(&[]git.GitRepositoryRef{{
		Id: &forkID, Name: converter.String("fork"), IsFork: converter.Bool(true),
		RemoteUrl: converter.String("https://remote"), SshUrl: converter.String("ssh://remote"), Url: converter.String("https://api"),
		Project:    &core.TeamProjectReference{Id: &projectID, Name: converter.String("proj")},
		Collection: &core.TeamProjectCollectionReference{Id: &collection},
	}}, nil)

	var out gitRepositoryForksDataModel
	resp := gitListingRead(t, NewGitRepositoryForksDataSource(), &client.AggregatedClient{GitReposClient: gitMock},
		gitForksConfig("parent", "proj", collection.String()), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "parent", out.ID.ValueString())
	assert.Equal(t, collection.String(), out.CollectionID.ValueString())
	elems := out.Forks.Elements()
	require.Len(t, elems, 1)
	fork := elems[0].(types.Object).Attributes()
	assert.Equal(t, forkID.String(), fork["id"].(types.String).ValueString())
	assert.Equal(t, "fork", fork["name"].(types.String).ValueString())
	assert.Equal(t, projectID.String(), fork["project_id"].(types.String).ValueString())
	assert.Equal(t, collection.String(), fork["collection_id"].(types.String).ValueString())
	assert.True(t, fork["is_fork"].(types.Bool).ValueBool())
}

func TestGitRepositoryForks_defaultsToTheOrganisationsOnlyCollection(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	coreMock := azdosdkmocks.NewMockCoreClient(ctrl)
	collection := uuid.New()
	coreMock.EXPECT().GetProjectCollections(gomock.Any(), gomock.Any()).
		Return(&[]core.TeamProjectCollectionReference{{Id: &collection}}, nil)
	gitMock.EXPECT().GetForks(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetForksArgs) (*[]git.GitRepositoryRef, error) {
			assert.Equal(t, collection, *args.CollectionId)
			assert.Nil(t, args.Project)
			return &[]git.GitRepositoryRef{}, nil
		},
	)

	var out gitRepositoryForksDataModel
	resp := gitListingRead(t, NewGitRepositoryForksDataSource(), &client.AggregatedClient{GitReposClient: gitMock, CoreClient: coreMock},
		gitForksConfig("parent", "", ""), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, collection.String(), out.CollectionID.ValueString())
	assert.Empty(t, out.Forks.Elements())
	assert.False(t, out.Forks.IsNull(), "no forks is an empty list, not null")
}

func TestGitRepositoryForks_collectionLookupFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		collections *[]core.TeamProjectCollectionReference
		err         error
	}{
		"lookup error": {err: errors.New("boom")},
		"none":         {collections: &[]core.TeamProjectCollectionReference{}},
		"two":          {collections: &[]core.TeamProjectCollectionReference{{Id: converter.ToPtr(uuid.New())}, {Id: converter.ToPtr(uuid.New())}}},
		"no id":        {collections: &[]core.TeamProjectCollectionReference{{}}},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			coreMock := azdosdkmocks.NewMockCoreClient(ctrl)
			coreMock.EXPECT().GetProjectCollections(gomock.Any(), gomock.Any()).Return(tc.collections, tc.err)
			var out gitRepositoryForksDataModel
			resp := gitListingRead(t, NewGitRepositoryForksDataSource(),
				&client.AggregatedClient{GitReposClient: azdosdkmocks.NewMockGitClient(ctrl), CoreClient: coreMock},
				gitForksConfig("parent", "", ""), &out)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestGitRepositoryForks_errorsAreReported(t *testing.T) {
	for name, apiErr := range map[string]error{"not found": gitListingNotFoundErr(), "server": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			gitMock.EXPECT().GetForks(gomock.Any(), gomock.Any()).Return(nil, apiErr)
			var out gitRepositoryForksDataModel
			resp := gitListingRead(t, NewGitRepositoryForksDataSource(), &client.AggregatedClient{GitReposClient: gitMock},
				gitForksConfig("parent", "", uuid.NewString()), &out)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

// ── items ─────────────────────────────────────────────────────────────────────

func gitItemsConfig(mutate func(*gitRepositoryItemsDataModel)) gitRepositoryItemsDataModel {
	cfg := gitRepositoryItemsDataModel{
		ID: types.StringNull(), RepositoryID: types.StringValue("repo"), ProjectID: types.StringNull(),
		ScopePath: types.StringNull(), Paths: types.SetNull(types.StringType), RecursionLevel: types.StringNull(),
		VersionType: types.StringNull(), Version: types.StringNull(),
		Items: types.ListNull(types.ObjectType{AttrTypes: gitRepositoryItemAttrTypes}),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	return cfg
}

func gitItemFixture(path string, folder bool) git.GitItem {
	kind := git.GitObjectTypeValues.Blob
	if folder {
		kind = git.GitObjectTypeValues.Tree
	}
	return git.GitItem{
		Path: converter.String(path), IsFolder: converter.Bool(folder), GitObjectType: &kind,
		ObjectId: converter.String("aaaa" + path), CommitId: converter.String("cccc"), Url: converter.String("https://api" + path),
	}
}

func TestGitRepositoryItems_listsTheRootOneLevelByDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetItems(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetItemsArgs) (*[]git.GitItem, error) {
			assert.Equal(t, "repo", *args.RepositoryId)
			assert.Equal(t, "/", *args.ScopePath)
			assert.Equal(t, git.VersionControlRecursionTypeValues.OneLevel, *args.RecursionLevel)
			assert.Nil(t, args.VersionDescriptor)
			assert.Nil(t, args.Project)
			return &[]git.GitItem{gitItemFixture("/", true), gitItemFixture("/a.txt", false)}, nil
		},
	)

	var out gitRepositoryItemsDataModel
	resp := gitListingRead(t, NewGitRepositoryItemsDataSource(), &client.AggregatedClient{GitReposClient: gitMock}, gitItemsConfig(nil), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "oneLevel", out.RecursionLevel.ValueString(), "the effective default is stored")
	assert.True(t, out.ScopePath.IsNull(), "an unset scope stays unset")
	items := out.Items.Elements()
	require.Len(t, items, 2)
	folder := items[0].(types.Object).Attributes()
	assert.True(t, folder["is_folder"].(types.Bool).ValueBool())
	assert.Equal(t, "tree", folder["git_object_type"].(types.String).ValueString())
	file := items[1].(types.Object).Attributes()
	assert.Equal(t, "/a.txt", file["path"].(types.String).ValueString())
	assert.Equal(t, "aaaa/a.txt", file["object_id"].(types.String).ValueString())
	assert.Equal(t, "cccc", file["commit_id"].(types.String).ValueString())
	assert.False(t, file["is_symlink"].(types.Bool).ValueBool())
}

func TestGitRepositoryItems_passesScopeLevelAndVersion(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetItems(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetItemsArgs) (*[]git.GitItem, error) {
			assert.Equal(t, "/src", *args.ScopePath)
			assert.Equal(t, git.VersionControlRecursionTypeValues.Full, *args.RecursionLevel)
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, git.GitVersionTypeValues.Branch, *args.VersionDescriptor.VersionType)
			assert.Equal(t, "dev", *args.VersionDescriptor.Version, "refs/heads/ is stripped from a branch")
			return &[]git.GitItem{}, nil
		},
	)

	var out gitRepositoryItemsDataModel
	resp := gitListingRead(t, NewGitRepositoryItemsDataSource(), &client.AggregatedClient{GitReposClient: gitMock},
		gitItemsConfig(func(c *gitRepositoryItemsDataModel) {
			c.ScopePath = types.StringValue("/src")
			c.ProjectID = types.StringValue("proj")
			c.RecursionLevel = types.StringValue("full")
			c.VersionType = types.StringValue("branch")
			c.Version = types.StringValue("refs/heads/dev")
		}), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, out.Items.Elements())
	assert.Contains(t, out.ID.ValueString(), "/src")
}

func TestGitRepositoryItems_pathsUseOneBatchRequest(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetItemsBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetItemsBatchArgs) (*[][]git.GitItem, error) {
			descriptors := *args.RequestData.ItemDescriptors
			require.Len(t, descriptors, 2)
			assert.Equal(t, "/a.txt", *descriptors[0].Path, "paths are sent in sorted order")
			assert.Equal(t, "/b.txt", *descriptors[1].Path)
			assert.Equal(t, git.VersionControlRecursionTypeValues.None, *descriptors[0].RecursionLevel)
			assert.Equal(t, git.GitVersionTypeValues.Tag, *descriptors[1].VersionType)
			assert.Equal(t, "v1", *descriptors[1].Version)
			return &[][]git.GitItem{{gitItemFixture("/a.txt", false)}, {gitItemFixture("/b.txt", false)}}, nil
		},
	)

	var out gitRepositoryItemsDataModel
	resp := gitListingRead(t, NewGitRepositoryItemsDataSource(), &client.AggregatedClient{GitReposClient: gitMock},
		gitItemsConfig(func(c *gitRepositoryItemsDataModel) {
			c.Paths = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("/b.txt"), types.StringValue("/a.txt")})
			c.RecursionLevel = types.StringValue("none")
			c.VersionType = types.StringValue("tag")
			c.Version = types.StringValue("v1")
		}), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, out.Items.Elements(), 2, "the groups of the batch response are flattened")
}

func TestGitRepositoryItems_errorsAreReported(t *testing.T) {
	for name, apiErr := range map[string]error{"not found": gitListingNotFoundErr(), "server": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			gitMock.EXPECT().GetItems(gomock.Any(), gomock.Any()).Return(nil, apiErr)
			var out gitRepositoryItemsDataModel
			resp := gitListingRead(t, NewGitRepositoryItemsDataSource(), &client.AggregatedClient{GitReposClient: gitMock}, gitItemsConfig(nil), &out)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetItemsBatch(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	var out gitRepositoryItemsDataModel
	resp := gitListingRead(t, NewGitRepositoryItemsDataSource(), &client.AggregatedClient{GitReposClient: gitMock},
		gitItemsConfig(func(c *gitRepositoryItemsDataModel) {
			c.Paths = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("/a")})
		}), &out)
	assert.True(t, resp.Diagnostics.HasError(), "a failed batch is reported")
}

func TestGitRepositoryItems_declaresItsConflictsAndFormats(t *testing.T) {
	ds := NewGitRepositoryItemsDataSource().(datasource.DataSourceWithConfigValidators)
	assert.Len(t, ds.ConfigValidators(context.Background()), 1)

	var resp datasource.SchemaResponse
	NewGitRepositoryItemsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	assert.True(t, gitItemsAbsolutePath.MatchString("/a"))
	assert.False(t, gitItemsAbsolutePath.MatchString("a"))
	assert.Equal(t, []string{"none", "oneLevel", "oneLevelPlusNestedEmptyFolders", "full"}, gitItemsRecursionLevels,
		"the accepted levels are exactly the service's")
}

// ── refs ──────────────────────────────────────────────────────────────────────

func gitRefsConfig(mutate func(*gitRepositoryRefsDataModel)) gitRepositoryRefsDataModel {
	cfg := gitRepositoryRefsDataModel{
		ID: types.StringNull(), RepositoryID: types.StringValue("repo"), ProjectID: types.StringNull(),
		Filter: types.StringNull(), FilterContains: types.StringNull(), Top: types.Int64Null(),
		PeelTags: types.BoolNull(), IncludeStatuses: types.BoolNull(), LatestStatusesOnly: types.BoolNull(),
		IncludeMyBranches: types.BoolNull(), Refs: types.ListNull(types.ObjectType{AttrTypes: gitRefAttrTypes}),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	return cfg
}

func TestGitRepositoryRefs_followsContinuationTokens(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gomock.InOrder(
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.GetRefsArgs) (*git.GetRefsResponseValue, error) {
				assert.Nil(t, args.ContinuationToken)
				assert.Nil(t, args.Top)
				return &git.GetRefsResponseValue{Value: []git.GitRef{{Name: converter.String("refs/heads/a")}}, ContinuationToken: "next"}, nil
			},
		),
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.GetRefsArgs) (*git.GetRefsResponseValue, error) {
				assert.Equal(t, "next", *args.ContinuationToken)
				return &git.GetRefsResponseValue{Value: []git.GitRef{{Name: converter.String("refs/heads/b")}}}, nil
			},
		),
	)
	var out gitRepositoryRefsDataModel
	resp := gitListingRead(t, NewGitRepositoryRefsDataSource(), &client.AggregatedClient{GitReposClient: gitMock}, gitRefsConfig(nil), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, out.Refs.Elements(), 2)
}

func TestGitRepositoryRefs_topIsASingleRequestAndFlagsAreForwarded(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetRefsArgs) (*git.GetRefsResponseValue, error) {
			assert.Equal(t, 5, *args.Top)
			assert.Equal(t, "tags/", *args.Filter)
			assert.Equal(t, "rel", *args.FilterContains)
			assert.True(t, *args.PeelTags)
			assert.True(t, *args.IncludeStatuses)
			assert.False(t, *args.LatestStatusesOnly)
			assert.Nil(t, args.IncludeMyBranches)
			assert.Equal(t, "proj", *args.Project)
			return &git.GetRefsResponseValue{Value: []git.GitRef{{Name: converter.String("refs/tags/v1")}}, ContinuationToken: "more"}, nil
		},
	)
	var out gitRepositoryRefsDataModel
	resp := gitListingRead(t, NewGitRepositoryRefsDataSource(), &client.AggregatedClient{GitReposClient: gitMock},
		gitRefsConfig(func(c *gitRepositoryRefsDataModel) {
			c.Top = types.Int64Value(5)
			c.Filter = types.StringValue("tags/")
			c.FilterContains = types.StringValue("rel")
			c.PeelTags = types.BoolValue(true)
			c.IncludeStatuses = types.BoolValue(true)
			c.LatestStatusesOnly = types.BoolValue(false)
			c.ProjectID = types.StringValue("proj")
		}), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, out.Refs.Elements(), 1, "top stops after one page even when a token is returned")
}

func TestGitRepositoryRefs_flattensRefsAndStatuses(t *testing.T) {
	state := git.GitStatusStateValues.Succeeded
	statusID := 7
	ref := git.GitRef{
		Name: converter.String("refs/tags/v1"), ObjectId: converter.String("1111"), PeeledObjectId: converter.String("2222"),
		IsLocked: converter.Bool(true), Url: converter.String("https://api/ref"),
		Creator:    &webapi.IdentityRef{Id: converter.String("cid"), DisplayName: converter.String("Creator")},
		IsLockedBy: &webapi.IdentityRef{DisplayName: converter.String("Locker")},
		Statuses: &[]git.GitStatus{{
			State: &state, Description: converter.String("ok"), Id: &statusID, TargetUrl: converter.String("https://t"),
			Context:   &git.GitStatusContext{Name: converter.String("ci"), Genre: converter.String("build")},
			CreatedBy: &webapi.IdentityRef{Id: converter.String("sid"), DisplayName: converter.String("Bot")},
		}},
	}
	list, diags := flattenGitRepositoryRefs([]git.GitRef{ref, {Name: converter.String("refs/heads/bare")}})
	require.False(t, diags.HasError())
	elems := list.Elements()
	require.Len(t, elems, 2)

	full := elems[0].(types.Object).Attributes()
	assert.Equal(t, "2222", full["peeled_object_id"].(types.String).ValueString())
	assert.True(t, full["is_locked"].(types.Bool).ValueBool())
	assert.Equal(t, "Locker", full["locked_by_display_name"].(types.String).ValueString())
	assert.Equal(t, "cid", full["creator_id"].(types.String).ValueString())
	statuses := full["statuses"].(types.List).Elements()
	require.Len(t, statuses, 1)
	st := statuses[0].(types.Object).Attributes()
	assert.Equal(t, "succeeded", st["state"].(types.String).ValueString())
	assert.Equal(t, "ci", st["context_name"].(types.String).ValueString())
	assert.Equal(t, int64(7), st["status_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "Bot", st["created_by_display_name"].(types.String).ValueString())

	bare := elems[1].(types.Object).Attributes()
	assert.Equal(t, "", bare["peeled_object_id"].(types.String).ValueString())
	assert.Empty(t, bare["statuses"].(types.List).Elements())
}

func TestGitRepositoryRefs_errorsAreReported(t *testing.T) {
	for name, apiErr := range map[string]error{"not found": gitListingNotFoundErr(), "server": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(nil, apiErr)
			var out gitRepositoryRefsDataModel
			resp := gitListingRead(t, NewGitRepositoryRefsDataSource(), &client.AggregatedClient{GitReposClient: gitMock}, gitRefsConfig(nil), &out)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestGitRepositoryRefsFetch_stopsOnARepeatedToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(&git.GetRefsResponseValue{ContinuationToken: "same"}, nil).Times(2)
	_, err := gitRepositoryRefsFetch(context.Background(), gitMock, git.GetRefsArgs{RepositoryId: converter.String("repo")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "twice")
}

func TestGitRepositoryRefsFetch_honoursACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	_, err := gitRepositoryRefsFetch(ctx, gitMock, git.GetRefsArgs{RepositoryId: converter.String("repo")})
	assert.ErrorIs(t, err, context.Canceled)
}

// ── tree ──────────────────────────────────────────────────────────────────────

const gitTreeTestSHA = "0123456789abcdef0123456789abcdef01234567"

func gitTreeConfig(repo, project string, recursive bool) gitRepositoryTreeDataModel {
	cfg := gitRepositoryTreeDataModel{
		ID: types.StringNull(), RepositoryID: types.StringValue(repo), ProjectID: types.StringNull(),
		ObjectID: types.StringValue(gitTreeTestSHA), Recursive: types.BoolNull(), Size: types.Int64Null(),
		URL: types.StringNull(), TreeEntries: types.ListNull(types.ObjectType{AttrTypes: gitRepositoryTreeEntryAttrTypes}),
	}
	if project != "" {
		cfg.ProjectID = types.StringValue(project)
	}
	if recursive {
		cfg.Recursive = types.BoolValue(true)
	}
	return cfg
}

func TestGitRepositoryTree_readsEntries(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	blob, tree := git.GitObjectTypeValues.Blob, git.GitObjectTypeValues.Tree
	gitMock.EXPECT().GetTree(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetTreeArgs) (*git.GitTreeRef, error) {
			assert.Equal(t, gitTreeTestSHA, *args.Sha1)
			assert.Equal(t, "repo", *args.RepositoryId)
			assert.True(t, *args.Recursive)
			assert.Equal(t, "proj", *args.Project)
			return &git.GitTreeRef{
				ObjectId: converter.String(gitTreeTestSHA), Size: converter.UInt64(42), Url: converter.String("https://api/tree"),
				TreeEntries: &[]git.GitTreeEntryRef{
					{RelativePath: converter.String("a.txt"), GitObjectType: &blob, Mode: converter.String("100644"), ObjectId: converter.String("b1"), Size: converter.UInt64(7)},
					{RelativePath: converter.String("sub"), GitObjectType: &tree, Mode: converter.String("40000"), ObjectId: converter.String("t1")},
				},
			}, nil
		},
	)

	var out gitRepositoryTreeDataModel
	resp := gitListingRead(t, NewGitRepositoryTreeDataSource(), &client.AggregatedClient{GitReposClient: gitMock}, gitTreeConfig("repo", "proj", true), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "repo:"+gitTreeTestSHA, out.ID.ValueString())
	assert.Equal(t, int64(42), out.Size.ValueInt64())
	assert.Equal(t, "https://api/tree", out.URL.ValueString())
	entries := out.TreeEntries.Elements()
	require.Len(t, entries, 2)
	file := entries[0].(types.Object).Attributes()
	assert.Equal(t, "a.txt", file["relative_path"].(types.String).ValueString())
	assert.Equal(t, "blob", file["git_object_type"].(types.String).ValueString())
	assert.Equal(t, int64(7), file["size"].(types.Int64).ValueInt64())
	assert.Equal(t, "40000", entries[1].(types.Object).Attributes()["mode"].(types.String).ValueString())
}

func TestGitRepositoryTree_errorsAreReported(t *testing.T) {
	for name, apiErr := range map[string]error{"not found": gitListingNotFoundErr(), "server": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			gitMock.EXPECT().GetTree(gomock.Any(), gomock.Any()).Return(nil, apiErr)
			var out gitRepositoryTreeDataModel
			resp := gitListingRead(t, NewGitRepositoryTreeDataSource(), &client.AggregatedClient{GitReposClient: gitMock}, gitTreeConfig("repo", "", false), &out)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestGitTreeSizeAndObjectIDFormat(t *testing.T) {
	assert.Equal(t, int64(0), gitTreeSize(nil))
	huge := uint64(1) << 63
	assert.Equal(t, int64(9223372036854775807), gitTreeSize(&huge), "a size above int64 saturates instead of wrapping negative")
	assert.True(t, gitTreeObjectIDPattern.MatchString(gitTreeTestSHA))
	assert.False(t, gitTreeObjectIDPattern.MatchString("main"))
	assert.False(t, gitTreeObjectIDPattern.MatchString(gitTreeTestSHA+"0"))
}

// ── templates ─────────────────────────────────────────────────────────────────

type gitTemplatesFake struct {
	templates []git.GitTemplate
	err       error
	project   string
}

func (f *gitTemplatesFake) GetTemplates(_ context.Context, args gittemplates.GetTemplatesArgs) (*[]git.GitTemplate, error) {
	f.project = *args.Project
	return &f.templates, f.err
}

func gitTemplatesConfig(project, kind string) gitTemplatesDataModel {
	cfg := gitTemplatesDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(project), Type: types.StringNull(),
		Templates: types.ListNull(types.ObjectType{AttrTypes: gitTemplateAttrTypes}),
	}
	if kind != "" {
		cfg.Type = types.StringValue(kind)
	}
	return cfg
}

func gitTemplatesCatalogue() []git.GitTemplate {
	return []git.GitTemplate{
		{Name: converter.String("Go.gitignore"), Type: converter.String("gitignore")},
		{Name: converter.String("README.md"), Type: converter.String("readme")},
	}
}

func TestGitTemplates_listsTheWholeCatalogue(t *testing.T) {
	fake := &gitTemplatesFake{templates: gitTemplatesCatalogue()}
	var out gitTemplatesDataModel
	resp := gitListingRead(t, NewGitTemplatesDataSource(), &client.AggregatedClient{GitTemplatesClient: fake}, gitTemplatesConfig("proj", ""), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj", fake.project)
	assert.Equal(t, "proj", out.ID.ValueString())
	require.Len(t, out.Templates.Elements(), 2)
	assert.Equal(t, "Go.gitignore", out.Templates.Elements()[0].(types.Object).Attributes()["name"].(types.String).ValueString())
}

func TestGitTemplates_filtersByTypeIgnoringCase(t *testing.T) {
	fake := &gitTemplatesFake{templates: gitTemplatesCatalogue()}
	var out gitTemplatesDataModel
	resp := gitListingRead(t, NewGitTemplatesDataSource(), &client.AggregatedClient{GitTemplatesClient: fake}, gitTemplatesConfig("proj", "README"), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, out.Templates.Elements(), 1)
	assert.Equal(t, "readme", out.Templates.Elements()[0].(types.Object).Attributes()["type"].(types.String).ValueString())
	assert.Equal(t, "proj/readme", out.ID.ValueString())
}

func TestGitTemplates_noMatchIsAnEmptyList(t *testing.T) {
	fake := &gitTemplatesFake{templates: gitTemplatesCatalogue()}
	var out gitTemplatesDataModel
	resp := gitListingRead(t, NewGitTemplatesDataSource(), &client.AggregatedClient{GitTemplatesClient: fake}, gitTemplatesConfig("proj", "nothing"), &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.Templates.IsNull())
	assert.Empty(t, out.Templates.Elements())
}

func TestGitTemplates_errorIsReported(t *testing.T) {
	fake := &gitTemplatesFake{err: errors.New("boom")}
	var out gitTemplatesDataModel
	resp := gitListingRead(t, NewGitTemplatesDataSource(), &client.AggregatedClient{GitTemplatesClient: fake}, gitTemplatesConfig("proj", ""), &out)
	assert.True(t, resp.Diagnostics.HasError())
}
