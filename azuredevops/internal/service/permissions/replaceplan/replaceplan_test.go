//go:build all || permissions || replaceplan

package replaceplan

import (
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceplanDescriptionNamesWhatIsCleared(t *testing.T) {
	assert.Equal(t,
		"When true (the default) permissions the principal holds on the widget that `permissions` does not name are cleared; when false they are kept and only the named ones change.",
		Description("the widget"))
}

func TestReplaceplanCanCheck(t *testing.T) {
	perms := types.MapValueMust(types.StringType, map[string]attr.Value{"A": types.StringValue("allow")})
	principal := types.StringValue("vssgp.x")
	assert.True(t, CanCheck(types.BoolValue(true), principal, perms, types.StringValue("scope"), types.StringNull()), "a null scope attribute is known")
	assert.False(t, CanCheck(types.BoolValue(false), principal, perms))
	assert.False(t, CanCheck(types.BoolNull(), principal, perms))
	assert.False(t, CanCheck(types.BoolUnknown(), principal, perms))
	assert.False(t, CanCheck(types.BoolValue(true), types.StringUnknown(), perms))
	assert.False(t, CanCheck(types.BoolValue(true), types.StringNull(), perms))
	assert.False(t, CanCheck(types.BoolValue(true), principal, types.MapUnknown(types.StringType)))
	assert.False(t, CanCheck(types.BoolValue(true), principal, perms, types.StringUnknown()))
}

func TestReplaceplanClearedNamesTheUnnamedActionsSorted(t *testing.T) {
	named := map[string]attr.Value{"READ": types.StringValue("allow"), "WRITE": types.StringValue("notset")}

	diags := Cleared("betterado_widget_permissions", "vssgp.x", "tok/1", []string{"WRITE", "READ", "OWN", "DELETE"}, named)

	require.Len(t, diags.Warnings(), 1)
	assert.False(t, diags.HasError())
	assert.Contains(t, diags.Warnings()[0].Summary(), "betterado_widget_permissions")
	detail := diags.Warnings()[0].Detail()
	assert.Contains(t, detail, "vssgp.x")
	assert.Contains(t, detail, "tok/1")
	assert.Contains(t, detail, "DELETE, OWN")
	assert.NotContains(t, detail, "READ")
	assert.NotContains(t, detail, "WRITE")
}

func TestReplaceplanClearedIsSilentWhenEverythingHeldIsNamed(t *testing.T) {
	assert.Empty(t, Cleared("t", "p", "tok", []string{"READ"}, map[string]attr.Value{"READ": types.StringValue("deny")}))
	assert.Empty(t, Cleared("t", "p", "tok", nil, nil))
}

func TestReplaceplanUncheckedIsAWarningThatQuotesTheFailure(t *testing.T) {
	diags := Unchecked("betterado_widget_permissions", "vssgp.x", errors.New("service unavailable"))

	assert.False(t, diags.HasError())
	require.Len(t, diags.Warnings(), 1)
	assert.Contains(t, diags.Warnings()[0].Summary(), "Could not check")
	assert.Contains(t, diags.Warnings()[0].Detail(), "service unavailable")
}
