//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/packageupstreaming"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// feedUpstreamingFake is a packageupstreaming.Client with scripted reads.
type feedUpstreamingFake struct {
	reads    []string // answers of successive Gets; the last one repeats
	getErr   error
	setErr   error
	sets     []string
	gotArgs  []packageupstreaming.PackageArgs
	getCalls int
}

func (f *feedUpstreamingFake) Get(_ context.Context, args packageupstreaming.PackageArgs) (string, error) {
	f.gotArgs = append(f.gotArgs, args)
	f.getCalls++
	if f.getErr != nil {
		return "", f.getErr
	}
	i := f.getCalls - 1
	if i >= len(f.reads) {
		i = len(f.reads) - 1
	}
	return f.reads[i], nil
}

func (f *feedUpstreamingFake) Set(_ context.Context, args packageupstreaming.PackageArgs, behavior string) error {
	f.gotArgs = append(f.gotArgs, args)
	f.sets = append(f.sets, behavior)
	return f.setErr
}

func feedUpstreamingTestResource(t *testing.T, fake *feedUpstreamingFake) *feedPackageUpstreamingBehaviorResource {
	t.Helper()
	fast, fastTimeout := feedPackageUpstreamingPollInterval, feedPackageUpstreamingPollTimeout
	feedPackageUpstreamingPollInterval, feedPackageUpstreamingPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { feedPackageUpstreamingPollInterval, feedPackageUpstreamingPollTimeout = fast, fastTimeout })
	return &feedPackageUpstreamingBehaviorResource{client: &client.AggregatedClient{PackageUpstreamingClient: fake, Ctx: context.Background()}}
}

func feedUpstreamingTestModel(behavior string) feedPackageUpstreamingBehaviorModel {
	return feedPackageUpstreamingBehaviorModel{
		ID:                            types.StringUnknown(),
		FeedID:                        types.StringValue(feedViewTestFeedID.String()),
		ProjectID:                     types.StringValue(feedViewTestProjectID.String()),
		Protocol:                      types.StringValue("npm"),
		PackageName:                   types.StringValue("@scope/name"),
		VersionsFromExternalUpstreams: types.StringValue(behavior),
	}
}

func feedUpstreamingTestState(behavior string) feedPackageUpstreamingBehaviorModel {
	m := feedUpstreamingTestModel(behavior)
	m.ID = types.StringValue(feedViewTestProjectID.String() + "/" + feedViewTestFeedID.String() + "/npm/@scope/name")
	return m
}

func TestFeedPackageUpstreamingBehaviorResource_Schema(t *testing.T) {
	s, _ := feedWP05Schema(t, NewFeedPackageUpstreamingBehaviorResource())
	for _, name := range []string{"feed_id", "protocol", "package_name", "versions_from_external_upstreams"} {
		assert.True(t, s.Schema.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Schema.Attributes["project_id"].IsOptional())
	assert.True(t, s.Schema.Attributes["id"].IsComputed())
	assert.ElementsMatch(t, []string{"npm", "nuget", "maven", "pypi", "cargo"}, feedPackageUpstreamingProtocols())
}

// The write is acknowledged, then one stale read answers the old value: Create
// waits for the served value to match and records it.
func TestFeedPackageUpstreamingBehaviorResource_Create_WaitsForStaleRead(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"auto", "auto", "allowExternalVersions"}}
	r := feedUpstreamingTestResource(t, fake)

	resp := feedWP05Create(t, r, feedUpstreamingTestModel("allowExternalVersions"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []string{"allowExternalVersions"}, fake.sets)
	assert.Equal(t, 5, fake.getCalls, "it read until the new value was served on three reads in a row")
	assert.Equal(t, packageupstreaming.ProtocolNpm, fake.gotArgs[0].Protocol)
	assert.Equal(t, feedViewTestProjectID.String(), fake.gotArgs[0].Project)

	var got feedPackageUpstreamingBehaviorModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedViewTestProjectID.String()+"/"+feedViewTestFeedID.String()+"/npm/@scope/name", got.ID.ValueString())
	assert.Equal(t, "allowExternalVersions", got.VersionsFromExternalUpstreams.ValueString())
}

func TestFeedPackageUpstreamingBehaviorResource_Create_TimeoutAndErrors(t *testing.T) {
	// The service keeps serving the old value: a clear error, not a state that disagrees with the plan.
	fake := &feedUpstreamingFake{reads: []string{"auto"}}
	resp := feedWP05Create(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestModel("allowExternalVersions"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `still serves "auto"`)

	fake = &feedUpstreamingFake{reads: []string{"auto"}, setErr: errors.New("boom")}
	resp = feedWP05Create(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestModel("allowExternalVersions"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.Equal(t, 1, fake.getCalls, "only the value to adopt is read; nothing is read after a failed write")

	// A package name the protocol cannot have is refused before any call.
	fake = &feedUpstreamingFake{reads: []string{"auto"}}
	bad := feedUpstreamingTestModel("auto")
	bad.Protocol = types.StringValue("maven")
	bad.PackageName = types.StringValue("no-colon")
	resp = feedWP05Create(t, feedUpstreamingTestResource(t, fake), bad)
	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, fake.sets)
}

func TestFeedPackageUpstreamingBehaviorResource_Read(t *testing.T) {
	t.Run("refreshes drift", func(t *testing.T) {
		fake := &feedUpstreamingFake{reads: []string{"auto"}}
		resp := feedWP05Read(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("allowExternalVersions"))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got feedPackageUpstreamingBehaviorModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "auto", got.VersionsFromExternalUpstreams.ValueString())
	})
	t.Run("a 404 removes the resource", func(t *testing.T) {
		fake := &feedUpstreamingFake{getErr: feedWP05NotFound()}
		resp := feedWP05Read(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("auto"))
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned", func(t *testing.T) {
		fake := &feedUpstreamingFake{getErr: errors.New("boom")}
		resp := feedWP05Read(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("auto"))
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestFeedPackageUpstreamingBehaviorResource_Update(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"allowExternalVersions", "auto"}}
	r := feedUpstreamingTestResource(t, fake)
	resp := feedWP05Update(t, r, feedUpstreamingTestState("auto"), feedUpstreamingTestState("allowExternalVersions"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"auto"}, fake.sets)
	var got feedPackageUpstreamingBehaviorModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "auto", got.VersionsFromExternalUpstreams.ValueString())
}

// Create adopts the behaviour the package has: it records it before writing.
func TestFeedPackageUpstreamingBehaviorResource_Create_RecordsThePriorBehaviour(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"blockExternalVersions", "blockExternalVersions", "allowExternalVersions"}}
	resp, store := feedAdoptionCreate(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestModel("allowExternalVersions"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found := feedAdoptionRecorded[string](t, store)
	assert.True(t, found)
	assert.Equal(t, "blockExternalVersions", prior)
}

// A write the service accepts but never serves must not lose the record: the
// state is saved, so Terraform tracks the resource and destroy can restore it.
func TestFeedPackageUpstreamingBehaviorResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"blockExternalVersions"}}
	resp, store := feedAdoptionCreate(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestModel("allowExternalVersions"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still serves")
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	prior, found := feedAdoptionRecorded[string](t, store)
	assert.True(t, found)
	assert.Equal(t, "blockExternalVersions", prior)
}

func TestFeedPackageUpstreamingBehaviorResource_Create_ReadErrorBeforeWriteWritesNothing(t *testing.T) {
	fake := &feedUpstreamingFake{getErr: errors.New("index down")}
	resp, _ := feedAdoptionCreate(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestModel("allowExternalVersions"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "index down")
	assert.Empty(t, fake.sets)
}

// Delete puts back the behaviour the package had when the resource adopted it.
func TestFeedPackageUpstreamingBehaviorResource_Delete_RestoresTheRecordedBehaviour(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"blockExternalVersions"}}
	resp := feedAdoptionDelete(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("allowExternalVersions"), "blockExternalVersions")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"blockExternalVersions"}, fake.sets)
	assert.GreaterOrEqual(t, fake.getCalls, 1, "the restored value is read back")
}

func TestFeedPackageUpstreamingBehaviorResource_Delete_WaitsForTheReadBack(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"allowExternalVersions", "allowExternalVersions", "blockExternalVersions"}}
	resp := feedAdoptionDelete(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("allowExternalVersions"), "blockExternalVersions")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, fake.getCalls)
}

func TestFeedPackageUpstreamingBehaviorResource_Delete_ReportsARefusedRestore(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"auto"}, setErr: errors.New("boom: package is locked")}
	resp := feedAdoptionDelete(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("allowExternalVersions"), "blockExternalVersions")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom: package is locked")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "upstreaming behaviour")
}

func TestFeedPackageUpstreamingBehaviorResource_Delete_ReportsAValueTheServiceDoesNotTakeBack(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"allowExternalVersions"}}
	resp := feedAdoptionDelete(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("allowExternalVersions"), "blockExternalVersions")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "blockExternalVersions")
}

func TestFeedPackageUpstreamingBehaviorResource_Delete_AGoneFeedLeavesNothingToRestore(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"auto"}, setErr: feedWP05NotFound()}
	resp := feedAdoptionDelete(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("allowExternalVersions"), "blockExternalVersions")
	assert.False(t, resp.Diagnostics.HasError(), "a feed that is already gone leaves nothing to restore")
}

// An imported resource has no record: destroy leaves the behaviour as it is.
func TestFeedPackageUpstreamingBehaviorResource_Delete_ImportedLeavesTheBehaviour(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"allowExternalVersions"}}
	resp := feedAdoptionDelete(t, feedUpstreamingTestResource(t, fake), feedUpstreamingTestState("allowExternalVersions"), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.sets)
	assert.Zero(t, fake.getCalls)
}

func TestFeedPackageUpstreamingParseID(t *testing.T) {
	feed, project := feedViewTestFeedID.String(), feedViewTestProjectID.String()

	m, err := feedPackageUpstreamingParseID(feed + "/nuget/Some.Package")
	require.NoError(t, err)
	assert.True(t, m.ProjectID.IsNull())
	assert.Equal(t, "nuget", m.Protocol.ValueString())
	assert.Equal(t, "Some.Package", m.PackageName.ValueString())

	m, err = feedPackageUpstreamingParseID(project + "/" + feed + "/npm/@scope/name")
	require.NoError(t, err)
	assert.Equal(t, project, m.ProjectID.ValueString())
	assert.Equal(t, feed, m.FeedID.ValueString())
	assert.Equal(t, "@scope/name", m.PackageName.ValueString(), "the scope slash stays in the package name")

	m, err = feedPackageUpstreamingParseID(feed + "/npm/@scope/name")
	require.NoError(t, err)
	assert.True(t, m.ProjectID.IsNull(), "a feed id first is not a project")
	assert.Equal(t, "@scope/name", m.PackageName.ValueString())

	for _, bad := range []string{"", "x", feed + "/npm", "not-a-uuid/npm/x", feed + "/rubygems/x", feed + "/npm/ "} {
		_, err := feedPackageUpstreamingParseID(bad)
		assert.Error(t, err, "id %q", bad)
	}

	r := &feedPackageUpstreamingBehaviorResource{}
	assert.False(t, feedWP05Import(t, r, feed+"/cargo/serde").Diagnostics.HasError())
	assert.True(t, feedWP05Import(t, r, "junk").Diagnostics.HasError())
}
