//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/cargo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// feedCargoYankFake is a cargo.Client whose index answers are scripted: each
// IsYanked call consumes the next answer, the last one repeating.
type feedCargoYankFake struct {
	answers []feedCargoYankAnswer
	calls   int
	actions []string // "yank" or "unyank"
	err     error    // returned by IsYanked
	actErr  error    // returned by Yank and Unyank
}

type feedCargoYankAnswer struct{ yanked, found bool }

func (f *feedCargoYankFake) GetUpstreamingBehavior(context.Context, cargo.PackageRef) (string, error) {
	return "", nil
}

func (f *feedCargoYankFake) SetUpstreamingBehavior(context.Context, cargo.PackageRef, string) error {
	return nil
}

func (f *feedCargoYankFake) Yank(context.Context, cargo.VersionRef) error {
	f.actions = append(f.actions, "yank")
	return f.actErr
}

func (f *feedCargoYankFake) Unyank(context.Context, cargo.VersionRef) error {
	f.actions = append(f.actions, "unyank")
	return f.actErr
}

func (f *feedCargoYankFake) IsYanked(context.Context, cargo.VersionRef) (bool, bool, error) {
	f.calls++
	if f.err != nil {
		return false, false, f.err
	}
	i := f.calls - 1
	if i >= len(f.answers) {
		i = len(f.answers) - 1
	}
	a := f.answers[i]
	return a.yanked, a.found, nil
}

func feedCargoYankTestResource(t *testing.T, fake *feedCargoYankFake) *feedCargoPackageVersionYankResource {
	t.Helper()
	fast, fastTimeout := feedCargoYankPollInterval, feedCargoYankPollTimeout
	feedCargoYankPollInterval, feedCargoYankPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { feedCargoYankPollInterval, feedCargoYankPollTimeout = fast, fastTimeout })
	return &feedCargoPackageVersionYankResource{client: &client.AggregatedClient{CargoClient: fake, Ctx: context.Background()}}
}

func feedCargoYankTestModel(yanked bool) feedCargoPackageVersionYankModel {
	return feedCargoPackageVersionYankModel{
		ID:             types.StringUnknown(),
		FeedID:         types.StringValue(feedViewTestFeedID.String()),
		ProjectID:      types.StringValue(feedViewTestProjectID.String()),
		PackageName:    types.StringValue("my-crate"),
		PackageVersion: types.StringValue("1.2.3"),
		Yanked:         types.BoolValue(yanked),
	}
}

func feedCargoYankTestState(yanked bool) feedCargoPackageVersionYankModel {
	m := feedCargoYankTestModel(yanked)
	m.ID = types.StringValue(feedViewTestProjectID.String() + "/" + feedViewTestFeedID.String() + "/my-crate/1.2.3")
	return m
}

func TestFeedCargoPackageVersionYankResource_Schema(t *testing.T) {
	s, _ := feedWP05Schema(t, NewFeedCargoPackageVersionYankResource())
	for _, name := range []string{"feed_id", "package_name", "package_version"} {
		assert.True(t, s.Schema.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Schema.Attributes["yanked"].IsOptional())
	assert.True(t, s.Schema.Attributes["yanked"].IsComputed())
	assert.True(t, feedCargoCrateName.MatchString("my-crate_2"))
	assert.False(t, feedCargoCrateName.MatchString("my crate"))
	assert.False(t, feedCargoCrateName.MatchString("a/b"))
}

// The version is listed unyanked, the registry accepts the yank, and the index
// lags one read behind before it shows the new flag.
func TestFeedCargoPackageVersionYankResource_Create_WaitsForIndex(t *testing.T) {
	fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{
		{found: true}, {found: true}, {found: true, yanked: true},
	}}
	resp := feedWP05Create(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"yank"}, fake.actions)

	var got feedCargoPackageVersionYankModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedViewTestProjectID.String()+"/"+feedViewTestFeedID.String()+"/my-crate/1.2.3", got.ID.ValueString())
	assert.True(t, got.Yanked.ValueBool())
}

// A version published a moment ago is not in the index yet: Create waits for it.
func TestFeedCargoPackageVersionYankResource_Create_WaitsForPublish(t *testing.T) {
	fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{}, {}, {found: true}, {found: true, yanked: true}}}
	resp := feedWP05Create(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"yank"}, fake.actions)
}

func TestFeedCargoPackageVersionYankResource_Create_Unyanked(t *testing.T) {
	fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true, yanked: true}, {found: true}}}
	resp := feedWP05Create(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(false))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"unyank"}, fake.actions)
}

func TestFeedCargoPackageVersionYankResource_Create_Errors(t *testing.T) {
	// A version that is never listed: the error says to publish it first, and nothing is yanked.
	fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{}}}
	resp := feedWP05Create(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(true))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "publish it to the feed first")
	assert.Empty(t, fake.actions)

	// The registry refuses the yank.
	fake = &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true}}, actErr: errors.New("boom")}
	resp = feedWP05Create(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(true))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	// The index never shows the flag.
	fake = &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true}}}
	resp = feedWP05Create(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(true))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still serves yanked=false")

	// A read error is returned, not read as "not listed".
	fake = &feedCargoYankFake{err: errors.New("index down")}
	resp = feedWP05Create(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(true))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "index down")
}

func TestFeedCargoPackageVersionYankResource_Read(t *testing.T) {
	t.Run("refreshes the flag", func(t *testing.T) {
		fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true}}}
		resp := feedWP05Read(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true))
		require.False(t, resp.Diagnostics.HasError())
		var got feedCargoPackageVersionYankModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.False(t, got.Yanked.ValueBool(), "someone un-yanked the version outside Terraform")
	})
	t.Run("a version no longer listed removes the resource", func(t *testing.T) {
		fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{}}}
		resp := feedWP05Read(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true))
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("an error is returned", func(t *testing.T) {
		fake := &feedCargoYankFake{err: errors.New("boom")}
		resp := feedWP05Read(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true))
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestFeedCargoPackageVersionYankResource_Update(t *testing.T) {
	fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true, yanked: true}, {found: true, yanked: true}, {found: true}}}
	resp := feedWP05Update(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(false), feedCargoYankTestState(true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"unyank"}, fake.actions)
	var got feedCargoPackageVersionYankModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Yanked.ValueBool())
}

// Create adopts the yank state the version has: it records it before writing.
func TestFeedCargoPackageVersionYankResource_Create_RecordsThePriorYankState(t *testing.T) {
	fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true, yanked: true}, {found: true, yanked: true}, {found: true}}}
	resp, store := feedAdoptionCreate(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(false))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found := feedAdoptionRecorded[bool](t, store)
	assert.True(t, found)
	assert.True(t, prior, "the version was yanked before Terraform managed it")
}

func TestFeedCargoPackageVersionYankResource_Create_KeepsStateAndRecordWhenTheIndexNeverShowsTheFlag(t *testing.T) {
	fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true}}}
	resp, store := feedAdoptionCreate(t, feedCargoYankTestResource(t, fake), feedCargoYankTestModel(true))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still serves yanked=false")
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	prior, found := feedAdoptionRecorded[bool](t, store)
	assert.True(t, found)
	assert.False(t, prior)
}

// Delete puts back the yank state the version had when the resource adopted it.
func TestFeedCargoPackageVersionYankResource_Delete(t *testing.T) {
	t.Run("a version that was not yanked is un-yanked and read back", func(t *testing.T) {
		fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true, yanked: true}, {found: true, yanked: true}, {found: true}}}
		resp := feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true), false)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, []string{"unyank"}, fake.actions)
		assert.GreaterOrEqual(t, fake.calls, 3, "the index is read until it shows the recorded flag")
	})
	t.Run("a version that was yanked is yanked again, not un-yanked", func(t *testing.T) {
		fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true}, {found: true}, {found: true, yanked: true}}}
		resp := feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true), true)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, []string{"yank"}, fake.actions)
	})
	t.Run("a version already in the recorded state is left alone", func(t *testing.T) {
		fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true}}}
		resp := feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(false), false)
		require.False(t, resp.Diagnostics.HasError())
		assert.Empty(t, fake.actions)
	})
	t.Run("an imported resource has no record and leaves the flag", func(t *testing.T) {
		fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true, yanked: true}}}
		resp := feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true), nil)
		require.False(t, resp.Diagnostics.HasError())
		assert.Empty(t, fake.actions)
		assert.Zero(t, fake.calls)
	})
	t.Run("a version or feed that is gone is not an error", func(t *testing.T) {
		for _, fake := range []*feedCargoYankFake{
			{answers: []feedCargoYankAnswer{{}}},
			{err: feedWP05NotFound()},
			{answers: []feedCargoYankAnswer{{found: true, yanked: true}}, actErr: feedWP05NotFound()},
		} {
			resp := feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true), false)
			assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		}
	})
	t.Run("a refused restore is reported with the API's message", func(t *testing.T) {
		fake := &feedCargoYankFake{err: errors.New("boom")}
		resp := feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true), false)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
		fake = &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true, yanked: true}}, actErr: errors.New("registry says no")}
		resp = feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true), false)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "registry says no")
	})
	t.Run("a flag the index never shows is an error naming the recorded value", func(t *testing.T) {
		fake := &feedCargoYankFake{answers: []feedCargoYankAnswer{{found: true, yanked: true}}}
		resp := feedAdoptionDelete(t, feedCargoYankTestResource(t, fake), feedCargoYankTestState(true), false)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
	})
}

func TestFeedCargoPackageVersionYankResource_ImportState(t *testing.T) {
	r := &feedCargoPackageVersionYankResource{}
	feed, project := feedViewTestFeedID.String(), feedViewTestProjectID.String()

	resp := feedWP05Import(t, r, feed+"/my-crate/1.2.3")
	require.False(t, resp.Diagnostics.HasError())
	var got feedCargoPackageVersionYankModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.ProjectID.IsNull())
	assert.Equal(t, "1.2.3", got.PackageVersion.ValueString())

	resp = feedWP05Import(t, r, project+"/"+feed+"/my-crate/1.2.3-rc.1")
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, project, got.ProjectID.ValueString())
	assert.Equal(t, "1.2.3-rc.1", got.PackageVersion.ValueString())

	for _, bad := range []string{"", "x", feed + "/x", "not-a-uuid/my-crate/1.0.0", feed + "/my-crate/ ", project + "/" + feed + "/a/b/c"} {
		assert.True(t, feedWP05Import(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}
