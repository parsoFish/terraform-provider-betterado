//go:build all || work

package work

import (
	"encoding/json"
	"testing"

	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/require"
)

// TestWorkBoards18SDK_fieldSettingRoundTrip holds work-boards-095: the SDK's FieldSetting
// must carry the field identifier and display format the service sends for a board card.
func TestWorkBoards18SDK_fieldSettingRoundTrip(t *testing.T) {
	in := `{"displayFormat":"AvatarAndFullName","fieldIdentifier":"System.AssignedTo"}`
	var got adowork.FieldSetting
	require.NoError(t, json.Unmarshal([]byte(in), &got))

	out, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, in, string(out))
}

// TestWorkBoards18SDK_ruleSettingsRoundTrip holds work-boards-108: the SDK's Rule must carry
// the style properties of a card rule.
func TestWorkBoards18SDK_ruleSettingsRoundTrip(t *testing.T) {
	in := `{"name":"Blocked","isEnabled":"true","filter":"[System.Tags] Contains 'blocked'",` +
		`"settings":{"background-color":"#ff0000","title-color":"#ffffff"}}`
	var got adowork.Rule
	require.NoError(t, json.Unmarshal([]byte(in), &got))

	out, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, in, string(out))
}
