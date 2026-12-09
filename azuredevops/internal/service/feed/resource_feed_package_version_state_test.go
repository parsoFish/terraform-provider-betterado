//go:build all || feed

package feed

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackagestate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// feedPackageStateFake is a feedpackagestate.Client over one package version.
// A write takes effect only after staleReads reads, the way the service answers
// a write before a read reflects it.
type feedPackageStateFake struct {
	message    string
	listed     *bool
	staleReads int
	pending    int
	setErr     error
	getErr     error
	sets       []string
	listedSets []bool
	lastRef    feedpackagestate.VersionRef
	nextMsg    string
	nextListed *bool
}

func (f *feedPackageStateFake) SetNpmDeprecation(_ context.Context, ref feedpackagestate.VersionRef, message string) error {
	f.lastRef = ref
	f.sets = append(f.sets, message)
	if f.setErr != nil {
		return f.setErr
	}
	f.nextMsg, f.pending = message, f.staleReads
	if f.staleReads == 0 {
		f.message = message
	}
	return nil
}

func (f *feedPackageStateFake) GetNpmDeprecation(_ context.Context, ref feedpackagestate.VersionRef) (string, error) {
	f.lastRef = ref
	if f.getErr != nil {
		return "", f.getErr
	}
	if f.pending > 0 {
		f.pending--
		if f.pending == 0 {
			f.message = f.nextMsg
		}
		return f.message, nil
	}
	return f.message, nil
}

func (f *feedPackageStateFake) SetNuGetListed(_ context.Context, ref feedpackagestate.VersionRef, listed bool) error {
	f.lastRef = ref
	f.listedSets = append(f.listedSets, listed)
	if f.setErr != nil {
		return f.setErr
	}
	f.nextListed, f.pending = &listed, f.staleReads
	if f.staleReads == 0 {
		f.listed = &listed
	}
	return nil
}

func (f *feedPackageStateFake) GetNuGetListed(_ context.Context, ref feedpackagestate.VersionRef) (*bool, error) {
	f.lastRef = ref
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.pending > 0 {
		f.pending--
		if f.pending == 0 {
			f.listed = f.nextListed
		}
	}
	return f.listed, nil
}

func feedPackageTestHTTPError(status int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String("status")}
}

func feedPackageTestFastPoll(t *testing.T) {
	t.Helper()
	oldInterval, oldTimeout := feedPackageStatePollInterval, feedPackageStatePollTimeout
	feedPackageStatePollInterval, feedPackageStatePollTimeout = time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { feedPackageStatePollInterval, feedPackageStatePollTimeout = oldInterval, oldTimeout })
}

func feedPackageTestBoolPtr(b bool) *bool { return &b }

// ── deprecation ───────────────────────────────────────────────────────────────

type feedPackageDeprecationHarness struct {
	r    *feedPackageVersionDeprecationResource
	fake *feedPackageStateFake
	sch  resource.SchemaResponse
}

func newFeedPackageDeprecationHarness(t *testing.T) feedPackageDeprecationHarness {
	t.Helper()
	feedPackageTestFastPoll(t)
	fake := &feedPackageStateFake{}
	r := NewFeedPackageVersionDeprecationResource().(*feedPackageVersionDeprecationResource)
	r.client = &client.AggregatedClient{FeedPackageStateClient: fake, Ctx: context.Background()}
	var sch resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	return feedPackageDeprecationHarness{r: r, fake: fake, sch: sch}
}

func feedPackageDeprecationModelOf(project, name, message string) feedPackageVersionDeprecationModel {
	m := feedPackageVersionDeprecationModel{
		ID:               types.StringUnknown(),
		FeedID:           types.StringValue(feedPackageTestFeedID),
		ProjectID:        types.StringNull(),
		PackageName:      types.StringValue(name),
		PackageVersion:   types.StringValue("1.2.3"),
		DeprecateMessage: types.StringValue(message),
	}
	if project != "" {
		m.ProjectID = types.StringValue(project)
	}
	return m
}

func (h feedPackageDeprecationHarness) object(t *testing.T, m feedPackageVersionDeprecationModel) tftypes.Value {
	t.Helper()
	st := tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st.Raw
}

func (h feedPackageDeprecationHarness) create(t *testing.T, m feedPackageVersionDeprecationModel) (*resource.CreateResponse, feedPackageVersionDeprecationModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}}
	feedAdoptionInitPrivate(t, resp)
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.sch.Schema, Raw: h.object(t, m)}}, resp)
	var got feedPackageVersionDeprecationModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitFeedPackageVersionDeprecation_Schema(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	assert.False(t, h.sch.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"feed_id", "package_name", "package_version", "deprecate_message"} {
		assert.True(t, h.sch.Schema.Attributes[name].IsRequired(), name)
	}
	assert.True(t, h.sch.Schema.Attributes["project_id"].IsOptional())
}

func TestUnitFeedPackageVersionDeprecation_Create_waitsForStaleRead(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.message, h.fake.staleReads = "old", 3

	resp, got := h.create(t, feedPackageDeprecationModelOf(feedPackageTestProjectID, "@acme/left-pad", "use right-pad"))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"use right-pad"}, h.fake.sets)
	assert.Equal(t, "use right-pad", h.fake.message, "the create returned only once the read reflected the write")
	assert.Equal(t, feedPackageTestProjectID+"/"+feedPackageTestFeedID+"/@acme/left-pad/1.2.3", got.ID.ValueString())
	assert.Equal(t, "use right-pad", got.DeprecateMessage.ValueString())
	assert.Equal(t, feedPackageTestProjectID, h.fake.lastRef.Project)
}

func TestUnitFeedPackageVersionDeprecation_Create_timesOutWhenReadNeverReflects(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.staleReads = 1 << 30

	resp, _ := h.create(t, feedPackageDeprecationModelOf("", "left-pad", "x"))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestUnitFeedPackageVersionDeprecation_Create_errors(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.setErr = feedPackageTestHTTPError(http.StatusNotFound)
	resp, _ := h.create(t, feedPackageDeprecationModelOf("", "left-pad", "x"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Package version not found", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "npm publish")

	h.fake.setErr = errors.New("boom")
	resp, _ = h.create(t, feedPackageDeprecationModelOf("", "left-pad", "x"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	h.fake.setErr, h.fake.getErr = nil, errors.New("read boom")
	resp, _ = h.create(t, feedPackageDeprecationModelOf("", "left-pad", "x"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "read boom")
}

func TestUnitFeedPackageVersionDeprecation_Create_withoutClient(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.r.client = nil
	resp, _ := h.create(t, feedPackageDeprecationModelOf("", "left-pad", "x"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
}

func (h feedPackageDeprecationHarness) read(t *testing.T, m feedPackageVersionDeprecationModel) (*resource.ReadResponse, feedPackageVersionDeprecationModel) {
	t.Helper()
	raw := h.object(t, m)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: raw}}
	h.r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: h.sch.Schema, Raw: raw}}, resp)
	var got feedPackageVersionDeprecationModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitFeedPackageVersionDeprecation_Read(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	stored := feedPackageDeprecationModelOf("", "left-pad", "old message")
	stored.ID = types.StringValue("x")

	h.fake.message = "changed outside terraform"
	resp, got := h.read(t, stored)
	require.False(t, resp.Diagnostics.HasError())
	assert.Equal(t, "changed outside terraform", got.DeprecateMessage.ValueString(), "drift is read back")

	h.fake.message = ""
	resp, _ = h.read(t, stored)
	assert.True(t, resp.State.Raw.IsNull(), "a version that is no longer deprecated removes the resource")

	h.fake.getErr = feedPackageTestHTTPError(http.StatusNotFound)
	resp, _ = h.read(t, stored)
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource")

	h.fake.getErr = feedPackageTestHTTPError(http.StatusInternalServerError)
	resp, _ = h.read(t, stored)
	require.True(t, resp.Diagnostics.HasError(), "any other error is returned, not treated as gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestUnitFeedPackageVersionDeprecation_Update_waitsForStaleRead(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.message, h.fake.staleReads = "old", 2
	stored := feedPackageDeprecationModelOf("", "left-pad", "old")
	stored.ID = types.StringValue("x")
	plan := feedPackageDeprecationModelOf("", "left-pad", "new")
	plan.ID = types.StringValue("x")

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)}}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.sch.Schema, Raw: h.object(t, plan)},
		State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new", h.fake.message)
	var got feedPackageVersionDeprecationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new", got.DeprecateMessage.ValueString())
}

func TestUnitFeedPackageVersionDeprecation_Delete(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	stored := feedPackageDeprecationModelOf("", "left-pad", "msg")
	stored.ID = types.StringValue("x")
	del := func() *resource.DeleteResponse {
		resp := &resource.DeleteResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)}}
		req := resource.DeleteRequest{State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)}}
		// The version had no deprecation when the resource adopted it.
		require.False(t, feedAdoptionInitPrivate(t, &req).SetKey(context.Background(), feedAdoptionPriorKey, []byte(`""`)).HasError())
		h.r.Delete(context.Background(), req, resp)
		return resp
	}

	h.fake.message, h.fake.staleReads = "msg", 2
	resp := del()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{""}, h.fake.sets, "an empty message removes the deprecation")
	assert.Empty(t, h.fake.message, "destroy waited for the read to show no deprecation")

	h.fake.setErr = feedPackageTestHTTPError(http.StatusNotFound)
	assert.False(t, del().Diagnostics.HasError(), "a version or feed that is already gone is not an error")

	h.fake.setErr = errors.New("boom")
	assert.True(t, del().Diagnostics.HasError())

	h.fake.setErr, h.fake.getErr = nil, feedPackageTestHTTPError(http.StatusNotFound)
	assert.False(t, del().Diagnostics.HasError(), "a 404 while waiting means the feed is gone")

	h.fake.getErr = nil
	h.fake.message, h.fake.staleReads = "msg", 1<<30
	assert.True(t, del().Diagnostics.HasError(), "a deprecation that never clears times out")
}

func TestUnitFeedPackageVersionDeprecation_ImportState(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	for id, want := range map[string]feedpackagestate.VersionRef{
		feedPackageTestFeedID + "/left-pad/1.2.3":                                  {FeedID: feedPackageTestFeedID, PackageName: "left-pad", Version: "1.2.3"},
		feedPackageTestFeedID + "/@acme/left-pad/1.2.3":                            {FeedID: feedPackageTestFeedID, PackageName: "@acme/left-pad", Version: "1.2.3"},
		feedPackageTestProjectID + "/" + feedPackageTestFeedID + "/left-pad/1.2.3": {Project: feedPackageTestProjectID, FeedID: feedPackageTestFeedID, PackageName: "left-pad", Version: "1.2.3"},
		feedPackageTestProjectID + "/" + feedPackageTestFeedID + "/@acme/left-pad/1.2.3": {
			Project: feedPackageTestProjectID, FeedID: feedPackageTestFeedID, PackageName: "@acme/left-pad", Version: "1.2.3",
		},
	} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}}
		h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		require.False(t, resp.Diagnostics.HasError(), id)
		var got feedPackageVersionDeprecationModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, want, got.ref(), id)
		assert.Equal(t, id, got.ID.ValueString())
		assert.Equal(t, want.Project == "", got.ProjectID.IsNull(), "an organisation-scoped feed has a null project_id")
	}

	for _, bad := range []string{"", "left-pad", "a/b", "not-a-uuid/left-pad/1.0.0"} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}}
		h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q", bad)
	}
}

func TestUnitFeedPackageVersionDeprecation_ValidateConfig(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	for name, wantErr := range map[string]bool{"left-pad": false, "@acme/left-pad": false, "@acme": true, "@/x": true, "@a/b/c": true} {
		m := feedPackageDeprecationModelOf("", name, "x")
		resp := &resource.ValidateConfigResponse{}
		h.r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: h.sch.Schema, Raw: h.object(t, m)}}, resp)
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), name)
	}
}

// ── listing ───────────────────────────────────────────────────────────────────

type feedPackageListingHarness struct {
	r    *feedPackageVersionListingResource
	fake *feedPackageStateFake
	sch  resource.SchemaResponse
}

func newFeedPackageListingHarness(t *testing.T) feedPackageListingHarness {
	t.Helper()
	feedPackageTestFastPoll(t)
	fake := &feedPackageStateFake{}
	r := NewFeedPackageVersionListingResource().(*feedPackageVersionListingResource)
	r.client = &client.AggregatedClient{FeedPackageStateClient: fake, Ctx: context.Background()}
	var sch resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	return feedPackageListingHarness{r: r, fake: fake, sch: sch}
}

func feedPackageListingModelOf(project string, listed bool) feedPackageVersionListingModel {
	m := feedPackageVersionListingModel{
		ID:             types.StringUnknown(),
		FeedID:         types.StringValue(feedPackageTestFeedID),
		ProjectID:      types.StringNull(),
		PackageName:    types.StringValue("Acme.Lib"),
		PackageVersion: types.StringValue("1.2.3"),
		Listed:         types.BoolValue(listed),
	}
	if project != "" {
		m.ProjectID = types.StringValue(project)
	}
	return m
}

func (h feedPackageListingHarness) object(t *testing.T, m feedPackageVersionListingModel) tftypes.Value {
	t.Helper()
	st := tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st.Raw
}

func TestUnitFeedPackageVersionListing_Schema(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	assert.False(t, h.sch.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"feed_id", "package_name", "package_version", "listed"} {
		assert.True(t, h.sch.Schema.Attributes[name].IsRequired(), name)
	}
}

func TestUnitFeedPackageVersionListing_Create_waitsForStaleRead(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.listed, h.fake.staleReads = feedPackageTestBoolPtr(true), 3

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}}
	feedAdoptionInitPrivate(t, resp)
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.sch.Schema, Raw: h.object(t, feedPackageListingModelOf("", false))}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []bool{false}, h.fake.listedSets)
	require.NotNil(t, h.fake.listed)
	assert.False(t, *h.fake.listed, "the create returned only once the read reflected the write")
	var got feedPackageVersionListingModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedPackageTestFeedID+"/Acme.Lib/1.2.3", got.ID.ValueString())
	assert.False(t, got.Listed.ValueBool())
}

func TestUnitFeedPackageVersionListing_Create_errors(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	run := func() *resource.CreateResponse {
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}}
		feedAdoptionInitPrivate(t, resp)
		h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.sch.Schema, Raw: h.object(t, feedPackageListingModelOf("", false))}}, resp)
		return resp
	}

	h.fake.setErr = feedPackageTestHTTPError(http.StatusNotFound)
	resp := run()
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Package version not found", resp.Diagnostics.Errors()[0].Summary())

	h.fake.setErr = errors.New("boom")
	assert.True(t, run().Diagnostics.HasError())

	h.fake.setErr = nil
	h.fake.staleReads = 1 << 30
	h.fake.listed = feedPackageTestBoolPtr(true)
	resp = run()
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func (h feedPackageListingHarness) read(t *testing.T, m feedPackageVersionListingModel) (*resource.ReadResponse, feedPackageVersionListingModel) {
	t.Helper()
	raw := h.object(t, m)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: raw}}
	h.r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: h.sch.Schema, Raw: raw}}, resp)
	var got feedPackageVersionListingModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitFeedPackageVersionListing_Read(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	stored := feedPackageListingModelOf("", true)
	stored.ID = types.StringValue("x")

	h.fake.listed = feedPackageTestBoolPtr(false)
	resp, got := h.read(t, stored)
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, got.Listed.ValueBool(), "drift is read back")

	h.fake.listed = nil
	_, got = h.read(t, stored)
	assert.True(t, got.Listed.ValueBool(), "an unspecified flag is a listed version")

	h.fake.getErr = feedPackageTestHTTPError(http.StatusNotFound)
	resp, _ = h.read(t, stored)
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource")

	h.fake.getErr = feedPackageTestHTTPError(http.StatusInternalServerError)
	resp, _ = h.read(t, stored)
	assert.True(t, resp.Diagnostics.HasError(), "any other error is returned, not treated as gone")
}

func TestUnitFeedPackageVersionListing_Update_waitsForStaleRead(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.listed, h.fake.staleReads = feedPackageTestBoolPtr(false), 2
	stored := feedPackageListingModelOf("", false)
	stored.ID = types.StringValue("x")
	plan := feedPackageListingModelOf("", true)
	plan.ID = types.StringValue("x")

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)}}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.sch.Schema, Raw: h.object(t, plan)},
		State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, h.fake.listed)
	assert.True(t, *h.fake.listed)
}

func TestUnitFeedPackageVersionListing_Delete_listsAgain(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	stored := feedPackageListingModelOf(feedPackageTestProjectID, false)
	stored.ID = types.StringValue("x")
	del := func() *resource.DeleteResponse {
		resp := &resource.DeleteResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)}}
		req := resource.DeleteRequest{State: tfsdk.State{Schema: h.sch.Schema, Raw: h.object(t, stored)}}
		// The version was listed when the resource adopted it.
		require.False(t, feedAdoptionInitPrivate(t, &req).SetKey(context.Background(), feedAdoptionPriorKey, []byte(`true`)).HasError())
		h.r.Delete(context.Background(), req, resp)
		return resp
	}

	require.False(t, del().Diagnostics.HasError())
	assert.Equal(t, []bool{true}, h.fake.listedSets)
	assert.Equal(t, feedPackageTestProjectID, h.fake.lastRef.Project)

	h.fake.setErr = feedPackageTestHTTPError(http.StatusNotFound)
	assert.False(t, del().Diagnostics.HasError(), "a version or feed that is already gone is not an error")

	h.fake.setErr = errors.New("boom")
	assert.True(t, del().Diagnostics.HasError())
}

func TestUnitFeedPackageVersionListing_ImportState(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	id := feedPackageTestProjectID + "/" + feedPackageTestFeedID + "/Acme.Lib/1.2.3"
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}}
	h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	require.False(t, resp.Diagnostics.HasError())
	var got feedPackageVersionListingModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedPackageTestProjectID, got.ProjectID.ValueString())
	assert.Equal(t, "Acme.Lib", got.PackageName.ValueString())
	assert.True(t, got.Listed.IsNull(), "listed is read after the import")

	resp = &resource.ImportStateResponse{State: tfsdk.State{Schema: h.sch.Schema, Raw: tftypes.NewValue(h.sch.Schema.Type().TerraformType(context.Background()), nil)}}
	h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: "nonsense"}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitFeedPackageStatePoll_honoursContext(t *testing.T) {
	feedPackageTestFastPoll(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := feedPackageStatePoll(ctx, "something", func() (bool, error) { return false, nil })
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}
