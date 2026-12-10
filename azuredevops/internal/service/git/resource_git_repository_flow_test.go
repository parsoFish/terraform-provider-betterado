//go:build all || git

package git

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// apiRepo builds a repository as the service returns it; withParent adds a fork parent.
func apiRepo(name string, withParent bool) *git.GitRepository {
	repo := &git.GitRepository{
		Id:              &testRepoUUID,
		Name:            converter.String(name),
		DefaultBranch:   converter.String("refs/heads/main"),
		IsFork:          converter.Bool(withParent),
		IsInMaintenance: converter.Bool(true),
		RemoteUrl:       converter.String("https://example.test/_git/" + name),
		SshUrl:          converter.String("git@example.test:" + name),
		Url:             converter.String("https://example.test/_apis/git/repositories/" + testRepoUUID.String()),
		WebUrl:          converter.String("https://example.test/web/" + name),
		ValidRemoteUrls: &[]string{"https://example.test/_git/" + name, "https://other.test/_git/" + name},
		Project: &core.TeamProjectReference{
			Id:   &testProjectUUID,
			Name: converter.String("the-project"),
		},
	}
	if withParent {
		repo.ParentRepository = &git.GitRepositoryRef{
			Id:        &testParentUUID,
			Name:      converter.String("parent"),
			IsFork:    converter.Bool(false),
			RemoteUrl: converter.String("https://example.test/_git/parent"),
			SshUrl:    converter.String("git@example.test:parent"),
			Url:       converter.String("https://example.test/_apis/git/repositories/" + testParentUUID.String()),
			Project:   &core.TeamProjectReference{Id: &testProjectUUID, Name: converter.String("the-project")},
		}
	}
	return repo
}

// parentAPIRepo is the fork parent as a repository of its own.
func parentAPIRepo() *git.GitRepository {
	repo := apiRepo("parent", false)
	repo.Id = &testParentUUID
	return repo
}

func newRepoResource(t *testing.T) (*gitRepositoryResource, *azdosdkmocks.MockGitClient, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	seMock := azdosdkmocks.NewMockServiceendpointClient(ctrl)
	r, ok := NewGitRepositoryResource().(*gitRepositoryResource)
	require.True(t, ok)
	r.client = &client.AggregatedClient{GitReposClient: gitMock, ServiceEndpointClient: seMock}
	return r, gitMock, seMock
}

func TestFlattenGitRepository_newComputedFields(t *testing.T) {
	m := flattenGitRepositoryFramework(apiRepo("r", true), nullRepoModel())

	assert.Equal(t, "the-project", m.ProjectName.ValueString())
	assert.True(t, m.IsInMaintenance.ValueBool())
	var urls []string
	require.False(t, m.ValidRemoteURLs.ElementsAs(context.Background(), &urls, false).HasError())
	assert.Equal(t, []string{"https://example.test/_git/r", "https://other.test/_git/r"}, urls)

	var parent struct {
		ID          string `tfsdk:"id"`
		Name        string `tfsdk:"name"`
		ProjectID   string `tfsdk:"project_id"`
		ProjectName string `tfsdk:"project_name"`
		RemoteURL   string `tfsdk:"remote_url"`
		SSHURL      string `tfsdk:"ssh_url"`
		URL         string `tfsdk:"url"`
		IsFork      bool   `tfsdk:"is_fork"`
	}
	require.False(t, m.ParentRepository.As(context.Background(), &parent, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, testParentUUID.String(), parent.ID)
	assert.Equal(t, "parent", parent.Name)
	assert.Equal(t, testProjectUUID.String(), parent.ProjectID)
	assert.Equal(t, "the-project", parent.ProjectName)
	assert.Equal(t, "https://example.test/_git/parent", parent.RemoteURL)
	assert.Equal(t, "git@example.test:parent", parent.SSHURL)
	assert.False(t, parent.IsFork)
	assert.Equal(t, testParentUUID.String(), m.ParentRepositoryID.ValueString())
}

// The service stores a parent only for a fork. For any other repository the value is what the
// configuration says (2.0.2 made every configuration carry one), so Read keeps it; an imported
// repository has none to keep.
func TestFlattenGitRepository_nonForkKeepsConfiguredParent(t *testing.T) {
	prev := nullRepoModel()
	prev.ParentRepositoryID = types.StringValue(testParentUUID.String())
	m := flattenGitRepositoryFramework(apiRepo("r", false), prev)
	assert.True(t, m.ParentRepository.IsNull(), "the service reports no parent object")
	assert.Equal(t, testParentUUID.String(), m.ParentRepositoryID.ValueString())

	imported := flattenGitRepositoryFramework(apiRepo("r", false), nullRepoModel())
	assert.True(t, imported.ParentRepositoryID.IsNull())
}

func TestFlattenGitRepository_parentIDKeepsConfiguredSpelling(t *testing.T) {
	prev := nullRepoModel()
	prev.ParentRepositoryID = types.StringValue("22222222-2222-2222-2222-222222222222")
	repo := apiRepo("r", true)
	m := flattenGitRepositoryFramework(repo, prev)
	assert.Equal(t, prev.ParentRepositoryID, m.ParentRepositoryID)

	// a different parent than stored is reported
	prev.ParentRepositoryID = types.StringValue(testRepoUUID.String())
	m = flattenGitRepositoryFramework(repo, prev)
	assert.Equal(t, testParentUUID.String(), m.ParentRepositoryID.ValueString())
}

func TestFlattenGitRepository_forkWithoutReportedParentKeepsStoredID(t *testing.T) {
	prev := nullRepoModel()
	prev.ParentRepositoryID = types.StringValue(testParentUUID.String())
	repo := apiRepo("r", false)
	repo.IsFork = converter.Bool(true)
	m := flattenGitRepositoryFramework(repo, prev)
	assert.Equal(t, prev.ParentRepositoryID, m.ParentRepositoryID)
}

func TestImportParameters(t *testing.T) {
	t.Run("git source carries the overwrite flag", func(t *testing.T) {
		r, _, _ := newRepoResource(t)
		p, err := r.importParameters(context.Background(), &repoInitializationMeta{
			sourceType: "Git", sourceURL: testSourceURL, sourceOverwrite: converter.Bool(true),
		}, testProjectUUID.String())
		require.NoError(t, err)
		require.NotNil(t, p.GitSource)
		assert.Equal(t, testSourceURL, *p.GitSource.Url)
		assert.True(t, *p.GitSource.Overwrite)
		assert.Nil(t, p.TfvcSource)
		assert.Nil(t, p.ServiceEndpointId)
	})

	t.Run("overwrite is not sent unless configured", func(t *testing.T) {
		r, _, _ := newRepoResource(t)
		p, err := r.importParameters(context.Background(), &repoInitializationMeta{sourceType: "Git", sourceURL: testSourceURL}, testProjectUUID.String())
		require.NoError(t, err)
		assert.Nil(t, p.GitSource.Overwrite)
	})

	t.Run("a supplied service connection is kept by default and honours the flag", func(t *testing.T) {
		r, _, _ := newRepoResource(t)
		meta := &repoInitializationMeta{sourceType: "Git", sourceURL: testSourceURL, serviceConnectionID: testEndpointID.String()}
		p, err := r.importParameters(context.Background(), meta, testProjectUUID.String())
		require.NoError(t, err)
		assert.Equal(t, testEndpointID, *p.ServiceEndpointId)
		assert.False(t, *p.DeleteServiceEndpointAfterImportIsDone)

		meta.deleteServiceEndpointAfterImport = converter.Bool(true)
		p, err = r.importParameters(context.Background(), meta, testProjectUUID.String())
		require.NoError(t, err)
		assert.True(t, *p.DeleteServiceEndpointAfterImportIsDone)
	})

	t.Run("a malformed service connection id is an error, not a panic", func(t *testing.T) {
		r, _, _ := newRepoResource(t)
		_, err := r.importParameters(context.Background(), &repoInitializationMeta{sourceType: "Git", sourceURL: testSourceURL, serviceConnectionID: "nope"}, testProjectUUID.String())
		require.Error(t, err)
	})

	t.Run("username and password create a connection that is deleted by default and honours the flag", func(t *testing.T) {
		for _, tt := range []struct {
			flag *bool
			want bool
		}{{nil, true}, {converter.Bool(false), false}} {
			r, _, seMock := newRepoResource(t)
			var created serviceendpoint.CreateServiceEndpointArgs
			seMock.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					created = args
					return &serviceendpoint.ServiceEndpoint{Id: &testEndpointID}, nil
				})
			p, err := r.importParameters(context.Background(), &repoInitializationMeta{
				sourceType: "Git", sourceURL: testSourceURL, userName: "u", password: "p", deleteServiceEndpointAfterImport: tt.flag,
			}, testProjectUUID.String())
			require.NoError(t, err)
			assert.Equal(t, testEndpointID, *p.ServiceEndpointId)
			assert.Equal(t, tt.want, *p.DeleteServiceEndpointAfterImportIsDone)
			assert.Equal(t, "p", (*created.Endpoint.Authorization.Parameters)["password"])
		}
	})

	t.Run("tfvc source carries path and history settings", func(t *testing.T) {
		r, _, _ := newRepoResource(t)
		p, err := r.importParameters(context.Background(), &repoInitializationMeta{
			sourceType: "Tfvc", tfvcPath: "$/Project/Folder", tfvcImportHistory: converter.Bool(true), tfvcImportHistoryDurationInDays: converter.Int(45),
		}, testProjectUUID.String())
		require.NoError(t, err)
		require.NotNil(t, p.TfvcSource)
		assert.Nil(t, p.GitSource)
		assert.Equal(t, "$/Project/Folder", *p.TfvcSource.Path)
		assert.True(t, *p.TfvcSource.ImportHistory)
		assert.Equal(t, 45, *p.TfvcSource.ImportHistoryDurationInDays)
	})
}

func TestInitializeRepository_tfvcImportRequest(t *testing.T) {
	r, gitMock, _ := newRepoResource(t)
	var got git.CreateImportRequestArgs
	gitMock.EXPECT().CreateImportRequest(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args git.CreateImportRequestArgs) (*git.GitImportRequest, error) {
			got = args
			return &git.GitImportRequest{}, nil
		})
	repo := apiRepo("r", false)
	err := r.initializeRepository(context.Background(), &repoInitializationMeta{
		initType: "Import", sourceType: "Tfvc", tfvcPath: "$/P", tfvcImportHistory: converter.Bool(false),
	}, repo, testProjectUUID.String())
	require.NoError(t, err)
	require.NotNil(t, got.ImportRequest.Parameters.TfvcSource)
	assert.Equal(t, "$/P", *got.ImportRequest.Parameters.TfvcSource.Path)
	assert.False(t, *got.ImportRequest.Parameters.TfvcSource.ImportHistory)
	assert.Equal(t, "r", *got.RepositoryId)
}

func TestExpandInitialization_carriesNewSettingsAndCleanDropsThem(t *testing.T) {
	block := mutated("Import", func(b *initializationModel) {
		b.SourceType, b.SourceURL = types.StringValue("Git"), types.StringValue(testSourceURL)
		b.SourceOverwrite = types.BoolValue(true)
		b.DeleteServiceEndpointAfterImport = types.BoolValue(false)
		b.TfvcImportHistoryDurationInDays = types.Int64Value(7)
	})
	meta, diags := expandInitialization(context.Background(), initList(t, block))
	require.False(t, diags.HasError())
	assert.True(t, *meta.sourceOverwrite)
	assert.False(t, *meta.deleteServiceEndpointAfterImport)
	assert.Equal(t, 7, *meta.tfvcImportHistoryDurationInDays)

	clean := mutated("Clean", func(b *initializationModel) { b.SourceOverwrite = types.BoolValue(true) })
	meta, diags = expandInitialization(context.Background(), initList(t, clean))
	require.False(t, diags.HasError())
	assert.Equal(t, &repoInitializationMeta{initType: "Clean"}, meta)
}

func TestImportState_bothIDForms(t *testing.T) {
	r, _, _ := newRepoResource(t)
	s := repoSchema(t)

	run := func(id string) gitRepositoryModel {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var m gitRepositoryModel
		require.False(t, resp.State.Get(context.Background(), &m).HasError())
		return m
	}

	byUUID := run(testRepoUUID.String())
	assert.Equal(t, testRepoUUID.String(), byUUID.ID.ValueString())
	assert.Equal(t, "", byUUID.ProjectID.ValueString(), "the project is learned from the service on the next read")
	assert.True(t, byUUID.ParentRepositoryID.IsNull())

	byName := run("the-project/" + testRepoUUID.String())
	assert.Equal(t, "the-project", byName.ProjectID.ValueString())
	assert.Equal(t, testRepoUUID.String(), byName.ID.ValueString())
}

func stateOf(t *testing.T, m gitRepositoryModel) tfsdk.State {
	t.Helper()
	s := repoSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func TestRead_refreshesTheParentOfAnImportedFork(t *testing.T) {
	r, gitMock, _ := newRepoResource(t)
	gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), git.GetRepositoryWithParentArgs{
		RepositoryId:  converter.String(testRepoUUID.String()),
		IncludeParent: converter.Bool(true),
		Project:       converter.String(""),
	}).Return(apiRepo("fork", true), nil)

	prev := nullRepoModel()
	prev.ID = types.StringValue(testRepoUUID.String())
	prev.ProjectID = types.StringValue("")
	prev.Name = types.StringUnknown()
	prev.Initialization = initList(t)
	prev.Disabled, prev.IsFork, prev.Size = types.BoolUnknown(), types.BoolUnknown(), types.Int64Unknown()
	prev.DefaultBranch = types.StringUnknown()
	prev.IsInMaintenance = types.BoolUnknown()
	prev.ValidRemoteURLs = types.ListUnknown(types.StringType)
	prev.ParentRepository = types.ObjectUnknown(parentRepositoryAttrTypes)
	prev.ProjectName, prev.RemoteURL, prev.SSHURL = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	prev.URL, prev.WebURL = types.StringUnknown(), types.StringUnknown()

	resp := &resource.ReadResponse{State: stateOf(t, prev)}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitRepositoryModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testParentUUID.String(), got.ParentRepositoryID.ValueString())
	assert.Equal(t, testProjectUUID.String(), got.ProjectID.ValueString())
	assert.False(t, got.ParentRepository.IsNull())
}

func TestRead_notFoundRemovesAndOtherErrorsAreReported(t *testing.T) {
	status := func(code int) error { return azuredevops.WrappedError{StatusCode: &code} }
	prev := nullRepoModel()
	prev.ID = types.StringValue(testRepoUUID.String())
	prev.ProjectID = types.StringValue(testProjectUUID.String())
	prev.Name = types.StringValue("r")
	prev.Initialization = initList(t)
	prev.Disabled = types.BoolValue(false)

	t.Run("404 then an empty hidden list removes the resource", func(t *testing.T) {
		r, gitMock, _ := newRepoResource(t)
		gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), gomock.Any()).Return(nil, status(http.StatusNotFound))
		gitMock.EXPECT().GetRepositories(gomock.Any(), gomock.Any()).Return(&[]git.GitRepository{}, nil)
		resp := &resource.ReadResponse{State: stateOf(t, prev)}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("another error is returned and the state is kept", func(t *testing.T) {
		r, gitMock, _ := newRepoResource(t)
		gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), gomock.Any()).Return(nil, status(http.StatusInternalServerError))
		resp := &resource.ReadResponse{State: stateOf(t, prev)}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestCreate_forkSendsSourceRefAndImportTakesThePasswordFromConfig(t *testing.T) {
	ctx := context.Background()
	s := repoSchema(t)

	plan := func(m gitRepositoryModel) tfsdk.Plan {
		p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		require.False(t, p.Set(ctx, &m).HasError())
		return p
	}
	base := func(block initializationModel) gitRepositoryModel {
		m := nullRepoModel()
		m.ProjectID = types.StringValue(testProjectUUID.String())
		m.Name = types.StringValue("new-repo")
		m.Disabled = types.BoolValue(false)
		m.DefaultBranch = types.StringUnknown()
		m.ID, m.IsFork, m.Size = types.StringUnknown(), types.BoolUnknown(), types.Int64Unknown()
		m.RemoteURL, m.SSHURL, m.URL, m.WebURL = types.StringUnknown(), types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
		m.ProjectName, m.IsInMaintenance = types.StringUnknown(), types.BoolUnknown()
		m.ValidRemoteURLs, m.ParentRepository = types.ListUnknown(types.StringType), types.ObjectUnknown(parentRepositoryAttrTypes)
		m.Initialization = initList(t, block)
		return m
	}

	t.Run("fork with source_ref", func(t *testing.T) {
		r, gitMock, _ := newRepoResource(t)
		m := base(mutated("Fork", func(b *initializationModel) { b.SourceRef = types.StringValue("refs/heads/dev") }))
		m.ParentRepositoryID = types.StringValue(testParentUUID.String())

		gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), gomock.Any()).Return(parentAPIRepo(), nil).AnyTimes()
		var created git.CreateRepositoryArgs
		gitMock.EXPECT().CreateRepository(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, args git.CreateRepositoryArgs) (*git.GitRepository, error) {
				created = args
				return apiRepo("new-repo", true), nil
			})

		// a fork limited to one branch has no default branch: Create waits for the ref and makes it the default
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(&git.GetRefsResponseValue{
			Value: []git.GitRef{{Name: converter.String("refs/heads/dev")}},
		}, nil)
		var updated git.UpdateRepositoryArgs
		gitMock.EXPECT().UpdateRepository(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, args git.UpdateRepositoryArgs) (*git.GitRepository, error) {
				updated = args
				return apiRepo("new-repo", true), nil
			})

		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
		r.Create(ctx, resource.CreateRequest{Plan: plan(m), Config: repoConfig(t, m)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		require.NotNil(t, created.SourceRef)
		assert.Equal(t, "refs/heads/dev", *created.SourceRef)
		assert.Equal(t, testParentUUID, *created.GitRepositoryToCreate.ParentRepository.Id)
		assert.Equal(t, "refs/heads/dev", *updated.NewRepositoryInfo.DefaultBranch)
	})

	t.Run("fork without source_ref sends none", func(t *testing.T) {
		r, gitMock, _ := newRepoResource(t)
		m := base(nullInit("Fork"))
		m.ParentRepositoryID = types.StringValue(testParentUUID.String())
		gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), gomock.Any()).Return(parentAPIRepo(), nil).AnyTimes()
		gitMock.EXPECT().CreateRepository(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, args git.CreateRepositoryArgs) (*git.GitRepository, error) {
				assert.Nil(t, args.SourceRef)
				return apiRepo("new-repo", true), nil
			})
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
		r.Create(ctx, resource.CreateRequest{Plan: plan(m), Config: repoConfig(t, m)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("the write-only password comes from the configuration", func(t *testing.T) {
		r, gitMock, seMock := newRepoResource(t)
		block := mutated("Import", func(b *initializationModel) {
			b.SourceType, b.SourceURL = types.StringValue("Git"), types.StringValue(testSourceURL)
			b.Username = types.StringValue("user")
		})
		planModel := base(block)
		cfgBlock := block
		cfgBlock.Password = types.StringValue("s3cret")
		cfgModel := base(cfgBlock)

		var sent map[string]string
		seMock.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
				sent = *args.Endpoint.Authorization.Parameters
				return &serviceendpoint.ServiceEndpoint{Id: &testEndpointID}, nil
			})
		gitMock.EXPECT().CreateRepository(gomock.Any(), gomock.Any()).Return(apiRepo("new-repo", false), nil)
		gitMock.EXPECT().CreateImportRequest(gomock.Any(), gomock.Any()).Return(&git.GitImportRequest{}, nil)
		gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), gomock.Any()).Return(apiRepo("new-repo", false), nil).AnyTimes()

		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
		r.Create(ctx, resource.CreateRequest{Plan: plan(planModel), Config: repoConfig(t, cfgModel)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "s3cret", sent["password"])
		assert.Equal(t, "user", sent["username"])
	})
}

func TestCreate_importFailureIsReportedAndTheRepositoryRemoved(t *testing.T) {
	ctx := context.Background()
	s := repoSchema(t)
	r, gitMock, _ := newRepoResource(t)
	m := nullRepoModel()
	m.ProjectID, m.Name, m.Disabled = types.StringValue(testProjectUUID.String()), types.StringValue("x"), types.BoolValue(false)
	m.DefaultBranch = types.StringUnknown()
	m.Initialization = initList(t, mutated("Import", func(b *initializationModel) {
		b.SourceType, b.SourceURL = types.StringValue("Git"), types.StringValue(testSourceURL)
	}))
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, p.Set(ctx, &m).HasError())

	gitMock.EXPECT().CreateRepository(gomock.Any(), gomock.Any()).Return(apiRepo("x", false), nil)
	gitMock.EXPECT().CreateImportRequest(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	gitMock.EXPECT().DeleteRepository(gomock.Any(), gomock.Any()).Return(nil)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: p, Config: repoConfig(t, m)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

// A failed import is cleaned up even when the apply was cancelled, and a failed cleanup is
// reported together with the import's own error.
func TestCreate_importFailureCleansUpOnACancelledRequestAndReportsBothErrors(t *testing.T) {
	s := repoSchema(t)
	r, gitMock, _ := newRepoResource(t)
	m := nullRepoModel()
	m.ProjectID, m.Name, m.Disabled = types.StringValue(testProjectUUID.String()), types.StringValue("x"), types.BoolValue(false)
	m.DefaultBranch = types.StringUnknown()
	m.Initialization = initList(t, mutated("Import", func(b *initializationModel) {
		b.SourceType, b.SourceURL = types.StringValue("Git"), types.StringValue(testSourceURL)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, p.Set(ctx, &m).HasError())

	gitMock.EXPECT().CreateRepository(gomock.Any(), gomock.Any()).Return(apiRepo("x", false), nil)
	gitMock.EXPECT().CreateImportRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, git.CreateImportRequestArgs) (*git.GitImportRequest, error) {
			cancel() // Ctrl-C while the import is being queued
			return nil, errors.New("import boom")
		},
	)
	var cleanupCtxErr error
	gitMock.EXPECT().DeleteRepository(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ git.DeleteRepositoryArgs) error {
			cleanupCtxErr = ctx.Err()
			return errors.New("cleanup boom")
		},
	)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: p, Config: repoConfig(t, m)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.NoError(t, cleanupCtxErr, "the cleanup does not run on the cancelled request")
	detail := resp.Diagnostics.Errors()[0].Detail() + resp.Diagnostics.Errors()[0].Summary()
	assert.Contains(t, detail, "import boom")
	assert.Contains(t, detail, "cleanup boom")
}
