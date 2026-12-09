//go:build all || feed

package feed

import (
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── listing ───────────────────────────────────────────────────────────────────

func feedAdoptionListingState(listed bool) feedPackageVersionListingModel {
	m := feedPackageListingModelOf(feedPackageTestProjectID, listed)
	m.ID = types.StringValue("x")
	return m
}

// A version that was already unlisted is recorded as unlisted.
func TestUnitFeedPackageVersionListing_Create_recordsThePriorListing(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.listed = feedPackageTestBoolPtr(false)

	resp, store := feedAdoptionCreate(t, h.r, feedPackageListingModelOf("", true))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found := feedAdoptionRecorded[bool](t, store)
	assert.True(t, found)
	assert.False(t, prior)
}

// A version the service reports no flag for was never unlisted: it is listed.
func TestUnitFeedPackageVersionListing_Create_recordsAnUnflaggedVersionAsListed(t *testing.T) {
	h := newFeedPackageListingHarness(t)

	_, store := feedAdoptionCreate(t, h.r, feedPackageListingModelOf("", false))

	prior, found := feedAdoptionRecorded[bool](t, store)
	assert.True(t, found)
	assert.True(t, prior)
}

func TestUnitFeedPackageVersionListing_Create_keepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.listed, h.fake.staleReads = feedPackageTestBoolPtr(true), 1<<30

	resp, store := feedAdoptionCreate(t, h.r, feedPackageListingModelOf("", false))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	prior, found := feedAdoptionRecorded[bool](t, store)
	assert.True(t, found)
	assert.True(t, prior)
}

func TestUnitFeedPackageVersionListing_Create_aMissingVersionWritesNothing(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.getErr = feedPackageTestHTTPError(http.StatusNotFound)

	resp, _ := feedAdoptionCreate(t, h.r, feedPackageListingModelOf("", false))

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Package version not found", resp.Diagnostics.Errors()[0].Summary())
	assert.Empty(t, h.fake.listedSets)
}

func TestUnitFeedPackageVersionListing_Delete_restoresARecordedUnlisting(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.listed, h.fake.staleReads = feedPackageTestBoolPtr(true), 2

	resp := feedAdoptionDelete(t, h.r, feedAdoptionListingState(true), false)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []bool{false}, h.fake.listedSets, "a version that was unlisted is not force-listed")
	require.NotNil(t, h.fake.listed)
	assert.False(t, *h.fake.listed, "destroy waited for the read-back to show the recorded value")
}

func TestUnitFeedPackageVersionListing_Delete_reportsARefusedRestore(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.setErr = errors.New("boom: feed is read only")

	resp := feedAdoptionDelete(t, h.r, feedAdoptionListingState(true), false)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom: feed is read only")
}

func TestUnitFeedPackageVersionListing_Delete_reportsAValueTheServiceDoesNotTakeBack(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.listed, h.fake.staleReads = feedPackageTestBoolPtr(true), 1<<30

	resp := feedAdoptionDelete(t, h.r, feedAdoptionListingState(true), false)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestUnitFeedPackageVersionListing_Delete_importedLeavesTheListing(t *testing.T) {
	h := newFeedPackageListingHarness(t)
	h.fake.listed = feedPackageTestBoolPtr(false)

	resp := feedAdoptionDelete(t, h.r, feedAdoptionListingState(false), nil)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, h.fake.listedSets)
}

// ── deprecation ───────────────────────────────────────────────────────────────

func feedAdoptionDeprecationState(message string) feedPackageVersionDeprecationModel {
	m := feedPackageDeprecationModelOf("", "left-pad", message)
	m.ID = types.StringValue("x")
	return m
}

func TestUnitFeedPackageVersionDeprecation_Create_recordsThePriorMessage(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.message = "use another package"

	resp, store := feedAdoptionCreate(t, h.r, feedPackageDeprecationModelOf("", "left-pad", "use right-pad"))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found := feedAdoptionRecorded[string](t, store)
	assert.True(t, found)
	assert.Equal(t, "use another package", prior)
}

// A version that was not deprecated records the empty message, which is a
// record like any other.
func TestUnitFeedPackageVersionDeprecation_Create_recordsNoDeprecation(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)

	_, store := feedAdoptionCreate(t, h.r, feedPackageDeprecationModelOf("", "left-pad", "use right-pad"))

	prior, found := feedAdoptionRecorded[string](t, store)
	assert.True(t, found, "an empty record is still a record")
	assert.Empty(t, prior)
}

func TestUnitFeedPackageVersionDeprecation_Create_keepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.message, h.fake.staleReads = "old", 1<<30

	resp, store := feedAdoptionCreate(t, h.r, feedPackageDeprecationModelOf("", "left-pad", "new"))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	prior, _ := feedAdoptionRecorded[string](t, store)
	assert.Equal(t, "old", prior)
}

func TestUnitFeedPackageVersionDeprecation_Create_aMissingVersionWritesNothing(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.getErr = feedPackageTestHTTPError(http.StatusNotFound)

	resp, _ := feedAdoptionCreate(t, h.r, feedPackageDeprecationModelOf("", "left-pad", "x"))

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Package version not found", resp.Diagnostics.Errors()[0].Summary())
	assert.Empty(t, h.fake.sets)
}

func TestUnitFeedPackageVersionDeprecation_Delete_restoresTheRecordedMessage(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.message, h.fake.staleReads = "new", 2

	resp := feedAdoptionDelete(t, h.r, feedAdoptionDeprecationState("new"), "use another package")

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"use another package"}, h.fake.sets, "the earlier deprecation is not wiped")
	assert.Equal(t, "use another package", h.fake.message, "destroy waited for the read-back")
}

func TestUnitFeedPackageVersionDeprecation_Delete_reportsARefusedRestore(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.setErr = errors.New("boom: not allowed")

	resp := feedAdoptionDelete(t, h.r, feedAdoptionDeprecationState("new"), "old")

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom: not allowed")
}

func TestUnitFeedPackageVersionDeprecation_Delete_reportsAValueTheServiceDoesNotTakeBack(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.message, h.fake.staleReads = "new", 1<<30

	resp := feedAdoptionDelete(t, h.r, feedAdoptionDeprecationState("new"), "old")

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestUnitFeedPackageVersionDeprecation_Delete_importedLeavesTheMessage(t *testing.T) {
	h := newFeedPackageDeprecationHarness(t)
	h.fake.message = "new"

	resp := feedAdoptionDelete(t, h.r, feedAdoptionDeprecationState("new"), nil)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, h.fake.sets)
}
