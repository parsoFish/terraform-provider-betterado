//go:build all || git

package git

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitRepositoriesDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGitRepositoriesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func gitRepositoriesDSConfig(projectID, name string, includeAllUrls types.Bool) gitRepositoriesDataModel {
	m := gitRepositoriesDataModel{
		ID:             types.StringNull(),
		ProjectID:      types.StringNull(),
		Name:           types.StringNull(),
		IncludeHidden:  types.BoolNull(),
		IncludeAllURLs: includeAllUrls,
		Repositories:   types.ListNull(types.ObjectType{AttrTypes: repositoryAttrTypes()}),
	}
	if projectID != "" {
		m.ProjectID = types.StringValue(projectID)
	}
	if name != "" {
		m.Name = types.StringValue(name)
	}
	return m
}

func readGitRepositoriesDS(t *testing.T, gitMock *azdosdkmocks.MockGitClient, cfg gitRepositoriesDataModel) (*datasource.ReadResponse, gitRepositoriesDataModel) {
	t.Helper()
	d, ok := NewGitRepositoriesDataSource().(*gitRepositoriesDataSource)
	require.True(t, ok)
	d.client = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	s := gitRepositoriesDSSchema(t)
	cfgState := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, cfgState.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)
	var got gitRepositoriesDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func gitRepositoriesElements(t *testing.T, got gitRepositoriesDataModel) []map[string]attr.Value {
	t.Helper()
	out := []map[string]attr.Value{}
	for _, e := range got.Repositories.Elements() {
		obj, ok := e.(types.Object)
		require.True(t, ok)
		out = append(out, obj.Attributes())
	}
	return out
}

func TestGitRepositoriesDataSource_schema(t *testing.T) {
	s := gitRepositoriesDSSchema(t)

	a, ok := s.Attributes["include_all_urls"]
	require.True(t, ok)
	assert.True(t, a.IsOptional())
	assert.False(t, a.IsComputed())

	list, ok := s.Attributes["repositories"].(dsschema.ListNestedAttribute)
	require.True(t, ok)
	for _, n := range []string{"is_fork", "parent_repository_id", "is_in_maintenance", "valid_remote_urls", "project_name"} {
		e, found := list.NestedObject.Attributes[n]
		require.True(t, found, n)
		assert.True(t, e.IsComputed(), n)
		assert.False(t, e.IsOptional(), n)
	}
}

func TestGitRepositoriesDataSource_listExposesTheNewFields(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	plain := apiRepo("plain", false)
	plain.ValidRemoteUrls = nil
	plain.IsInMaintenance = nil
	gitMock.EXPECT().GetRepositories(gomock.Any(), git.GetRepositoriesArgs{
		Project:        converter.String(testProjectUUID.String()),
		IncludeHidden:  converter.Bool(false),
		IncludeAllUrls: converter.Bool(false),
	}).Return(&[]git.GitRepository{*apiRepo("fork", true), *plain}, nil)

	_, got := readGitRepositoriesDS(t, gitMock, gitRepositoriesDSConfig(testProjectUUID.String(), "", types.BoolNull()))
	elems := gitRepositoriesElements(t, got)
	require.Len(t, elems, 2)

	fork := elems[0]
	assert.Equal(t, types.BoolValue(true), fork["is_fork"])
	assert.Equal(t, types.StringValue(testParentUUID.String()), fork["parent_repository_id"])
	assert.Equal(t, types.BoolValue(true), fork["is_in_maintenance"])
	assert.Equal(t, types.StringValue("the-project"), fork["project_name"])
	urls, ok := fork["valid_remote_urls"].(types.List)
	require.True(t, ok)
	assert.Len(t, urls.Elements(), 2)

	other := elems[1]
	assert.Equal(t, types.BoolValue(false), other["is_fork"])
	assert.Equal(t, types.StringNull(), other["parent_repository_id"])
	assert.Equal(t, types.BoolValue(false), other["is_in_maintenance"])
	noURLs, ok := other["valid_remote_urls"].(types.List)
	require.True(t, ok)
	assert.False(t, noURLs.IsNull())
	assert.Empty(t, noURLs.Elements())
}

func TestGitRepositoriesDataSource_includeAllUrlsIsSentAndUsesTheListRoute(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	// name + project would normally use the single-repository route, which has no includeAllUrls
	// input; with include_all_urls the list route is the only one that can fill valid_remote_urls.
	gitMock.EXPECT().GetRepositories(gomock.Any(), git.GetRepositoriesArgs{
		Project:        converter.String(testProjectUUID.String()),
		IncludeHidden:  converter.Bool(true),
		IncludeAllUrls: converter.Bool(true),
	}).Return(&[]git.GitRepository{*apiRepo("Wanted", false), *apiRepo("other", false)}, nil)

	_, got := readGitRepositoriesDS(t, gitMock, gitRepositoriesDSConfig(testProjectUUID.String(), "wanted", types.BoolValue(true)))
	elems := gitRepositoriesElements(t, got)
	require.Len(t, elems, 1)
	assert.Equal(t, types.StringValue("Wanted"), elems[0]["name"])
	urls, ok := elems[0]["valid_remote_urls"].(types.List)
	require.True(t, ok)
	assert.Len(t, urls.Elements(), 2)
	assert.Equal(t, types.BoolValue(true), got.IncludeAllURLs)
}

func TestGitRepositoriesDataSource_nameFilterWithoutAMatchIsEmpty(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetRepositories(gomock.Any(), gomock.Any()).
		Return(&[]git.GitRepository{*apiRepo("a", false), *apiRepo("b", false)}, nil)

	_, got := readGitRepositoriesDS(t, gitMock, gitRepositoriesDSConfig(testProjectUUID.String(), "missing", types.BoolValue(true)))
	assert.Empty(t, gitRepositoriesElements(t, got))
}

func TestGitRepositoriesDataSource_listErrorIsReturned(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetRepositories(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)

	resp, _ := readGitRepositoriesDS(t, gitMock, gitRepositoriesDSConfig(testProjectUUID.String(), "", types.BoolNull()))
	assert.True(t, resp.Diagnostics.HasError())
}
