//go:build all || wiki

package wiki

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	attProject = "proj-1"
	attWikiID  = "11111111-1111-1111-1111-111111111111"
	attName    = "diagram.png"
)

var attBytes = []byte{0x89, 'P', 'N', 'G', 0x00, 0xff}

func attB64() string { return base64.StdEncoding.EncodeToString(attBytes) }

func errStatus(code int, msg string) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(code), Message: converter.String(msg)}
}

type attFixture struct {
	r    *WikiAttachmentResource
	wiki *azdosdkmocks.MockWikiClient
	git  *azdosdkmocks.MockGitClient
	repo uuid.UUID
}

func newAttFixture(t *testing.T) *attFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &attFixture{
		wiki: azdosdkmocks.NewMockWikiClient(ctrl),
		git:  azdosdkmocks.NewMockGitClient(ctrl),
		repo: uuid.New(),
	}
	f.r = &WikiAttachmentResource{client: &client.AggregatedClient{WikiClient: f.wiki, GitReposClient: f.git, Ctx: context.Background()}}
	attachmentPushRetryDelay = time.Millisecond
	return f
}

func (f *attFixture) wikiV2(branch string) *azwiki.WikiV2 {
	id := uuid.MustParse(attWikiID)
	typ := azwiki.WikiTypeValues.ProjectWiki
	return &azwiki.WikiV2{Id: &id, Type: &typ, RepositoryId: &f.repo, Versions: &[]git.GitVersionDescriptor{{Version: &branch}}}
}

func strVal(s string) tftypes.Value {
	if s == "" {
		return tftypes.NewValue(tftypes.String, nil)
	}
	return tftypes.NewValue(tftypes.String, s)
}

func unknownStr() tftypes.Value { return tftypes.NewValue(tftypes.String, tftypes.UnknownValue) }

// attRaw builds a full attachment object value.
func attRaw(t *testing.T, typ tftypes.Type, v map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	return nullObject(t, typ, v)
}

func attState(t *testing.T, f *attFixture, v map[string]tftypes.Value) (tfsdk.State, tftypes.Type) {
	t.Helper()
	sResp, typ := resourceSchema(t, f.r)
	return tfsdk.State{Schema: sResp.Schema, Raw: attRaw(t, typ, v)}, typ
}

func readAtt(t *testing.T, f *attFixture, v map[string]tftypes.Value) (*resource.ReadResponse, wikiAttachmentModel) {
	t.Helper()
	st, _ := attState(t, f, v)
	resp := &resource.ReadResponse{State: st}
	f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	var m wikiAttachmentModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &m).HasError())
	}
	return resp, m
}

func storedState() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id":         strVal(attProject + "/" + attWikiID + "/" + attName),
		"project_id": strVal(attProject),
		"wiki_id":    strVal(attWikiID),
		"name":       strVal(attName),
		"content":    strVal(attB64()),
		"version":    strVal("wikiMaster"),
		"path":       strVal("/.attachments/" + attName),
		"etag":       strVal("abc"),
	}
}

// ── schema and validators ────────────────────────────────────────────────────

func TestWikiAttachment_Schema(t *testing.T) {
	r := NewWikiAttachmentResource()
	meta := &resource.MetadataResponse{}
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, meta)
	assert.Equal(t, "betterado_wiki_attachment", meta.TypeName)

	sResp, _ := resourceSchema(t, r)
	attrs := sResp.Schema.Attributes
	for _, n := range []string{"project_id", "wiki_id", "name", "content"} {
		assert.True(t, attrs[n].IsRequired(), n)
	}
	assert.True(t, attrs["version"].IsOptional() && attrs["version"].IsComputed())
	for _, n := range []string{"id", "path", "etag"} {
		assert.True(t, attrs[n].IsComputed(), n)
	}
}

func TestWikiAttachment_NameValidator(t *testing.T) {
	cases := map[string]bool{"diagram.png": true, "a b.txt": true, "": false, "  ": false, "dir/file.png": false, `dir\file.png`: false}
	for name, ok := range cases {
		resp := &validator.StringResponse{}
		wikiAttachmentNameValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(name)}, resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), "name %q", name)
	}
}

func TestWikiAttachment_ContentValidator(t *testing.T) {
	cases := map[string]bool{attB64(): true, "": true, "not base64!": false, "abc": false}
	for content, ok := range cases {
		resp := &validator.StringResponse{}
		wikiAttachmentContentValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(content)}, resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), "content %q", content)
	}
	// Unknown and null values are left to apply time.
	for _, v := range []types.String{types.StringUnknown(), types.StringNull()} {
		resp := &validator.StringResponse{}
		wikiAttachmentContentValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: v}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}

// ── create ───────────────────────────────────────────────────────────────────

func createAtt(t *testing.T, f *attFixture, plan map[string]tftypes.Value) (*resource.CreateResponse, wikiAttachmentModel) {
	t.Helper()
	sResp, typ := resourceSchema(t, f.r)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: sResp.Schema, Raw: attRaw(t, typ, plan)}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	f.r.Create(context.Background(), req, resp)
	var m wikiAttachmentModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &m).HasError())
	}
	return resp, m
}

func TestWikiAttachment_CreateProjectWikiResolvesBranch(t *testing.T) {
	f := newAttFixture(t)
	f.wiki.EXPECT().CreateAttachment(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a azwiki.CreateAttachmentArgs) (*azwiki.WikiAttachmentResponse, error) {
			assert.Equal(t, attProject, *a.Project)
			assert.Equal(t, attWikiID, *a.WikiIdentifier)
			assert.Equal(t, attName, *a.Name)
			assert.Nil(t, a.VersionDescriptor, "no version configured -> no descriptor")
			body, err := io.ReadAll(a.UploadStream)
			require.NoError(t, err)
			assert.Equal(t, attB64(), string(body), "the API takes the base64 text as the body")
			return &azwiki.WikiAttachmentResponse{
				Attachment: &azwiki.WikiAttachment{Name: converter.String(attName), Path: converter.String("/.attachments/" + attName)},
				ETag:       &[]string{`"etag-1"`},
			}, nil
		},
	)
	f.wiki.EXPECT().GetWiki(gomock.Any(), azwiki.GetWikiArgs{WikiIdentifier: converter.String(attWikiID), Project: converter.String(attProject)}).
		Return(f.wikiV2("wikiMaster"), nil)

	resp, m := createAtt(t, f, map[string]tftypes.Value{
		"project_id": strVal(attProject), "wiki_id": strVal(attWikiID), "name": strVal(attName), "content": strVal(attB64()),
		"id": unknownStr(), "version": unknownStr(), "path": unknownStr(), "etag": unknownStr(),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, attProject+"/"+attWikiID+"/"+attName, m.ID.ValueString())
	assert.Equal(t, "/.attachments/"+attName, m.Path.ValueString())
	assert.Equal(t, "etag-1", m.ETag.ValueString())
	assert.Equal(t, "wikiMaster", m.Version.ValueString())
	assert.Equal(t, attB64(), m.Content.ValueString())
}

func TestWikiAttachment_CreateCodeWikiSendsBranch(t *testing.T) {
	f := newAttFixture(t)
	f.wiki.EXPECT().CreateAttachment(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a azwiki.CreateAttachmentArgs) (*azwiki.WikiAttachmentResponse, error) {
			require.NotNil(t, a.VersionDescriptor)
			assert.Equal(t, "main", *a.VersionDescriptor.Version)
			assert.Equal(t, git.GitVersionTypeValues.Branch, *a.VersionDescriptor.VersionType)
			return &azwiki.WikiAttachmentResponse{Attachment: &azwiki.WikiAttachment{Path: converter.String("/.attachments/x-1.png")}}, nil
		},
	)
	// version is configured: the wiki is not read back.
	resp, m := createAtt(t, f, map[string]tftypes.Value{
		"project_id": strVal(attProject), "wiki_id": strVal(attWikiID), "name": strVal(attName), "content": strVal(attB64()),
		"version": strVal("main"), "id": unknownStr(), "path": unknownStr(), "etag": unknownStr(),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "/.attachments/x-1.png", m.Path.ValueString(), "the path the service returned wins")
	assert.Equal(t, "main", m.Version.ValueString())
	assert.Equal(t, "", m.ETag.ValueString(), "no etag header -> empty, never unknown")
}

func TestWikiAttachment_CreateErrorIsSurfaced(t *testing.T) {
	f := newAttFixture(t)
	f.wiki.EXPECT().CreateAttachment(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := createAtt(t, f, map[string]tftypes.Value{
		"project_id": strVal(attProject), "wiki_id": strVal(attWikiID), "name": strVal(attName), "content": strVal(attB64()),
		"id": unknownStr(), "version": unknownStr(), "path": unknownStr(), "etag": unknownStr(),
	})
	assert.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a failed create must not leave state")
}

// ── read ─────────────────────────────────────────────────────────────────────

func (f *attFixture) expectBlob(t *testing.T, data []byte, readErr error) {
	f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(f.wikiV2("wikiMaster"), nil)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a git.GetItemArgs) (*git.GitItem, error) {
			assert.Equal(t, f.repo.String(), *a.RepositoryId)
			assert.Equal(t, "/.attachments/"+attName, *a.Path)
			assert.Equal(t, "wikiMaster", *a.VersionDescriptor.Version)
			if readErr != nil {
				return nil, readErr
			}
			return &git.GitItem{ObjectId: converter.String("blobsha")}, nil
		},
	)
	if readErr == nil {
		f.git.EXPECT().GetItemContent(gomock.Any(), gomock.Any()).Return(io.NopCloser(strings.NewReader(string(data))), nil)
	}
}

func TestWikiAttachment_ReadKeepsEquivalentContent(t *testing.T) {
	f := newAttFixture(t)
	f.expectBlob(t, attBytes, nil)
	st := storedState()
	// Same bytes, different but valid encoding of them: configured text is kept.
	st["content"] = strVal(attB64())
	resp, m := readAtt(t, f, st)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, attB64(), m.Content.ValueString())
	assert.Equal(t, "abc", m.ETag.ValueString(), "a stored etag is kept")
}

func TestWikiAttachment_ReadDetectsContentDrift(t *testing.T) {
	f := newAttFixture(t)
	changed := []byte("someone edited the file")
	f.expectBlob(t, changed, nil)
	resp, m := readAtt(t, f, storedState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, base64.StdEncoding.EncodeToString(changed), m.Content.ValueString())
}

func TestWikiAttachment_ReadAfterImportPopulatesEverything(t *testing.T) {
	f := newAttFixture(t)
	f.expectBlob(t, attBytes, nil)
	resp, m := readAtt(t, f, map[string]tftypes.Value{
		"id": strVal("x"), "project_id": strVal(attProject), "wiki_id": strVal(attWikiID), "name": strVal(attName),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, attB64(), m.Content.ValueString())
	assert.Equal(t, "/.attachments/"+attName, m.Path.ValueString())
	assert.Equal(t, "wikiMaster", m.Version.ValueString())
	assert.Equal(t, "blobsha", m.ETag.ValueString())
}

func TestWikiAttachment_DefaultAttachmentPath(t *testing.T) {
	root, docs, slash := "/", "/docs/", ""
	cases := []struct {
		mapped *string
		want   string
	}{
		{nil, "/.attachments/a.png"},
		{&root, "/.attachments/a.png"},
		{&slash, "/.attachments/a.png"},
		{&docs, "/docs/.attachments/a.png"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, defaultAttachmentPath(&azwiki.WikiV2{MappedPath: c.mapped}, "a.png"))
	}
	assert.Equal(t, "/.attachments/a.png", defaultAttachmentPath(nil, "a.png"))
}

func TestWikiAttachment_ReadRemovesWhenGone(t *testing.T) {
	t.Run("wiki 404", func(t *testing.T) {
		f := newAttFixture(t)
		f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errStatus(404, "gone"))
		resp, _ := readAtt(t, f, storedState())
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("wiki disabled", func(t *testing.T) {
		f := newAttFixture(t)
		w := f.wikiV2("wikiMaster")
		w.IsDisabled = converter.Bool(true)
		f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(w, nil)
		resp, _ := readAtt(t, f, storedState())
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("file 404", func(t *testing.T) {
		f := newAttFixture(t)
		f.expectBlob(t, nil, errStatus(404, "no file"))
		resp, _ := readAtt(t, f, storedState())
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestWikiAttachment_ReadOtherErrorsAreNotGone(t *testing.T) {
	t.Run("wiki 500", func(t *testing.T) {
		f := newAttFixture(t)
		f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errStatus(500, "boom"))
		resp, _ := readAtt(t, f, storedState())
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull(), "state must be kept")
	})
	t.Run("file 403", func(t *testing.T) {
		f := newAttFixture(t)
		f.expectBlob(t, nil, errStatus(403, "denied"))
		resp, _ := readAtt(t, f, storedState())
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

// ── delete ───────────────────────────────────────────────────────────────────

func deleteAtt(t *testing.T, f *attFixture) *resource.DeleteResponse {
	t.Helper()
	st, _ := attState(t, f, storedState())
	resp := &resource.DeleteResponse{State: st}
	f.r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

func (f *attFixture) expectTip(t *testing.T, tip string) {
	f.git.EXPECT().GetRefs(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a git.GetRefsArgs) (*git.GetRefsResponseValue, error) {
			assert.Equal(t, "heads/wikiMaster", *a.Filter)
			return &git.GetRefsResponseValue{Value: []git.GitRef{
				{Name: converter.String("refs/heads/wikiMaster-other"), ObjectId: converter.String("wrong")},
				{Name: converter.String("refs/heads/wikiMaster"), ObjectId: converter.String(tip)},
			}}, nil
		},
	)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&git.GitItem{}, nil)
}

func TestWikiAttachment_DeletePushesARemoval(t *testing.T) {
	f := newAttFixture(t)
	f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(f.wikiV2("wikiMaster"), nil)
	f.expectTip(t, "tip-1")
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a git.CreatePushArgs) (*git.GitPush, error) {
			assert.Equal(t, f.repo.String(), *a.RepositoryId)
			ru := (*a.Push.RefUpdates)[0]
			assert.Equal(t, "refs/heads/wikiMaster", *ru.Name)
			assert.Equal(t, "tip-1", *ru.OldObjectId)
			change := (*(*a.Push.Commits)[0].Changes)[0].(git.GitChange)
			assert.Equal(t, git.VersionControlChangeTypeValues.Delete, *change.ChangeType)
			assert.Equal(t, "/.attachments/"+attName, *change.Item.(git.GitItem).Path)
			return &git.GitPush{}, nil
		},
	)
	resp := deleteAtt(t, f)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestWikiAttachment_DeleteRetriesALostRace(t *testing.T) {
	f := newAttFixture(t)
	f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(f.wikiV2("wikiMaster"), nil)
	f.git.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(&git.GetRefsResponseValue{Value: []git.GitRef{{Name: converter.String("refs/heads/wikiMaster"), ObjectId: converter.String("tip")}}}, nil).Times(2)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&git.GitItem{}, nil).Times(2)
	gomock.InOrder(
		f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).Return(nil, errStatus(409, "The ref has already been updated by another client")),
		f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).Return(&git.GitPush{}, nil),
	)
	resp := deleteAtt(t, f)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestWikiAttachment_DeleteSurfacesOtherPushErrors(t *testing.T) {
	f := newAttFixture(t)
	f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(f.wikiV2("wikiMaster"), nil)
	f.expectTip(t, "tip")
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).Return(nil, errStatus(403, "denied"))
	resp := deleteAtt(t, f)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWikiAttachment_DeleteNoOpsWhenAlreadyGone(t *testing.T) {
	t.Run("wiki 404", func(t *testing.T) {
		f := newAttFixture(t)
		f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errStatus(404, "gone"))
		assert.False(t, deleteAtt(t, f).Diagnostics.HasError())
	})
	t.Run("file 404", func(t *testing.T) {
		f := newAttFixture(t)
		f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(f.wikiV2("wikiMaster"), nil)
		f.git.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(&git.GetRefsResponseValue{Value: []git.GitRef{{Name: converter.String("refs/heads/wikiMaster"), ObjectId: converter.String("tip")}}}, nil)
		f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, errStatus(404, "no file"))
		assert.False(t, deleteAtt(t, f).Diagnostics.HasError())
	})
	t.Run("branch gone", func(t *testing.T) {
		f := newAttFixture(t)
		f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(f.wikiV2("wikiMaster"), nil)
		f.git.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(&git.GetRefsResponseValue{}, nil)
		assert.False(t, deleteAtt(t, f).Diagnostics.HasError())
	})
}

func TestWikiAttachment_DeleteWikiLookupErrorIsSurfaced(t *testing.T) {
	f := newAttFixture(t)
	f.wiki.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errStatus(500, "boom"))
	assert.True(t, deleteAtt(t, f).Diagnostics.HasError())
}

// ── import ───────────────────────────────────────────────────────────────────

func TestWikiAttachment_ImportState(t *testing.T) {
	f := newAttFixture(t)
	sResp, typ := resourceSchema(t, f.r)
	run := func(id string) *resource.ImportStateResponse {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: nullObject(t, typ, nil)}}
		f.r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		return resp
	}

	resp := run(attProject + "/" + attWikiID + "/" + attName)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m wikiAttachmentModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, attProject, m.ProjectID.ValueString())
	assert.Equal(t, attWikiID, m.WikiID.ValueString())
	assert.Equal(t, attName, m.Name.ValueString())

	for _, bad := range []string{"", "a", "a/b", "a/b/", "/b/c", "a//c"} {
		assert.True(t, run(bad).Diagnostics.HasError(), "id %q must be rejected", bad)
	}
}

func TestWikiAttachment_WithoutClient(t *testing.T) {
	r := NewWikiAttachmentResource()
	sResp, typ := resourceSchema(t, r)
	st := tfsdk.State{Schema: sResp.Schema, Raw: nullObject(t, typ, storedState())}
	rr := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, rr)
	assert.True(t, rr.Diagnostics.HasError())
}
