//go:build all || wiki

package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func dsSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewWikiDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func dsConfig(t *testing.T, m wikiModel) tfsdk.Config {
	s := dsSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runDS(t *testing.T, mock *azdosdkmocks.MockWikiClient, cfg wikiModel) *datasource.ReadResponse {
	d := &WikiDataSource{client: &client.AggregatedClient{WikiClient: mock, Ctx: context.Background()}}
	s := dsSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: dsConfig(t, cfg)}, resp)
	return resp
}

func TestWikiDataSource_Schema(t *testing.T) {
	s := dsSchema(t)
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, n := range []string{"id", "name"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{"type", "repository_id", "mapped_path", "version", "versions", "remote_url", "url", "is_disabled", "properties"} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}

func TestWikiDataSource_ConfigValidators_ExactlyOneOfIDAndName(t *testing.T) {
	d := NewWikiDataSource().(*WikiDataSource)
	validate := func(m wikiModel) bool {
		failed := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dsConfig(t, m)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	base := nullModel()
	base.ProjectID = types.StringValue(testProjectID.String())

	byName := base
	byName.Name = types.StringValue("w")
	assert.False(t, validate(byName))

	byID := base
	byID.ID = types.StringValue(testWikiID.String())
	assert.False(t, validate(byID))

	both := byName
	both.ID = types.StringValue(testWikiID.String())
	assert.True(t, validate(both))
	assert.True(t, validate(base))
}

func TestWikiDataSource_Read_ByName(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWikiClient(ctrl)
	mock.EXPECT().GetWiki(gomock.Any(), azwiki.GetWikiArgs{
		Project:        converter.String(testProjectID.String()),
		WikiIdentifier: converter.String("w"),
	}).Return(codeWikiAPI("w", "main", "dev"), nil)

	cfg := nullModel()
	cfg.ProjectID = types.StringValue(testProjectID.String())
	cfg.Name = types.StringValue("w")
	resp := runDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testWikiID.String(), got.ID.ValueString())
	assert.Equal(t, "codeWiki", got.Type.ValueString())
	assert.Equal(t, testRepoID.String(), got.RepositoryID.ValueString())
	assert.Equal(t, "main", got.Version.ValueString())
	assert.Len(t, got.Versions.Elements(), 2)
	assert.False(t, got.IsDisabled.ValueBool())
	assert.Len(t, got.Properties.Elements(), 1)
	var pid types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &pid).HasError())
	assert.Equal(t, testProjectID.String(), pid.ValueString())
}

func TestWikiDataSource_Read_ByIDKeepsConfiguredProjectID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWikiClient(ctrl)
	mock.EXPECT().GetWiki(gomock.Any(), azwiki.GetWikiArgs{
		Project:        converter.String("22222222-2222-2222-2222-22222222222A"),
		WikiIdentifier: converter.String(testWikiID.String()),
	}).Return(codeWikiAPI("w", "main"), nil)

	cfg := nullModel()
	cfg.ProjectID = types.StringValue("22222222-2222-2222-2222-22222222222A")
	cfg.ID = types.StringValue(testWikiID.String())
	resp := runDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var pid types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &pid).HasError())
	assert.Equal(t, "22222222-2222-2222-2222-22222222222A", pid.ValueString())
}

func TestWikiDataSource_Read_Errors(t *testing.T) {
	cfg := nullModel()
	cfg.ProjectID = types.StringValue(testProjectID.String())
	cfg.Name = types.StringValue("missing")

	t.Run("not found", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWikiClient(gomock.NewController(t))
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, notFound())
		resp := runDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Wiki not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("other error", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWikiClient(gomock.NewController(t))
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
		resp := runDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error reading wiki", resp.Diagnostics.Errors()[0].Summary())
	})
}
