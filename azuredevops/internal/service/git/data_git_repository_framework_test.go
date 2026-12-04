//go:build all || git

package git

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func repoDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGitRepositoryDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func nullDSModel() gitRepositoryDataModel {
	return gitRepositoryDataModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(), DefaultBranch: types.StringNull(),
		IsFork: types.BoolNull(), RemoteURL: types.StringNull(), Size: types.Int64Null(), SSHURL: types.StringNull(),
		URL: types.StringNull(), WebURL: types.StringNull(), Disabled: types.BoolNull(),
		RepositoryID: types.StringNull(), ProjectName: types.StringNull(), IsInMaintenance: types.BoolNull(),
		ValidRemoteURLs: types.ListNull(types.StringType), ParentRepositoryID: types.StringNull(),
		ParentRepository: types.ObjectNull(parentRepositoryAttrTypes),
	}
}

func dsConfigOf(t *testing.T, m gitRepositoryDataModel) tfsdk.Config {
	t.Helper()
	s := repoDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func readRepoDS(t *testing.T, gitMock *azdosdkmocks.MockGitClient, cfg gitRepositoryDataModel) (*datasource.ReadResponse, gitRepositoryDataModel) {
	t.Helper()
	d, ok := NewGitRepositoryDataSource().(*gitRepositoryDataSource)
	require.True(t, ok)
	d.client = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	s := repoDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: dsConfigOf(t, cfg)}, resp)
	var got gitRepositoryDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestGitRepositoryDataSource_schema(t *testing.T) {
	s := repoDSSchema(t)
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, n := range []string{"name", "repository_id"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{"project_name", "is_in_maintenance", "valid_remote_urls", "parent_repository_id", "parent_repository"} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}

func TestGitRepositoryDataSource_exactlyOneLookupInput(t *testing.T) {
	d, ok := NewGitRepositoryDataSource().(*gitRepositoryDataSource)
	require.True(t, ok)
	failed := func(m gitRepositoryDataModel) bool {
		bad := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dsConfigOf(t, m)}, resp)
			bad = bad || resp.Diagnostics.HasError()
		}
		return bad
	}
	base := nullDSModel()
	base.ProjectID = types.StringValue(testProjectUUID.String())

	byName := base
	byName.Name = types.StringValue("r")
	assert.False(t, failed(byName))

	byID := base
	byID.RepositoryID = types.StringValue(testRepoUUID.String())
	assert.False(t, failed(byID))

	both := byName
	both.RepositoryID = types.StringValue(testRepoUUID.String())
	assert.True(t, failed(both))
	assert.True(t, failed(base))
}

func TestGitRepositoryDataSource_readByNameExposesTheNewFields(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), git.GetRepositoryWithParentArgs{
		RepositoryId:  converter.String("fork"),
		IncludeParent: converter.Bool(true),
		Project:       converter.String(testProjectUUID.String()),
	}).Return(apiRepo("fork", true), nil)

	cfg := nullDSModel()
	cfg.ProjectID = types.StringValue(testProjectUUID.String())
	cfg.Name = types.StringValue("fork")
	resp, got := readRepoDS(t, gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, testRepoUUID.String(), got.RepositoryID.ValueString())
	assert.Equal(t, "the-project", got.ProjectName.ValueString())
	assert.True(t, got.IsInMaintenance.ValueBool())
	assert.Equal(t, 2, len(got.ValidRemoteURLs.Elements()))
	assert.Equal(t, testParentUUID.String(), got.ParentRepositoryID.ValueString())

	parent := got.ParentRepository.Attributes()
	assert.Equal(t, "parent", parent["name"].(types.String).ValueString())
	assert.Equal(t, testProjectUUID.String(), parent["project_id"].(types.String).ValueString())
	assert.Equal(t, "git@example.test:parent", parent["ssh_url"].(types.String).ValueString())
}

func TestGitRepositoryDataSource_readByIDOfANonFork(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), git.GetRepositoryWithParentArgs{
		RepositoryId:  converter.String(testRepoUUID.String()),
		IncludeParent: converter.Bool(true),
		Project:       converter.String(testProjectUUID.String()),
	}).Return(apiRepo("plain", false), nil)

	cfg := nullDSModel()
	cfg.ProjectID = types.StringValue(testProjectUUID.String())
	cfg.RepositoryID = types.StringValue(testRepoUUID.String())
	resp, got := readRepoDS(t, gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "plain", got.Name.ValueString())
	assert.Equal(t, testRepoUUID.String(), got.ID.ValueString())
	assert.True(t, got.ParentRepositoryID.IsNull())
	assert.True(t, got.ParentRepository.IsNull())
}

func TestGitRepositoryDataSource_readByIDNotFound(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	code := http.StatusNotFound
	gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
	gitMock.EXPECT().GetRepositories(gomock.Any(), gomock.Any()).Return(&[]git.GitRepository{}, nil)

	cfg := nullDSModel()
	cfg.ProjectID = types.StringValue(testProjectUUID.String())
	cfg.RepositoryID = types.StringValue(testRepoUUID.String())
	resp, _ := readRepoDS(t, gitMock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Repository not found")
}
