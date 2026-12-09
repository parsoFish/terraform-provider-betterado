//go:build all || adoption

package adoption_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

func TestAdoptionBagOf_aNamePresentWithThePlannedValueIsStillRecordedAsExisting(t *testing.T) {
	bag := adoption.BagOf([]string{"a", "b"}, map[string]string{"a": "planned", "other": "x"})
	require.NotNil(t, bag["a"])
	assert.Equal(t, "planned", *bag["a"])
	assert.Contains(t, bag, "b")
	assert.Nil(t, bag["b"], "a name the service did not hold is recorded as absent")
	assert.NotContains(t, bag, "other", "only managed names are recorded")
}

func TestAdoptionBagRestorable_splitsExistingFromAbsentAndSkipsUnrecorded(t *testing.T) {
	bag := adoption.BagOf([]string{"a", "b"}, map[string]string{"a": "1"})
	existing, absent := bag.Restorable([]string{"a", "b", "c"})
	assert.Equal(t, map[string]string{"a": "1"}, existing)
	assert.Equal(t, []string{"b"}, absent)
}

func TestAdoptionBagExtend_keepsTheFirstRecordOfAName(t *testing.T) {
	bag := adoption.BagOf([]string{"a"}, map[string]string{"a": "orig"})
	extended := bag.Extend([]string{"a", "n"}, map[string]string{"a": "overwritten", "n": "seen"})
	assert.Equal(t, "orig", *extended["a"])
	assert.Equal(t, "seen", *extended["n"])
	assert.NotContains(t, bag, "n", "the original bag is not changed")
}

func TestAdoptionBagSame(t *testing.T) {
	managed := []string{"a", "b"}
	bag := adoption.BagOf(managed, map[string]string{"a": "1"})
	live := func(m map[string]string) adoption.Bag { return adoption.BagOf(managed, m) }
	assert.True(t, bag.Same(live(map[string]string{"a": "1"}), managed))
	assert.False(t, bag.Same(live(map[string]string{"a": "2"}), managed))
	assert.False(t, bag.Same(live(map[string]string{"a": "1", "b": "leftover"}), managed))
	assert.False(t, bag.Same(live(map[string]string{}), managed))
}

func TestSpellings(t *testing.T) {
	got := adoption.Spellings([]string{"alpha", "beta", "gone"}, []string{"Alpha", "BETA", "Other"})
	require.Equal(t, map[string]string{"alpha": "Alpha", "beta": "BETA"}, got)
	assert.Equal(t, "Alpha", adoption.Spelling(got, "alpha"))
	assert.Equal(t, "gone", adoption.Spelling(got, "gone"))
}
