//go:build all || wiki

package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func newPageDataSource(t *testing.T) (*WikiPageDataSource, *azdosdkmocks.MockWikiClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockWikiClient(ctrl)
	return &WikiPageDataSource{client: &client.AggregatedClient{WikiClient: m, Ctx: context.Background()}}, m
}

func pageDsSchema(t *testing.T, d *WikiPageDataSource) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

// pageDsConfig builds a config as Terraform hands it to Read: unset computed
// attributes are null.
func pageDsConfig(t *testing.T, d *WikiPageDataSource, m wikiPageDataSourceModel) tfsdk.Config {
	t.Helper()
	s := pageDsSchema(t, d).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func nullDSModel() wikiPageDataSourceModel {
	return wikiPageDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue(pageTestProjectID), WikiID: types.StringValue(pageTestWikiID),
		Path: types.StringNull(), Version: types.StringNull(), RecursionLevel: types.StringNull(),
		Content: types.StringNull(), ETag: types.StringNull(), GitItemPath: types.StringNull(),
		IsParentPage: types.BoolNull(), IsNonConformant: types.BoolNull(), Order: types.Int64Null(),
		RemoteURL: types.StringNull(), SubPages: types.ListNull(types.ObjectType{AttrTypes: wikiSubPageAttrTypes}),
	}
}

func readDS(t *testing.T, d *WikiPageDataSource, cfg wikiPageDataSourceModel) (*datasource.ReadResponse, wikiPageDataSourceModel) {
	t.Helper()
	s := pageDsSchema(t, d).Schema
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: pageDsConfig(t, d, cfg)}, resp)
	var got wikiPageDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitWikiPageDataSource_Schema(t *testing.T) {
	d := NewWikiPageDataSource().(*WikiPageDataSource)
	var meta datasource.MetadataResponse
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_wiki_page", meta.TypeName)

	s := pageDsSchema(t, d).Schema
	for _, name := range []string{
		"id", "project_id", "wiki_id", "path", "version", "recursion_level", "content", "etag",
		"git_item_path", "is_parent_page", "is_non_conformant", "order", "remote_url", "sub_pages",
	} {
		_, ok := s.Attributes[name]
		assert.True(t, ok, "attribute %q must exist", name)
	}
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["wiki_id"].IsRequired())
	assert.True(t, s.Attributes["id"].IsOptional() && s.Attributes["id"].IsComputed())
	assert.True(t, s.Attributes["path"].IsOptional() && s.Attributes["path"].IsComputed())
	assert.Len(t, d.ConfigValidators(context.Background()), 2, "exactly-one-of id/path and id-vs-version conflict")
}

func TestUnitWikiPageDataSource_ReadByPathFlattensTree(t *testing.T) {
	d, m := newPageDataSource(t)
	vt := git.GitVersionTypeValues.Branch
	full := git.VersionControlRecursionTypeValues.Full
	m.EXPECT().GetPage(gomock.Any(), azwiki.GetPageArgs{
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
		Path:              converter.String("/a"),
		RecursionLevel:    &full,
		VersionDescriptor: &git.GitVersionDescriptor{VersionType: &vt, Version: converter.String("wikidev")},
		IncludeContent:    converter.Bool(true),
	}).Return(&azwiki.WikiPageResponse{
		ETag: &[]string{`"tag"`},
		Page: &azwiki.WikiPage{
			Id: converter.Int(11), Path: converter.String("/a"), Content: converter.String("body"),
			Order: converter.Int(0), IsParentPage: converter.Bool(true), GitItemPath: converter.String("/a.md"),
			RemoteUrl: converter.String("https://x/a"),
			SubPages: &[]azwiki.WikiPage{
				{
					Path: converter.String("/a/b"), Order: converter.Int(0), IsParentPage: converter.Bool(true),
					SubPages: &[]azwiki.WikiPage{{Path: converter.String("/a/b/c"), Order: converter.Int(0)}},
				},
				{Id: converter.Int(13), Path: converter.String("/a/d"), Order: converter.Int(1)},
			},
		},
	}, nil)

	cfg := nullDSModel()
	cfg.Path = types.StringValue("/a")
	cfg.Version = types.StringValue("wikidev")
	cfg.RecursionLevel = types.StringValue("full")
	resp, got := readDS(t, d, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "11", got.ID.ValueString())
	assert.Equal(t, "body", got.Content.ValueString())
	assert.Equal(t, "tag", got.ETag.ValueString())
	assert.True(t, got.IsParentPage.ValueBool())
	assert.False(t, got.IsNonConformant.ValueBool())
	assert.Equal(t, "/a.md", got.GitItemPath.ValueString())
	assert.Equal(t, "https://x/a", got.RemoteURL.ValueString())

	var paths []string
	for _, e := range got.SubPages.Elements() {
		paths = append(paths, e.(interface {
			Attributes() map[string]attr.Value
		}).Attributes()["path"].(types.String).ValueString())
	}
	assert.Equal(t, []string{"/a/b", "/a/b/c", "/a/d"}, paths, "descendants are listed depth first")
	last := got.SubPages.Elements()[2].(interface{ Attributes() map[string]attr.Value }).Attributes()
	assert.Equal(t, "13", last["id"].(types.String).ValueString())
	first := got.SubPages.Elements()[0].(interface{ Attributes() map[string]attr.Value }).Attributes()
	assert.True(t, first["id"].(types.String).IsNull(), "a sub-page without an id has a null id")
}

func TestUnitWikiPageDataSource_ReadByID(t *testing.T) {
	d, m := newPageDataSource(t)
	m.EXPECT().GetPageById(gomock.Any(), azwiki.GetPageByIdArgs{
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
		Id: converter.Int(11), IncludeContent: converter.Bool(true),
	}).Return(pageResponse(11, "/a", "body", "tag", 2), nil)

	cfg := nullDSModel()
	cfg.ID = types.StringValue("11")
	resp, got := readDS(t, d, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "/a", got.Path.ValueString())
	assert.Equal(t, int64(2), got.Order.ValueInt64())
	assert.Empty(t, got.SubPages.Elements(), "recursion_level none yields no sub pages")
	assert.False(t, got.SubPages.IsNull())
}

func TestUnitWikiPageDataSource_ReadErrors(t *testing.T) {
	d, m := newPageDataSource(t)
	m.EXPECT().GetPage(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	cfg := nullDSModel()
	cfg.Path = types.StringValue("/a")
	resp, _ := readDS(t, d, cfg)
	assert.True(t, resp.Diagnostics.HasError())

	cfg = nullDSModel()
	cfg.ID = types.StringValue("not-a-number")
	resp, _ = readDS(t, d, cfg)
	assert.True(t, resp.Diagnostics.HasError(), "a non numeric id is rejected before any call")
}
