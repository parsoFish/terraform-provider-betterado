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

	diags := Cleared("betterado_widget_permissions", "vssgp.x", "tok/1", Held{Actions: []string{"WRITE", "READ", "OWN", "DELETE"}}, named)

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
	assert.Empty(t, Cleared("t", "p", "tok", Held{Actions: []string{"READ"}}, map[string]attr.Value{"READ": types.StringValue("deny")}))
	assert.Empty(t, Cleared("t", "p", "tok", Held{}, nil))
}

func TestReplaceplanUncheckedIsAWarningThatQuotesTheFailure(t *testing.T) {
	diags := Unchecked("betterado_widget_permissions", "vssgp.x", errors.New("service unavailable"))

	assert.False(t, diags.HasError())
	require.Len(t, diags.Warnings(), 1)
	assert.Contains(t, diags.Warnings()[0].Summary(), "Could not check")
	assert.Contains(t, diags.Warnings()[0].Detail(), "service unavailable")
}

func TestReplaceplanUnnamedBitsAreTheBitsNoActionCovers(t *testing.T) {
	held := UnnamedBits(1|2|0x10, 4|0x20|0x40, []int{1, 2, 4, 8})

	assert.Equal(t, Held{UnnamedAllow: 0x10, UnnamedDeny: 0x60}, held)
	assert.Equal(t, Held{}, UnnamedBits(1|4, 2, []int{1, 2, 4}))
	assert.Equal(t, Held{UnnamedAllow: 3}, UnnamedBits(3, 0, nil), "an action of several bits covers them all")
	assert.Equal(t, Held{}, UnnamedBits(3, 0, []int{3}))
}

func TestReplaceplanClearedCountsTheBitsWithoutAnActionName(t *testing.T) {
	named := map[string]attr.Value{"READ": types.StringValue("allow")}

	with := Cleared("t", "p", "tok", Held{Actions: []string{"READ", "OWN"}, UnnamedAllow: 0x10, UnnamedDeny: 0x60}, named)
	require.Len(t, with.Warnings(), 1)
	assert.Contains(t, with.Warnings()[0].Detail(), "OWN, plus 3 further bits the namespace gives no action name (1 allow bit 0x10, 2 deny bits 0x60)")

	only := Cleared("t", "p", "tok", Held{UnnamedDeny: 0x20}, named)
	require.Len(t, only.Warnings(), 1)
	assert.Contains(t, only.Warnings()[0].Detail(), "does not name: 1 bit the namespace gives no action name (1 deny bit 0x20).")

	assert.Empty(t, Cleared("t", "p", "tok", Held{Actions: []string{"READ"}}, named), "nothing unnamed and everything held named")
}
