//go:build all || identity

package identity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIdentityRecordPropertiesToMap(t *testing.T) {
	raw := map[string]interface{}{
		"Account": map[string]interface{}{"$type": "System.String", "$value": "fabrikam"},
		"Scope":   map[string]interface{}{"$type": "System.Guid", "$value": "00bbd1cc-0575-415d-8f9d-1deae40e7143"},
		"Count":   map[string]interface{}{"$type": "System.Int32", "$value": float64(7)},
		"Flag":    map[string]interface{}{"$type": "System.Boolean", "$value": true},
		"Empty":   map[string]interface{}{"$type": "System.String", "$value": nil},
		"Bare":    "no-type-wrapper",
	}
	got, err := identityRecordPropertiesToMap(raw)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"Account": "fabrikam",
		"Scope":   "00bbd1cc-0575-415d-8f9d-1deae40e7143",
		"Count":   "7",
		"Flag":    "true",
		"Empty":   "",
		"Bare":    "no-type-wrapper",
	}, got)
}

func TestIdentityRecordPropertiesToMap_nilAndInvalid(t *testing.T) {
	got, err := identityRecordPropertiesToMap(nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	_, err = identityRecordPropertiesToMap("not a bag")
	require.Error(t, err)
}

func TestIdentityRecordPropertyValue(t *testing.T) {
	assert.Equal(t, map[string]interface{}{"$type": "System.String", "$value": "x"}, identityRecordStringProperty("x"))
}
