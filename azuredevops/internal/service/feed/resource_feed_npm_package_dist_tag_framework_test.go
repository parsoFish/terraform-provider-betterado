//go:build all || feed

package feed

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type feedNpmDistTagHarness struct {
	r    *feedNpmPackageDistTagResource
	fake *feedPackageFakeClient
}

func newFeedNpmDistTagHarness(fake *feedPackageFakeClient) feedNpmDistTagHarness {
	r := NewFeedNpmPackageDistTagResource().(*feedNpmPackageDistTagResource)
	r.client = &client.AggregatedClient{FeedPackagesClient: fake, Ctx: context.Background()}
	r.settleInterval = time.Millisecond
	r.settleTimeout = 200 * time.Millisecond
	return feedNpmDistTagHarness{r: r, fake: fake}
}

func feedNpmDistTagSchema(t *testing.T) rschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewFeedNpmPackageDistTagResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func feedNpmDistTagModel(project, pkg, tag, version string) feedNpmPackageDistTagModel {
	m := feedNpmPackageDistTagModel{
		ID:          types.StringUnknown(),
		FeedID:      types.StringValue(feedPackageTestFeedID),
		ProjectID:   types.StringNull(),
		PackageName: types.StringValue(pkg),
		Tag:         types.StringValue(tag),
		Version:     types.StringValue(version),
	}
	if project != "" {
		m.ProjectID = types.StringValue(project)
	}
	return m
}

func feedNpmDistTagPlan(t *testing.T, m feedNpmPackageDistTagModel) tfsdk.Plan {
	t.Helper()
	s := feedNpmDistTagSchema(t)
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func feedNpmDistTagState(t *testing.T, m feedNpmPackageDistTagModel) tfsdk.State {
	t.Helper()
	s := feedNpmDistTagSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func (h feedNpmDistTagHarness) create(t *testing.T, m feedNpmPackageDistTagModel) *resource.CreateResponse {
	t.Helper()
	s := feedNpmDistTagSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: feedNpmDistTagPlan(t, m)}, resp)
	return resp
}

func (h feedNpmDistTagHarness) read(t *testing.T, m feedNpmPackageDistTagModel) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: feedNpmDistTagState(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: feedNpmDistTagState(t, m)}, resp)
	return resp
}

func feedNpmDistTagHTTPError(status int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String("boom")}
}

func TestUnitFeedNpmDistTag_Create_SetsTheTagAndBuildsStateFromTheRegistry(t *testing.T) {
	fake := &feedPackageFakeClient{tags: map[string]string{"latest": "1.0.0"}}
	h := newFeedNpmDistTagHarness(fake)
	resp := h.create(t, feedNpmDistTagModel(feedPackageTestProjectID, "@scope/name", "beta", "2.0.0-rc1"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []string{"beta=2.0.0-rc1"}, fake.setCalls)
	var got feedNpmPackageDistTagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedPackageTestProjectID+"/"+feedPackageTestFeedID+"/beta/@scope/name", got.ID.ValueString())
	assert.Equal(t, "2.0.0-rc1", got.Version.ValueString())
}

func TestUnitFeedNpmDistTag_Create_WaitsOutAStaleRead(t *testing.T) {
	// The registry keeps reporting the old target for a few reads after the write.
	fake := &feedPackageFakeClient{tags: map[string]string{"beta": "1.0.0"}, staleReads: 3}
	h := newFeedNpmDistTagHarness(fake)
	// SetNpmDistTag snapshots the old tags; staleReads then serves them.
	resp := h.create(t, feedNpmDistTagModel("", "left-pad", "beta", "2.0.0"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.GreaterOrEqual(t, fake.getCalls, 4, "three stale reads, then the confirmed one")
	var got feedNpmPackageDistTagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "2.0.0", got.Version.ValueString(), "state shows what was written, not the stale value")
	assert.Equal(t, feedPackageTestFeedID+"/beta/left-pad", got.ID.ValueString())
}

func TestUnitFeedNpmDistTag_Create_AClearErrorWhenTheRegistryNeverShowsTheTag(t *testing.T) {
	fake := &feedPackageFakeClient{tags: map[string]string{"beta": "1.0.0"}, staleReads: 1 << 30}
	h := newFeedNpmDistTagHarness(fake)
	resp := h.create(t, feedNpmDistTagModel("", "left-pad", "beta", "2.0.0"))
	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "timed out")
	assert.Contains(t, detail, "beta")
}

func TestUnitFeedNpmDistTag_Create_ReportsAFailedWrite(t *testing.T) {
	fake := &feedPackageFakeClient{setErr: feedNpmDistTagHTTPError(http.StatusBadRequest)}
	resp := newFeedNpmDistTagHarness(fake).create(t, feedNpmDistTagModel("", "left-pad", "beta", "9.9.9"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Zero(t, fake.getCalls, "no confirmation polling after a failed write")
}

func TestUnitFeedNpmDistTag_Update_MovesTheTag(t *testing.T) {
	fake := &feedPackageFakeClient{tags: map[string]string{"beta": "1.0.0"}}
	h := newFeedNpmDistTagHarness(fake)
	s := feedNpmDistTagSchema(t)
	prior := feedNpmDistTagModel("", "left-pad", "beta", "1.0.0")
	prior.ID = types.StringValue(feedPackageTestFeedID + "/beta/left-pad")
	plan := feedNpmDistTagModel("", "left-pad", "beta", "1.1.0")
	plan.ID = prior.ID

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: feedNpmDistTagPlan(t, plan), State: feedNpmDistTagState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []string{"beta=1.1.0"}, fake.setCalls)
	var got feedNpmPackageDistTagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "1.1.0", got.Version.ValueString())
}

func TestUnitFeedNpmDistTag_Read_OnlyAGoneTagOrPackageRemovesState(t *testing.T) {
	existing := feedNpmDistTagModel("", "left-pad", "beta", "1.0.0")
	existing.ID = types.StringValue(feedPackageTestFeedID + "/beta/left-pad")
	cases := map[string]struct {
		fake    *feedPackageFakeClient
		removed bool
		errored bool
		version string
	}{
		"tag present":          {fake: &feedPackageFakeClient{tags: map[string]string{"beta": "1.0.0"}}, version: "1.0.0"},
		"tag moved elsewhere":  {fake: &feedPackageFakeClient{tags: map[string]string{"beta": "3.0.0"}}, version: "3.0.0"},
		"tag absent":           {fake: &feedPackageFakeClient{tags: map[string]string{"latest": "1.0.0"}}, removed: true},
		"no tags at all":       {fake: &feedPackageFakeClient{}, removed: true},
		"package or feed 404":  {fake: &feedPackageFakeClient{getErr: feedNpmDistTagHTTPError(http.StatusNotFound)}, removed: true},
		"server error 500":     {fake: &feedPackageFakeClient{getErr: feedNpmDistTagHTTPError(http.StatusInternalServerError)}, errored: true},
		"unauthorized 401":     {fake: &feedPackageFakeClient{getErr: feedNpmDistTagHTTPError(http.StatusUnauthorized)}, errored: true},
		"transport failure":    {fake: &feedPackageFakeClient{getErr: errors.New("connection reset")}, errored: true},
		"forbidden 403":        {fake: &feedPackageFakeClient{getErr: feedNpmDistTagHTTPError(http.StatusForbidden)}, errored: true},
		"bad request is not 4": {fake: &feedPackageFakeClient{getErr: feedNpmDistTagHTTPError(http.StatusBadRequest)}, errored: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := newFeedNpmDistTagHarness(tc.fake).read(t, existing)
			assert.Equal(t, tc.errored, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.errored {
				return
			}
			assert.Equal(t, tc.removed, resp.State.Raw.IsNull())
			if !tc.removed {
				var got feedNpmPackageDistTagModel
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
				assert.Equal(t, tc.version, got.Version.ValueString())
			}
		})
	}
}

func TestUnitFeedNpmDistTag_Delete_RemovesTheTagAndToleratesAGoneOne(t *testing.T) {
	existing := feedNpmDistTagModel("", "@s/n", "beta", "1.0.0")
	run := func(fake *feedPackageFakeClient) *resource.DeleteResponse {
		resp := &resource.DeleteResponse{}
		newFeedNpmDistTagHarness(fake).r.Delete(context.Background(), resource.DeleteRequest{State: feedNpmDistTagState(t, existing)}, resp)
		return resp
	}
	fake := &feedPackageFakeClient{tags: map[string]string{"beta": "1.0.0"}}
	resp := run(fake)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"beta"}, fake.delCalls)
	assert.Empty(t, fake.tags)

	assert.False(t, run(&feedPackageFakeClient{delErr: feedNpmDistTagHTTPError(http.StatusNotFound)}).Diagnostics.HasError(), "already gone is fine")
	assert.True(t, run(&feedPackageFakeClient{delErr: feedNpmDistTagHTTPError(http.StatusInternalServerError)}).Diagnostics.HasError())
}

func TestUnitFeedNpmDistTag_ImportID(t *testing.T) {
	const feed, project = feedPackageTestFeedID, feedPackageTestProjectID
	good := map[string]feedNpmDistTagImportID{
		feed + "/beta/left-pad":                    {FeedID: feed, Tag: "beta", PackageName: "left-pad"},
		feed + "/beta/@scope/name":                 {FeedID: feed, Tag: "beta", PackageName: "@scope/name"},
		project + "/" + feed + "/next/left-pad":    {ProjectID: project, FeedID: feed, Tag: "next", PackageName: "left-pad"},
		project + "/" + feed + "/next/@scope/name": {ProjectID: project, FeedID: feed, Tag: "next", PackageName: "@scope/name"},
	}
	for id, want := range good {
		got, err := feedNpmDistTagParseImportID(id)
		require.NoError(t, err, id)
		assert.Equal(t, want, got, id)
	}
	for _, id := range []string{"", "left-pad", feed, feed + "/beta", "not-a-uuid/beta/left-pad", feed + "/beta/", project + "/" + feed + "/beta"} {
		_, err := feedNpmDistTagParseImportID(id)
		assert.Error(t, err, "%q must be refused", id)
	}
}

func TestUnitFeedNpmDistTag_Schema_ForceNewKeysAndTagValidation(t *testing.T) {
	s := feedNpmDistTagSchema(t)
	for _, name := range []string{"feed_id", "package_name", "tag"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Attributes["project_id"].IsOptional())
	assert.True(t, s.Attributes["version"].IsRequired())
	assert.True(t, s.Attributes["id"].IsComputed())

	tag, ok := s.Attributes["tag"].(rschema.StringAttribute)
	require.True(t, ok)
	assert.False(t, feedPackageRejects(tag.Validators, "beta"))
	assert.False(t, feedPackageRejects(tag.Validators, "v2-next"))
	assert.True(t, feedPackageRejects(tag.Validators, "has space"))
	assert.True(t, feedPackageRejects(tag.Validators, "a/b"))
	assert.True(t, feedPackageRejects(tag.Validators, ""))

	feedID, ok := s.Attributes["feed_id"].(rschema.StringAttribute)
	require.True(t, ok)
	assert.True(t, feedPackageRejects(feedID.Validators, "my-feed"))
}
