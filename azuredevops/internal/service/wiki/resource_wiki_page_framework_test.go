//go:build all || wiki

package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	pageTestProjectID = "11111111-1111-1111-1111-111111111111"
	pageTestWikiID    = "22222222-2222-2222-2222-222222222222"
)

func notFoundErr() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("page not found")}
}

func pageResponse(id int, path, content, etag string, order int) *azwiki.WikiPageResponse {
	return &azwiki.WikiPageResponse{
		ETag: &[]string{etag},
		Page: &azwiki.WikiPage{
			Id:          converter.Int(id),
			Path:        converter.String(path),
			Content:     converter.String(content),
			Order:       converter.Int(order),
			GitItemPath: converter.String(path + ".md"),
			RemoteUrl:   converter.String("https://example.invalid" + path),
		},
	}
}

func newPageResource(t *testing.T) (*WikiPageResource, *azdosdkmocks.MockWikiClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockWikiClient(ctrl)
	return &WikiPageResource{client: &client.AggregatedClient{WikiClient: m, Ctx: context.Background()}}, m
}

func pageSchema(t *testing.T, r *WikiPageResource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func pagePlan(t *testing.T, r *WikiPageResource, m wikiPageModel) tfsdk.Plan {
	t.Helper()
	s := pageSchema(t, r).Schema
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func pageState(t *testing.T, r *WikiPageResource, m wikiPageModel) tfsdk.State {
	t.Helper()
	s := pageSchema(t, r).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func emptyPageState(t *testing.T, r *WikiPageResource) tfsdk.State {
	t.Helper()
	s := pageSchema(t, r).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

// storedPage is a page as it sits in state after a successful create.
func storedPage(version string) wikiPageModel {
	return wikiPageModel{
		ID:              types.StringValue("7"),
		ProjectID:       types.StringValue(pageTestProjectID),
		WikiID:          types.StringValue(pageTestWikiID),
		Path:            types.StringValue("/old"),
		Content:         types.StringValue("old content"),
		Version:         types.StringValue(version),
		Comment:         types.StringNull(),
		Order:           types.Int64Value(0),
		ETag:            types.StringValue("etag-1"),
		GitItemPath:     types.StringValue("/old.md"),
		IsParentPage:    types.BoolValue(false),
		IsNonConformant: types.BoolValue(false),
		RemoteURL:       types.StringValue("https://example.invalid/old"),
	}
}

// plannedPage is a plan: the configured attributes set, the computed ones unknown.
func plannedPage(path, content, version string) wikiPageModel {
	return wikiPageModel{
		ID:              types.StringUnknown(),
		ProjectID:       types.StringValue(pageTestProjectID),
		WikiID:          types.StringValue(pageTestWikiID),
		Path:            types.StringValue(path),
		Content:         types.StringValue(content),
		Version:         types.StringValue(version),
		Comment:         types.StringNull(),
		Order:           types.Int64Unknown(),
		ETag:            types.StringUnknown(),
		GitItemPath:     types.StringUnknown(),
		IsParentPage:    types.BoolUnknown(),
		IsNonConformant: types.BoolUnknown(),
		RemoteURL:       types.StringUnknown(),
	}
}

func TestUnitWikiPage_Schema(t *testing.T) {
	r := NewWikiPageResource()
	s := pageSchema(t, r.(*WikiPageResource)).Schema

	for _, name := range []string{"comment", "order", "git_item_path", "is_parent_page", "is_non_conformant", "remote_url"} {
		_, ok := s.Attributes[name]
		assert.True(t, ok, "attribute %q must exist", name)
	}
	assert.True(t, s.Attributes["etag"].IsComputed())
	assert.False(t, s.Attributes["etag"].IsOptional(), "etag is computed only")
	assert.True(t, s.Attributes["comment"].IsOptional())
	assert.False(t, s.Attributes["comment"].IsComputed())
	assert.True(t, s.Attributes["order"].IsOptional() && s.Attributes["order"].IsComputed())
	assert.True(t, s.Attributes["version"].IsOptional() && s.Attributes["version"].IsComputed())
	for name, a := range s.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
	}
}

func TestUnitWikiPage_ImportIDParsing(t *testing.T) {
	p, w, id, err := parseWikiPageImportID(pageTestProjectID + "/" + pageTestWikiID + "/42")
	require.NoError(t, err)
	assert.Equal(t, pageTestProjectID, p)
	assert.Equal(t, pageTestWikiID, w)
	assert.Equal(t, 42, id)

	for _, bad := range []string{"", "42", pageTestProjectID + "/" + pageTestWikiID, "a/b/3", pageTestProjectID + "/" + pageTestWikiID + "/x", pageTestProjectID + "/" + pageTestWikiID + "/0", pageTestProjectID + "/" + pageTestWikiID + "/3/4"} {
		_, _, _, err := parseWikiPageImportID(bad)
		assert.Error(t, err, "import id %q must be rejected", bad)
	}
}

func TestUnitWikiPage_ImportState_CodeWikiTakesBranch(t *testing.T) {
	r, m := newPageResource(t)
	codeWiki := azwiki.WikiTypeValues.CodeWiki
	m.EXPECT().GetWiki(gomock.Any(), azwiki.GetWikiArgs{
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
	}).Return(&azwiki.WikiV2{Type: &codeWiki, Versions: &[]git.GitVersionDescriptor{{Version: converter.String("wikidev")}}}, nil)

	resp := &resource.ImportStateResponse{State: emptyPageState(t, r)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: pageTestProjectID + "/" + pageTestWikiID + "/9"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, pageTestProjectID, got.ProjectID.ValueString())
	assert.Equal(t, pageTestWikiID, got.WikiID.ValueString())
	assert.Equal(t, "wikidev", got.Version.ValueString())
}

func TestUnitWikiPage_ImportState_ProjectWikiHasNoVersion(t *testing.T) {
	r, m := newPageResource(t)
	projectWiki := azwiki.WikiTypeValues.ProjectWiki
	m.EXPECT().GetWiki(gomock.Any(), gomock.Any()).
		Return(&azwiki.WikiV2{Type: &projectWiki, Versions: &[]git.GitVersionDescriptor{{Version: converter.String("wikiMaster")}}}, nil)

	resp := &resource.ImportStateResponse{State: emptyPageState(t, r)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: pageTestProjectID + "/" + pageTestWikiID + "/9"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "", got.Version.ValueString())
}

func TestUnitWikiPage_ImportState_Errors(t *testing.T) {
	r, m := newPageResource(t)
	resp := &resource.ImportStateResponse{State: emptyPageState(t, r)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "nonsense"}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "a malformed import id is an error")

	m.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp = &resource.ImportStateResponse{State: emptyPageState(t, r)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: pageTestProjectID + "/" + pageTestWikiID + "/9"}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "a wiki lookup failure is an error")
}

func TestUnitWikiPage_Create_SendsCommentAndVersion(t *testing.T) {
	r, m := newPageResource(t)
	plan := plannedPage("/new", "hello", "wikidev")
	plan.Comment = types.StringValue("add the page")

	vt := git.GitVersionTypeValues.Branch
	wantVD := &git.GitVersionDescriptor{VersionType: &vt, Version: converter.String("wikidev")}
	m.EXPECT().CreateOrUpdatePage(gomock.Any(), azwiki.CreateOrUpdatePageArgs{
		Parameters:        &azwiki.WikiPageCreateOrUpdateParameters{Content: converter.String("hello")},
		Project:           converter.String(pageTestProjectID),
		WikiIdentifier:    converter.String(pageTestWikiID),
		Path:              converter.String("/new"),
		Comment:           converter.String("add the page"),
		VersionDescriptor: wantVD,
	}).Return(pageResponse(7, "/new", "hello", "etag-1", 3), nil)
	// No order configured: no move; the page is read back by path on its branch.
	m.EXPECT().GetPage(gomock.Any(), azwiki.GetPageArgs{
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
		Path: converter.String("/new"), VersionDescriptor: wantVD, IncludeContent: converter.Bool(true),
	}).Return(pageResponse(7, "/new", "hello", "etag-1", 3), nil)

	resp := &resource.CreateResponse{State: emptyPageState(t, r)}
	r.Create(context.Background(), resource.CreateRequest{Plan: pagePlan(t, r, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, int64(3), got.Order.ValueInt64())
	assert.Equal(t, "/new.md", got.GitItemPath.ValueString())
	assert.False(t, got.IsParentPage.ValueBool())
	assert.False(t, got.IsNonConformant.ValueBool())
	assert.Equal(t, "add the page", got.Comment.ValueString())
	assert.Equal(t, "wikidev", got.Version.ValueString())
}

func TestUnitWikiPage_Create_OrderMovesPage(t *testing.T) {
	r, m := newPageResource(t)
	plan := plannedPage("/new", "hello", "")
	plan.Order = types.Int64Value(0)

	m.EXPECT().CreateOrUpdatePage(gomock.Any(), gomock.Any()).Return(pageResponse(7, "/new", "hello", "etag-1", 5), nil)
	m.EXPECT().CreatePageMove(gomock.Any(), azwiki.CreatePageMoveArgs{
		PageMoveParameters: &azwiki.WikiPageMoveParameters{
			Path: converter.String("/new"), NewPath: converter.String("/new"), NewOrder: converter.Int(0),
		},
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
	}).Return(&azwiki.WikiPageMoveResponse{}, nil)
	m.EXPECT().GetPageById(gomock.Any(), azwiki.GetPageByIdArgs{
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
		Id: converter.Int(7), IncludeContent: converter.Bool(true),
	}).Return(pageResponse(7, "/new", "hello", "etag-2", 0), nil)

	resp := &resource.CreateResponse{State: emptyPageState(t, r)}
	r.Create(context.Background(), resource.CreateRequest{Plan: pagePlan(t, r, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(0), got.Order.ValueInt64())
	assert.Equal(t, "etag-2", got.ETag.ValueString())
}

func TestUnitWikiPage_Create_Error(t *testing.T) {
	r, m := newPageResource(t)
	m.EXPECT().CreateOrUpdatePage(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := &resource.CreateResponse{State: emptyPageState(t, r)}
	r.Create(context.Background(), resource.CreateRequest{Plan: pagePlan(t, r, plannedPage("/x", "c", ""))}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	// A response without a page id must be an error, not a nil dereference.
	m.EXPECT().CreateOrUpdatePage(gomock.Any(), gomock.Any()).Return(&azwiki.WikiPageResponse{Page: &azwiki.WikiPage{}}, nil)
	resp = &resource.CreateResponse{State: emptyPageState(t, r)}
	r.Create(context.Background(), resource.CreateRequest{Plan: pagePlan(t, r, plannedPage("/x", "c", ""))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitWikiPage_Read_ByIDRefreshesMovedPath(t *testing.T) {
	r, m := newPageResource(t)
	m.EXPECT().GetPageById(gomock.Any(), azwiki.GetPageByIdArgs{
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
		Id: converter.Int(7), IncludeContent: converter.Bool(true),
	}).Return(pageResponse(7, "/moved", "old content", "etag-9", 2), nil)

	resp := &resource.ReadResponse{State: pageState(t, r, storedPage(""))}
	r.Read(context.Background(), resource.ReadRequest{State: pageState(t, r, storedPage(""))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "/moved", got.Path.ValueString(), "an out-of-band move refreshes path")
	assert.Equal(t, int64(2), got.Order.ValueInt64())
	assert.Equal(t, "etag-9", got.ETag.ValueString())
}

func TestUnitWikiPage_Read_ByPathOnBranch(t *testing.T) {
	r, m := newPageResource(t)
	vt := git.GitVersionTypeValues.Branch
	m.EXPECT().GetPage(gomock.Any(), azwiki.GetPageArgs{
		Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
		Path:              converter.String("/old"),
		VersionDescriptor: &git.GitVersionDescriptor{VersionType: &vt, Version: converter.String("wikidev")},
		IncludeContent:    converter.Bool(true),
	}).Return(pageResponse(7, "/old", "changed remotely", "etag-3", 0), nil)

	resp := &resource.ReadResponse{State: pageState(t, r, storedPage("wikidev"))}
	r.Read(context.Background(), resource.ReadRequest{State: pageState(t, r, storedPage("wikidev"))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "changed remotely", got.Content.ValueString())
}

func TestUnitWikiPage_Read_NotFoundRemovesResource(t *testing.T) {
	r, m := newPageResource(t)
	m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

	resp := &resource.ReadResponse{State: pageState(t, r, storedPage(""))}
	r.Read(context.Background(), resource.ReadRequest{State: pageState(t, r, storedPage(""))}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestUnitWikiPage_Read_OtherErrorsAreNotGone(t *testing.T) {
	r, m := newPageResource(t)
	// An error whose text merely contains "404" is not a not-found.
	m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).Return(nil, errors.New("request id 4040 failed"))

	resp := &resource.ReadResponse{State: pageState(t, r, storedPage(""))}
	r.Read(context.Background(), resource.ReadRequest{State: pageState(t, r, storedPage(""))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "the resource must stay in state on a non-404 error")

	// A 500 is an error as well.
	m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server")})
	resp = &resource.ReadResponse{State: pageState(t, r, storedPage(""))}
	r.Read(context.Background(), resource.ReadRequest{State: pageState(t, r, storedPage(""))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitWikiPage_Update_PathChangeMovesThenEdits(t *testing.T) {
	r, m := newPageResource(t)
	plan := plannedPage("/new", "new content", "")
	plan.ID = types.StringValue("7")
	plan.Comment = types.StringValue("rename")

	gomock.InOrder(
		m.EXPECT().CreatePageMove(gomock.Any(), azwiki.CreatePageMoveArgs{
			PageMoveParameters: &azwiki.WikiPageMoveParameters{Path: converter.String("/old"), NewPath: converter.String("/new")},
			Project:            converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
			Comment: converter.String("rename"),
		}).Return(&azwiki.WikiPageMoveResponse{}, nil),
		// After the move the page is read for its new ETag.
		m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).Return(pageResponse(7, "/new", "old content", "etag-moved", 0), nil),
		m.EXPECT().UpdatePageById(gomock.Any(), azwiki.UpdatePageByIdArgs{
			Parameters: &azwiki.WikiPageCreateOrUpdateParameters{Content: converter.String("new content")},
			Project:    converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
			Id: converter.Int(7), Version: converter.String("etag-moved"), Comment: converter.String("rename"),
		}).Return(pageResponse(7, "/new", "new content", "etag-edit", 0), nil),
		m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).Return(pageResponse(7, "/new", "new content", "etag-edit", 0), nil),
	)

	resp := &resource.UpdateResponse{State: pageState(t, r, storedPage(""))}
	r.Update(context.Background(), resource.UpdateRequest{Plan: pagePlan(t, r, plan), State: pageState(t, r, storedPage(""))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "7", got.ID.ValueString(), "a move keeps the page id")
	assert.Equal(t, "/new", got.Path.ValueString())
	assert.Equal(t, "new content", got.Content.ValueString())
	assert.Equal(t, "etag-edit", got.ETag.ValueString())
}

func TestUnitWikiPage_Update_OrderOnlyMovesToSamePath(t *testing.T) {
	r, m := newPageResource(t)
	plan := plannedPage("/old", "old content", "")
	plan.ID = types.StringValue("7")
	plan.Order = types.Int64Value(2)

	gomock.InOrder(
		m.EXPECT().CreatePageMove(gomock.Any(), azwiki.CreatePageMoveArgs{
			PageMoveParameters: &azwiki.WikiPageMoveParameters{Path: converter.String("/old"), NewPath: converter.String("/old"), NewOrder: converter.Int(2)},
			Project:            converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
		}).Return(&azwiki.WikiPageMoveResponse{}, nil),
		m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).Return(pageResponse(7, "/old", "old content", "etag-2", 2), nil),
		// Content is unchanged: no edit call. One final read.
		m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).Return(pageResponse(7, "/old", "old content", "etag-2", 2), nil),
	)

	resp := &resource.UpdateResponse{State: pageState(t, r, storedPage(""))}
	r.Update(context.Background(), resource.UpdateRequest{Plan: pagePlan(t, r, plan), State: pageState(t, r, storedPage(""))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.Order.ValueInt64())
}

func TestUnitWikiPage_Update_OnBranchEditsByPathWithETag(t *testing.T) {
	r, m := newPageResource(t)
	plan := plannedPage("/old", "new content", "wikidev")
	plan.ID = types.StringValue("7")

	vt := git.GitVersionTypeValues.Branch
	wantVD := &git.GitVersionDescriptor{VersionType: &vt, Version: converter.String("wikidev")}
	gomock.InOrder(
		m.EXPECT().CreateOrUpdatePage(gomock.Any(), azwiki.CreateOrUpdatePageArgs{
			Parameters: &azwiki.WikiPageCreateOrUpdateParameters{Content: converter.String("new content")},
			Project:    converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
			Path: converter.String("/old"), Version: converter.String("etag-1"), VersionDescriptor: wantVD,
		}).Return(pageResponse(7, "/old", "new content", "etag-2", 0), nil),
		m.EXPECT().GetPage(gomock.Any(), gomock.Any()).Return(pageResponse(7, "/old", "new content", "etag-2", 0), nil),
	)

	resp := &resource.UpdateResponse{State: pageState(t, r, storedPage("wikidev"))}
	r.Update(context.Background(), resource.UpdateRequest{Plan: pagePlan(t, r, plan), State: pageState(t, r, storedPage("wikidev"))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitWikiPage_Update_CommentOnlyCallsNoWriteAPI(t *testing.T) {
	r, m := newPageResource(t)
	plan := plannedPage("/old", "old content", "")
	plan.ID = types.StringValue("7")
	plan.Comment = types.StringValue("only a comment")
	plan.Order = types.Int64Value(0)

	// Only the read-back: any mutating call would fail the mock.
	m.EXPECT().GetPageById(gomock.Any(), gomock.Any()).Return(pageResponse(7, "/old", "old content", "etag-1", 0), nil)

	resp := &resource.UpdateResponse{State: pageState(t, r, storedPage(""))}
	r.Update(context.Background(), resource.UpdateRequest{Plan: pagePlan(t, r, plan), State: pageState(t, r, storedPage(""))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got wikiPageModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "only a comment", got.Comment.ValueString())
}

func TestUnitWikiPage_Update_MoveErrorIsReturned(t *testing.T) {
	r, m := newPageResource(t)
	plan := plannedPage("/new", "old content", "")
	plan.ID = types.StringValue("7")
	m.EXPECT().CreatePageMove(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := &resource.UpdateResponse{State: pageState(t, r, storedPage(""))}
	r.Update(context.Background(), resource.UpdateRequest{Plan: pagePlan(t, r, plan), State: pageState(t, r, storedPage(""))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitWikiPage_Delete(t *testing.T) {
	t.Run("by id with comment", func(t *testing.T) {
		r, m := newPageResource(t)
		st := storedPage("")
		st.Comment = types.StringValue("remove it")
		m.EXPECT().DeletePageById(gomock.Any(), azwiki.DeletePageByIdArgs{
			Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
			Id: converter.Int(7), Comment: converter.String("remove it"),
		}).Return(nil, nil)
		resp := &resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: pageState(t, r, st)}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("by path on a branch", func(t *testing.T) {
		r, m := newPageResource(t)
		vt := git.GitVersionTypeValues.Branch
		m.EXPECT().DeletePage(gomock.Any(), azwiki.DeletePageArgs{
			Project: converter.String(pageTestProjectID), WikiIdentifier: converter.String(pageTestWikiID),
			Path:              converter.String("/old"),
			VersionDescriptor: &git.GitVersionDescriptor{VersionType: &vt, Version: converter.String("wikidev")},
		}).Return(nil, nil)
		resp := &resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: pageState(t, r, storedPage("wikidev"))}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("already gone is not an error", func(t *testing.T) {
		r, m := newPageResource(t)
		m.EXPECT().DeletePageById(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := &resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: pageState(t, r, storedPage(""))}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	})
	t.Run("other errors are returned", func(t *testing.T) {
		r, m := newPageResource(t)
		m.EXPECT().DeletePageById(gomock.Any(), gomock.Any()).Return(nil, errors.New("error 404 in text only"))
		resp := &resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: pageState(t, r, storedPage(""))}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitWikiPage_FlattenMapsOmittedFlagsToFalse(t *testing.T) {
	model := wikiPageModel{
		Version: types.StringNull(), ETag: types.StringUnknown(), Order: types.Int64Unknown(),
	}
	flattenWikiPage(&azwiki.WikiPageResponse{
		ETag: &[]string{`"abc"`},
		Page: &azwiki.WikiPage{Id: converter.Int(5), Path: converter.String("/p"), Content: converter.String("c")},
	}, &model)

	assert.False(t, model.IsParentPage.ValueBool())
	assert.False(t, model.IsParentPage.IsNull())
	assert.False(t, model.IsNonConformant.ValueBool())
	assert.True(t, model.GitItemPath.IsNull())
	assert.True(t, model.RemoteURL.IsNull())
	assert.True(t, model.Order.IsNull(), "an unknown order with no server value becomes known-null")
	assert.Equal(t, "abc", model.ETag.ValueString())
	assert.Equal(t, "", model.Version.ValueString())
	assert.Equal(t, "5", model.ID.ValueString())
}

func TestUnitWikiPage_FlattenSetsFlags(t *testing.T) {
	model := wikiPageModel{Version: types.StringValue("b"), ETag: types.StringNull(), Order: types.Int64Null()}
	flattenWikiPage(&azwiki.WikiPageResponse{
		Page: &azwiki.WikiPage{
			Id: converter.Int(5), IsParentPage: converter.Bool(true), IsNonConformant: converter.Bool(true),
			GitItemPath: converter.String("/p.md"), RemoteUrl: converter.String("https://x"), Order: converter.Int(4),
		},
	}, &model)
	assert.True(t, model.IsParentPage.ValueBool())
	assert.True(t, model.IsNonConformant.ValueBool())
	assert.Equal(t, "/p.md", model.GitItemPath.ValueString())
	assert.Equal(t, "https://x", model.RemoteURL.ValueString())
	assert.Equal(t, int64(4), model.Order.ValueInt64())
	assert.Equal(t, "b", model.Version.ValueString(), "a configured version is preserved")
}

// TestUnitWikiPage_VersionChangeForcesReplacement verifies that a configured
// version that differs from state replaces the page, and an unset one does not.
func TestUnitWikiPage_VersionChangeForcesReplacement(t *testing.T) {
	r := NewWikiPageResource().(*WikiPageResource)
	version := pageSchema(t, r).Schema.Attributes["version"]
	sa, ok := version.(interface {
		StringPlanModifiers() []planmodifier.String
	})
	require.True(t, ok)

	run := func(config, state, plan types.String) bool {
		// The framework modifiers skip create and destroy by looking at the raw
		// state and plan: give both a non-null value.
		existing := tftypes.NewValue(tftypes.String, "existing")
		req := planmodifier.StringRequest{
			ConfigValue: config, StateValue: state, PlanValue: plan,
			State: tfsdk.State{Raw: existing}, Plan: tfsdk.Plan{Raw: existing},
		}
		resp := &planmodifier.StringResponse{PlanValue: plan}
		for _, mod := range sa.StringPlanModifiers() {
			req.PlanValue = resp.PlanValue
			mod.PlanModifyString(context.Background(), req, resp)
		}
		return resp.RequiresReplace
	}
	assert.True(t, run(types.StringValue("b2"), types.StringValue("b1"), types.StringValue("b2")), "a changed version replaces")
	assert.False(t, run(types.StringValue("b1"), types.StringValue("b1"), types.StringValue("b1")), "an unchanged version does not")
	assert.False(t, run(types.StringNull(), types.StringValue("b1"), types.StringUnknown()), "an unset version keeps state and does not replace")
}
