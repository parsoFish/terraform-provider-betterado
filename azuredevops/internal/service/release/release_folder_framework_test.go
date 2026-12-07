//go:build all || resource_release_folder || data_release_folder

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const releaseFolderTestProject = "00000000-0000-0000-0000-0000000000aa"

func releaseFolderTestTime(s string) *azuredevops.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &azuredevops.Time{Time: t}
}

func releaseFolderTestFolder(path, desc string) releaseapi.Folder {
	return releaseapi.Folder{
		Path:        converter.String(path),
		Description: converter.String(desc),
		CreatedBy:   &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
		CreatedOn:   releaseFolderTestTime("2026-06-18T21:52:42.88Z"),
	}
}

func releaseFolderTestStatusErr(code int) error {
	return azuredevops.WrappedError{StatusCode: &code, Message: converter.String("boom")}
}

func releaseFolderTestResource(t *testing.T, rc releaseapi.Client) (*releaseFolderFrameworkResource, resource.SchemaResponse) {
	t.Helper()
	r := &releaseFolderFrameworkResource{client: &client.AggregatedClient{ReleaseClient: rc, Ctx: context.Background()}}
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%s", sr.Diagnostics)
	return r, sr
}

func releaseFolderTestState(t *testing.T, sr resource.SchemaResponse, m releaseFolderModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func releaseFolderTestPlan(t *testing.T, sr resource.SchemaResponse, m releaseFolderModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func releaseFolderTestModel(path string) releaseFolderModel {
	return releaseFolderModel{
		ID:              types.StringValue(path),
		ProjectID:       types.StringValue(releaseFolderTestProject),
		Path:            types.StringValue(path),
		Description:     types.StringValue("d"),
		ForceDestroy:    types.BoolValue(false),
		CreatedBy:       types.StringValue("Ada Lovelace"),
		CreatedOn:       types.StringValue("2026-06-18T21:52:42.88Z"),
		LastChangedBy:   types.StringValue(""),
		LastChangedDate: types.StringValue(""),
	}
}

func TestReleaseFolder_pathKey(t *testing.T) {
	cases := map[string]string{
		`\Foo`:      `\foo`,
		`Foo`:       `\foo`,
		`/Foo/Bar/`: `\foo\bar`,
		`\`:         `\`,
		``:          `\`,
		`\Foo\`:     `\foo`,
	}
	for in, want := range cases {
		assert.Equal(t, want, releaseFolderPathKey(in), "input %q", in)
	}
}

func TestReleaseFolder_findExactIgnoresPrefixMatches(t *testing.T) {
	child := releaseFolderTestFolder(`\Parent\Child`, "child")
	parent := releaseFolderTestFolder(`\Parent`, "parent")
	list := []releaseapi.Folder{child, parent}

	got := releaseFolderFindExact(&list, `\Parent`)
	require.NotNil(t, got)
	assert.Equal(t, "parent", *got.Description, "a parent path must not return the child listed first")

	assert.Nil(t, releaseFolderFindExact(&list, `\Par`), "a path prefix is not a match")
	assert.Nil(t, releaseFolderFindExact(&[]releaseapi.Folder{}, `\Parent`))
	assert.Nil(t, releaseFolderFindExact(nil, `\Parent`))
}

func TestReleaseFolder_metaFromAPI(t *testing.T) {
	f := releaseFolderTestFolder(`\A`, "")
	f.LastChangedBy = &webapi.IdentityRef{DisplayName: converter.String("Grace Hopper")}
	f.LastChangedDate = releaseFolderTestTime("2026-07-01T10:00:00+02:00")
	m := releaseFolderMetaFromAPI(&f)
	assert.Equal(t, "Ada Lovelace", m.CreatedBy.ValueString())
	assert.Equal(t, "2026-06-18T21:52:42.88Z", m.CreatedOn.ValueString())
	assert.Equal(t, "Grace Hopper", m.LastChangedBy.ValueString())
	assert.Equal(t, "2026-07-01T08:00:00Z", m.LastChangedDate.ValueString(), "timestamps are rendered in UTC")

	// A folder never changed: the service sends null identities and the zero time.
	never := releaseapi.Folder{Path: converter.String(`\B`), LastChangedDate: &azuredevops.Time{}}
	m = releaseFolderMetaFromAPI(&never)
	for _, v := range []types.String{m.CreatedBy, m.CreatedOn, m.LastChangedBy, m.LastChangedDate} {
		assert.False(t, v.IsNull())
		assert.Equal(t, "", v.ValueString())
	}
}

func TestReleaseFolder_schemaComputedMetadata(t *testing.T) {
	_, sr := releaseFolderTestResource(t, nil)
	for _, name := range []string{"created_by", "created_on", "last_changed_by", "last_changed_date"} {
		a, ok := sr.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsRequired() || a.IsOptional(), name)
	}
	fd, ok := sr.Schema.Attributes["force_destroy"]
	require.True(t, ok)
	assert.True(t, fd.IsOptional() && fd.IsComputed())
}

func TestReleaseFolder_readPicksExactFolderAndSetsMetadata(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	r, sr := releaseFolderTestResource(t, rc)

	child := releaseFolderTestFolder(`\Parent\Child`, "child")
	parent := releaseFolderTestFolder(`\Parent`, "parent")
	parent.LastChangedBy = &webapi.IdentityRef{DisplayName: converter.String("Grace Hopper")}
	parent.LastChangedDate = releaseFolderTestTime("2026-07-01T08:00:00Z")
	rc.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]releaseapi.Folder{child, parent}, nil)

	state := releaseFolderTestState(t, sr, releaseFolderTestModel(`\Parent`))
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseFolderModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "parent", got.Description.ValueString())
	assert.Equal(t, `\Parent`, got.Path.ValueString())
	assert.Equal(t, "Grace Hopper", got.LastChangedBy.ValueString())
	assert.Equal(t, "2026-07-01T08:00:00Z", got.LastChangedDate.ValueString())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
}

func TestReleaseFolder_readRemovesOnlyWhenGone(t *testing.T) {
	cases := []struct {
		name        string
		folders     *[]releaseapi.Folder
		err         error
		wantRemoved bool
		wantError   bool
	}{
		{"empty list", &[]releaseapi.Folder{}, nil, true, false},
		{"only a child listed", &[]releaseapi.Folder{releaseFolderTestFolder(`\Parent\Child`, "c")}, nil, true, false},
		{"404", nil, releaseFolderTestStatusErr(404), true, false},
		{"500 is not gone", nil, releaseFolderTestStatusErr(500), false, true},
		{"transport error is not gone", nil, errors.New("connection reset"), false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			rc := azdosdkmocks.NewMockReleaseClient(ctrl)
			r, sr := releaseFolderTestResource(t, rc)
			rc.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(tc.folders, tc.err)

			state := releaseFolderTestState(t, sr, releaseFolderTestModel(`\Parent`))
			resp := &resource.ReadResponse{State: state}
			r.Read(context.Background(), resource.ReadRequest{State: state}, resp)

			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
			assert.Equal(t, tc.wantRemoved, resp.State.Raw.IsNull())
		})
	}
}

// Create and Update build state from the write's own response: the mock has no
// GetFolders expectation, so a read straight after the write (which the
// eventually consistent service may answer with the old object) fails the test.
func TestReleaseFolder_createUsesWriteResponseNotARead(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	r, sr := releaseFolderTestResource(t, rc)

	created := releaseFolderTestFolder(`\New`, "d")
	rc.EXPECT().CreateFolder(gomock.Any(), gomock.Any()).Return(&created, nil)

	plan := releaseFolderTestModel(`\New`)
	plan.ID, plan.CreatedBy, plan.CreatedOn = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	plan.LastChangedBy, plan.LastChangedDate = types.StringUnknown(), types.StringUnknown()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: releaseFolderTestPlan(t, sr, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseFolderModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, `\New`, got.ID.ValueString())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-06-18T21:52:42.88Z", got.CreatedOn.ValueString())
	assert.False(t, got.LastChangedBy.IsUnknown())
	assert.False(t, got.LastChangedDate.IsUnknown())
}

func TestReleaseFolder_updateUsesWriteResponseAndKeepsCreatedMetadata(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	r, sr := releaseFolderTestResource(t, rc)

	// The update response omits createdBy/createdOn: the planned (state) values must survive.
	updated := releaseapi.Folder{
		Path:            converter.String(`\Edit`),
		Description:     converter.String("new"),
		LastChangedBy:   &webapi.IdentityRef{DisplayName: converter.String("Grace Hopper")},
		LastChangedDate: releaseFolderTestTime("2026-07-01T08:00:00Z"),
	}
	rc.EXPECT().UpdateFolder(gomock.Any(), gomock.Any()).Return(&updated, nil)

	plan := releaseFolderTestModel(`\Edit`)
	plan.Description = types.StringValue("new")
	plan.LastChangedBy, plan.LastChangedDate = types.StringUnknown(), types.StringUnknown()
	state := releaseFolderTestState(t, sr, releaseFolderTestModel(`\Edit`))
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: releaseFolderTestPlan(t, sr, plan), State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseFolderModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new", got.Description.ValueString())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-06-18T21:52:42.88Z", got.CreatedOn.ValueString())
	assert.Equal(t, "Grace Hopper", got.LastChangedBy.ValueString())
	assert.Equal(t, "2026-07-01T08:00:00Z", got.LastChangedDate.ValueString())
}

func releaseFolderTestDef(name, path string) releaseapi.ReleaseDefinition {
	return releaseapi.ReleaseDefinition{Name: converter.String(name), Path: converter.String(path)}
}

func releaseFolderRunDelete(t *testing.T, rc releaseapi.Client, force bool) *resource.DeleteResponse {
	t.Helper()
	r, sr := releaseFolderTestResource(t, rc)
	m := releaseFolderTestModel(`\Doomed`)
	m.ForceDestroy = types.BoolValue(force)
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: releaseFolderTestState(t, sr, m)}, resp)
	return resp
}

func TestReleaseFolder_deleteRefusesWhileDefinitionsLiveInside(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	// DeleteFolder has no expectation: calling it fails the test.
	rc.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).Return(&releaseapi.GetReleaseDefinitionsResponseValue{
		Value: []releaseapi.ReleaseDefinition{
			releaseFolderTestDef("elsewhere", `\Other`),
			releaseFolderTestDef("sibling-prefix", `\DoomedToo`),
			releaseFolderTestDef("direct", `\Doomed`),
			releaseFolderTestDef("nested", `\doomed\Sub`),
		},
	}, nil)

	resp := releaseFolderRunDelete(t, rc, false)
	require.True(t, resp.Diagnostics.HasError())
	msg := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, msg, "direct")
	assert.Contains(t, msg, "nested")
	assert.Contains(t, msg, "force_destroy")
	assert.NotContains(t, msg, "elsewhere")
	assert.NotContains(t, msg, "sibling-prefix")
}

func TestReleaseFolder_deleteWalksEveryDefinitionsPage(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	gomock.InOrder(
		rc.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).Return(&releaseapi.GetReleaseDefinitionsResponseValue{
			Value:             []releaseapi.ReleaseDefinition{releaseFolderTestDef("elsewhere", `\Other`)},
			ContinuationToken: "p2",
		}, nil),
		rc.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a releaseapi.GetReleaseDefinitionsArgs) (*releaseapi.GetReleaseDefinitionsResponseValue, error) {
				require.NotNil(t, a.ContinuationToken)
				assert.Equal(t, "p2", *a.ContinuationToken)
				return &releaseapi.GetReleaseDefinitionsResponseValue{
					Value: []releaseapi.ReleaseDefinition{releaseFolderTestDef("late", `\Doomed`)},
				}, nil
			},
		),
	)
	resp := releaseFolderRunDelete(t, rc, false)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "late")
}

func TestReleaseFolder_deleteEmptyFolderGoesAhead(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).Return(&releaseapi.GetReleaseDefinitionsResponseValue{
		Value: []releaseapi.ReleaseDefinition{releaseFolderTestDef("elsewhere", `\Other`)},
	}, nil)
	rc.EXPECT().DeleteFolder(gomock.Any(), gomock.Any()).Return(nil)
	resp := releaseFolderRunDelete(t, rc, false)
	assert.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
}

func TestReleaseFolder_deleteForceDestroySkipsTheGuard(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	// GetReleaseDefinitions has no expectation: force_destroy must not look.
	rc.EXPECT().DeleteFolder(gomock.Any(), gomock.Any()).Return(nil)
	resp := releaseFolderRunDelete(t, rc, true)
	assert.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
}

func TestReleaseFolder_deleteErrors(t *testing.T) {
	t.Run("listing failure is reported, nothing is deleted", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		rc := azdosdkmocks.NewMockReleaseClient(ctrl)
		rc.EXPECT().GetReleaseDefinitions(gomock.Any(), gomock.Any()).Return(nil, releaseFolderTestStatusErr(500))
		assert.True(t, releaseFolderRunDelete(t, rc, false).Diagnostics.HasError())
	})
	t.Run("a folder already gone is a successful delete", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		rc := azdosdkmocks.NewMockReleaseClient(ctrl)
		rc.EXPECT().DeleteFolder(gomock.Any(), gomock.Any()).Return(releaseFolderTestStatusErr(404))
		assert.False(t, releaseFolderRunDelete(t, rc, true).Diagnostics.HasError())
	})
	t.Run("another delete failure is reported", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		rc := azdosdkmocks.NewMockReleaseClient(ctrl)
		rc.EXPECT().DeleteFolder(gomock.Any(), gomock.Any()).Return(releaseFolderTestStatusErr(500))
		assert.True(t, releaseFolderRunDelete(t, rc, true).Diagnostics.HasError())
	})
}

func TestReleaseFolder_dataSourcePicksExactFolderAndSetsMetadata(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	d := &releaseFolderDataSource{client: &client.AggregatedClient{ReleaseClient: rc, Ctx: context.Background()}}
	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	for _, name := range []string{"created_by", "created_on", "last_changed_by", "last_changed_date"} {
		a, ok := sr.Schema.Attributes[name].(dsschema.StringAttribute)
		require.True(t, ok, name)
		assert.True(t, a.Computed, name)
	}

	parent := releaseFolderTestFolder(`\Parent`, "parent")
	child := releaseFolderTestFolder(`\Parent\Child`, "child")
	rc.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]releaseapi.Folder{child, parent}, nil)

	cfg := releaseFolderDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(releaseFolderTestProject), Path: types.StringValue(`\Parent`),
		Description: types.StringNull(), CreatedBy: types.StringNull(), CreatedOn: types.StringNull(),
		LastChangedBy: types.StringNull(), LastChangedDate: types.StringNull(),
	}
	raw := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	config := tfsdk.Config{Schema: sr.Schema, Raw: raw}
	st := tfsdk.State{Schema: sr.Schema, Raw: raw}
	require.False(t, st.Set(context.Background(), &cfg).HasError())
	config.Raw = st.Raw

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseFolderDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "parent", got.Description.ValueString())
	assert.Equal(t, `\Parent`, got.ID.ValueString())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-06-18T21:52:42.88Z", got.CreatedOn.ValueString())
}

func TestReleaseFolder_dataSourceNotFoundWhenOnlyAChildExists(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	d := &releaseFolderDataSource{client: &client.AggregatedClient{ReleaseClient: rc, Ctx: context.Background()}}
	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)

	child := releaseFolderTestFolder(`\Parent\Child`, "child")
	rc.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]releaseapi.Folder{child}, nil)

	raw := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: sr.Schema, Raw: raw}
	cfg := releaseFolderDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(releaseFolderTestProject), Path: types.StringValue(`\Parent`),
		Description: types.StringNull(), CreatedBy: types.StringNull(), CreatedOn: types.StringNull(),
		LastChangedBy: types.StringNull(), LastChangedDate: types.StringNull(),
	}
	require.False(t, st.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: st.Raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "a child folder must not satisfy a parent path")
}
