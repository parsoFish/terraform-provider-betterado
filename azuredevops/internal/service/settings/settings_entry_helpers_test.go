//go:build all || settings

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsEntryValidateKey(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"Flag", "Contoso/Reports/Layout", "a.b_c~d-e/f", "Features2/x"} {
		assert.Empty(t, settingsEntryValidateKey(key), key)
	}
	for _, key := range []string{
		"", "/Flag", "Flag/", "A//B", "A B", "A/B?x=1", "A/B#c", `A\B`, "A/..%2f",
		"Pipelines/General/Settings", "Pipelines/General/Settings/Extra",
		"Features", "Features/ms.azure-artifacts.feature",
	} {
		assert.NotEmpty(t, settingsEntryValidateKey(key), key)
	}
	// A neighbour of a reserved key is not reserved.
	assert.Empty(t, settingsEntryValidateKey("Pipelines/General/Other"))
	assert.Empty(t, settingsEntryValidateKey("FeaturesExtra"))
}

func TestSettingsEntrySplitKey(t *testing.T) {
	t.Parallel()
	parent, leaf := settingsEntrySplitKey("A/B/C")
	assert.Equal(t, "A/B", parent)
	assert.Equal(t, "C", leaf)
	parent, leaf = settingsEntrySplitKey("Top")
	assert.Equal(t, "", parent)
	assert.Equal(t, "Top", leaf)
}

func TestSettingsEntryParseValue(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`"text"`, `true`, `12`, `1.5`, `[1,"a"]`, `{"a":{"b":1}}`, ` {"a": 1} `} {
		_, err := settingsEntryParseValue(raw)
		assert.NoError(t, err, raw)
	}
	for _, raw := range []string{``, `null`, `not json`, `{"a":`, `1 2`, `{} {}`} {
		_, err := settingsEntryParseValue(raw)
		assert.Error(t, err, raw)
	}
}

func TestSettingsEntryValuesEqual(t *testing.T) {
	t.Parallel()
	assert.True(t, settingsEntryValuesEqual(`{"b":2,"a":[1,2]}`, `{ "a": [1, 2], "b": 2 }`))
	assert.True(t, settingsEntryValuesEqual(`"x"`, ` "x"`))
	assert.False(t, settingsEntryValuesEqual(`{"a":1}`, `{"a":2}`))
	assert.False(t, settingsEntryValuesEqual(`1`, `"1"`))
	assert.False(t, settingsEntryValuesEqual(`not json`, `not json`))
}

func TestSettingsEntryEncodeValue(t *testing.T) {
	t.Parallel()
	value, err := settingsEntryParseValue(`{"b": 2, "a": "<x>", "n": 12345678901234567890}`)
	require.NoError(t, err)
	encoded, err := settingsEntryEncodeValue(value)
	require.NoError(t, err)
	// Sorted keys, no whitespace and the escaping jsonencode() applies; a large number keeps its digits.
	assert.Equal(t, `{"a":"\u003cx\u003e","b":2,"n":12345678901234567890}`, encoded)
}

func TestSettingsEntryID(t *testing.T) {
	t.Parallel()
	host := settingsEntryID("host", "", "", "Contoso/Flag")
	assert.Equal(t, "host///Contoso/Flag", host)
	user, name, value, key, err := settingsEntryParseID(host)
	require.NoError(t, err)
	assert.Equal(t, []string{"host", "", "", "Contoso/Flag"}, []string{user, name, value, key})

	scoped := settingsEntryID("host", "project", "00000000-0000-0000-0000-000000000001", "Contoso/Flag")
	user, name, value, key, err = settingsEntryParseID(scoped)
	require.NoError(t, err)
	assert.Equal(t, []string{"host", "project", "00000000-0000-0000-0000-000000000001", "Contoso/Flag"}, []string{user, name, value, key})

	// A host key that looks like a scope stays a key: the empty parts make the id unambiguous.
	_, name, _, key, err = settingsEntryParseID("host///project/x/Flag")
	require.NoError(t, err)
	assert.Equal(t, "", name)
	assert.Equal(t, "project/x/Flag", key)

	for _, bad := range []string{"", "Flag", "host/Flag", "me///Flag", "host/project//Flag", "host//x/Flag", "host///", "host///A//B", "host///Features/x"} {
		_, _, _, _, err := settingsEntryParseID(bad)
		assert.Error(t, err, bad)
	}
}
