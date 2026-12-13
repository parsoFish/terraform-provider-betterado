//go:build all || provider_framework

package provider_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Unit tests of the schema contract comparer on small synthetic schemas.

func schemaContractTestSchema() []schemaContractEntry {
	s := &tfprotov6.Schema{
		Version: 1,
		Block: &tfprotov6.SchemaBlock{
			Attributes: []*tfprotov6.SchemaAttribute{
				{Name: "id", Type: tftypes.String, Computed: true},
				{Name: "name", Type: tftypes.String, Required: true},
				{Name: "note", Type: tftypes.String, Optional: true},
				{Name: "token", Type: tftypes.String, Optional: true, Sensitive: true},
				{Name: "tags", Type: tftypes.Map{ElementType: tftypes.String}, Optional: true},
				{Name: "rules", Optional: true, NestedType: &tfprotov6.SchemaObject{
					Nesting: tfprotov6.SchemaObjectNestingModeList,
					Attributes: []*tfprotov6.SchemaAttribute{
						{Name: "kind", Type: tftypes.String, Required: true},
						{Name: "weight", Type: tftypes.Number, Optional: true},
					},
				}},
			},
			BlockTypes: []*tfprotov6.SchemaNestedBlock{{
				TypeName: "timeouts", Nesting: tfprotov6.SchemaNestedBlockNestingModeSingle,
				Block: &tfprotov6.SchemaBlock{Attributes: []*tfprotov6.SchemaAttribute{
					{Name: "create", Type: tftypes.String, Optional: true},
				}},
			}},
		},
	}
	out := flattenSchemaContract(schemaContractKindResource, "betterado_widget", s)
	return append(out, flattenSchemaContract(schemaContractKindDataSource, "betterado_widget", &tfprotov6.Schema{
		Block: &tfprotov6.SchemaBlock{Attributes: []*tfprotov6.SchemaAttribute{{Name: "id", Type: tftypes.String, Computed: true}}},
	})...)
}

// mutateSchemaContract returns a copy of entries with fn applied to the entry at key;
// fn returning false drops the entry.
func mutateSchemaContract(entries []schemaContractEntry, key string, fn func(*schemaContractEntry) bool) []schemaContractEntry {
	out := make([]schemaContractEntry, 0, len(entries))
	for _, e := range entries {
		if e.Key() == key && !fn(&e) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func dropSchemaContractType(entries []schemaContractEntry, kind, typeName string) []schemaContractEntry {
	out := make([]schemaContractEntry, 0, len(entries))
	for _, e := range entries {
		if e.Kind != kind || e.TypeName != typeName {
			out = append(out, e)
		}
	}
	return out
}

const schemaContractWidget = "resource betterado_widget "

func breakKinds(res schemaContractResult) map[string]string {
	m := map[string]string{}
	for _, b := range res.Breaks {
		m[b.Key] = b.Kind
	}
	return m
}

func TestSchemaContractComparer_UnchangedIsClean(t *testing.T) {
	base := schemaContractTestSchema()
	res := compareSchemaContract(base, base, nil)
	assert.Empty(t, res.Breaks)
	assert.Empty(t, res.Stale)
}

func TestSchemaContractComparer_DetectsEachBreak(t *testing.T) {
	base := schemaContractTestSchema()
	cases := []struct {
		name   string
		cur    []schemaContractEntry
		key    string
		expect string
	}{
		{"type removed", dropSchemaContractType(base, schemaContractKindResource, "betterado_widget"), schemaContractWidget + ".", schemaBreakTypeRemoved},
		{"attribute removed", mutateSchemaContract(base, schemaContractWidget+"note", func(*schemaContractEntry) bool { return false }), schemaContractWidget + "note", schemaBreakRemoved},
		{"block removed", mutateSchemaContract(base, schemaContractWidget+"timeouts", func(*schemaContractEntry) bool { return false }), schemaContractWidget + "timeouts", schemaBreakRemoved},
		{"nested child removed", mutateSchemaContract(base, schemaContractWidget+"rules.weight", func(*schemaContractEntry) bool { return false }), schemaContractWidget + "rules.weight", schemaBreakRemoved},
		{"type changed", mutateSchemaContract(base, schemaContractWidget+"note", func(e *schemaContractEntry) bool { e.Type = "number"; return true }), schemaContractWidget + "note", schemaBreakRetyped},
		{"optional became required", mutateSchemaContract(base, schemaContractWidget+"note", func(e *schemaContractEntry) bool { e.Optional, e.Required = false, true; return true }), schemaContractWidget + "note", schemaBreakNewlyRequired},
		{"computed became required", mutateSchemaContract(base, schemaContractWidget+"id", func(e *schemaContractEntry) bool { e.Computed, e.Required = false, true; return true }), schemaContractWidget + "id", schemaBreakNewlyRequired},
		{"optional became computed-only", mutateSchemaContract(base, schemaContractWidget+"note", func(e *schemaContractEntry) bool { e.Optional, e.Computed = false, true; return true }), schemaContractWidget + "note", schemaBreakNotSettable},
		{"block became attribute", mutateSchemaContract(base, schemaContractWidget+"timeouts", func(e *schemaContractEntry) bool { e.Type, e.Nesting = "string", "-"; return true }), schemaContractWidget + "timeouts", schemaBreakNestingChanged},
		{"nested attribute became block", mutateSchemaContract(base, schemaContractWidget+"rules", func(e *schemaContractEntry) bool { e.Type = schemaContractTypeBlock; return true }), schemaContractWidget + "rules", schemaBreakNestingChanged},
		{"nesting mode changed", mutateSchemaContract(base, schemaContractWidget+"rules", func(e *schemaContractEntry) bool { e.Nesting = "set"; return true }), schemaContractWidget + "rules", schemaBreakNestingChanged},
		{"block gained a minimum", mutateSchemaContract(base, schemaContractWidget+"timeouts", func(e *schemaContractEntry) bool { e.MinItems = 1; return true }), schemaContractWidget + "timeouts", schemaBreakNewlyRequired},
		{"block gained a maximum", mutateSchemaContract(base, schemaContractWidget+"timeouts", func(e *schemaContractEntry) bool { e.MaxItems = 1; return true }), schemaContractWidget + "timeouts", schemaBreakNestingChanged},
		{"sensitive removed", mutateSchemaContract(base, schemaContractWidget+"token", func(e *schemaContractEntry) bool { e.Sensitive = false; return true }), schemaContractWidget + "token", schemaBreakSensitiveLost},
		{"schema version lowered", mutateSchemaContract(base, schemaContractWidget+".", func(e *schemaContractEntry) bool { e.Version = 0; return true }), schemaContractWidget + ".", schemaBreakVersionLowered},
		{"new required attribute", append(append([]schemaContractEntry(nil), base...), schemaContractEntry{
			Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "owner", Type: "string", Required: true, Nesting: "-",
		}), schemaContractWidget + "owner", schemaBreakNewlyRequired},
		{"new required child of an existing nested attribute", append(append([]schemaContractEntry(nil), base...), schemaContractEntry{
			Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "rules.owner", Type: "string", Required: true, Nesting: "-",
		}), schemaContractWidget + "rules.owner", schemaBreakNewlyRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := compareSchemaContract(base, tc.cur, nil)
			require.Contains(t, breakKinds(res), tc.key, "breaks: %v", res.Breaks)
			assert.Equal(t, tc.expect, breakKinds(res)[tc.key])
			assert.NotEmpty(t, res.Stale, "a break always leaves the baseline stale")
		})
	}
}

func TestSchemaContractComparer_ReportsARemovedSubtreeOnce(t *testing.T) {
	base := schemaContractTestSchema()
	cur := mutateSchemaContract(mutateSchemaContract(mutateSchemaContract(base,
		schemaContractWidget+"rules", func(*schemaContractEntry) bool { return false }),
		schemaContractWidget+"rules.kind", func(*schemaContractEntry) bool { return false }),
		schemaContractWidget+"rules.weight", func(*schemaContractEntry) bool { return false })
	res := compareSchemaContract(base, cur, nil)
	require.Len(t, res.Breaks, 1, "%v", res.Breaks)
	assert.Equal(t, schemaContractWidget+"rules", res.Breaks[0].Key)

	typeGone := compareSchemaContract(base, dropSchemaContractType(base, schemaContractKindResource, "betterado_widget"), nil)
	require.Len(t, typeGone.Breaks, 1, "%v", typeGone.Breaks)
	assert.Equal(t, schemaBreakTypeRemoved, typeGone.Breaks[0].Kind)
}

func TestSchemaContractComparer_AdditionsAndRelaxationsAreStaleNotBreaks(t *testing.T) {
	base := schemaContractTestSchema()
	extra := schemaContractEntry{Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "color", Type: "string", Optional: true, Nesting: "-"}
	newType := schemaContractEntry{Kind: schemaContractKindResource, TypeName: "betterado_gadget", Path: ".", Type: schemaContractTypeSchema}
	newRequiredOnNewType := schemaContractEntry{Kind: schemaContractKindResource, TypeName: "betterado_gadget", Path: "name", Type: "string", Required: true, Nesting: "-"}
	required := mutateSchemaContract(base, schemaContractWidget+"name", func(e *schemaContractEntry) bool { e.Required, e.Optional = false, true; return true })
	sensitive := mutateSchemaContract(base, schemaContractWidget+"note", func(e *schemaContractEntry) bool { e.Sensitive = true; return true })

	for name, cur := range map[string][]schemaContractEntry{
		"new optional attribute":             append(append([]schemaContractEntry(nil), base...), extra),
		"new type with a required attribute": append(append([]schemaContractEntry(nil), base...), newType, newRequiredOnNewType),
		"required relaxed to optional":       required,
		"sensitive added":                    sensitive,
	} {
		t.Run(name, func(t *testing.T) {
			res := compareSchemaContract(base, cur, nil)
			assert.Empty(t, res.Breaks)
			assert.NotEmpty(t, res.Stale, "the change must be recorded in the baseline")
		})
	}
}

func TestSchemaContractComparer_AllowListPermitsOnlyWhatItNames(t *testing.T) {
	base := schemaContractTestSchema()
	cur := mutateSchemaContract(base, schemaContractWidget+"note", func(*schemaContractEntry) bool { return false })
	cur = mutateSchemaContract(cur, schemaContractWidget+"name", func(e *schemaContractEntry) bool { e.Type = "number"; return true })

	allow, err := parseSchemaContractAllowList("# comment\n\nresource betterado_widget note removed dropped in the 4.0 clean-up\n")
	require.NoError(t, err)
	res := compareSchemaContract(base, cur, allow)
	require.Len(t, res.Allowed, 1)
	assert.Equal(t, schemaContractWidget+"note", res.Allowed[0].Key)
	require.Len(t, res.Breaks, 1)
	assert.Equal(t, schemaContractWidget+"name", res.Breaks[0].Key)

	wrongKind, err := parseSchemaContractAllowList("resource betterado_widget name removed wrong break kind\n")
	require.NoError(t, err)
	assert.Len(t, compareSchemaContract(base, cur, wrongKind).Breaks, 2)

	anyKind, err := parseSchemaContractAllowList("resource betterado_widget name * any break on this path\n")
	require.NoError(t, err)
	assert.Len(t, compareSchemaContract(base, cur, anyKind).Breaks, 1)
}

func TestSchemaContractAllowList_RequiresAReasonAndAKnownKind(t *testing.T) {
	_, err := parseSchemaContractAllowList("resource betterado_widget note removed\n")
	require.Error(t, err)
	_, err = parseSchemaContractAllowList("resource betterado_widget note vanished because\n")
	require.Error(t, err)
}

func TestSchemaContractComparer_DoesNotMutateItsInputs(t *testing.T) {
	base := schemaContractTestSchema()
	cur := mutateSchemaContract(base, schemaContractWidget+"note", func(e *schemaContractEntry) bool { e.Type = "number"; return true })
	baseBefore := append([]schemaContractEntry(nil), base...)
	curBefore := append([]schemaContractEntry(nil), cur...)
	compareSchemaContract(base, cur, nil)
	assert.Equal(t, baseBefore, base)
	assert.Equal(t, curBefore, cur)
}

func TestSchemaContractBaseline_RendersAndParsesBack(t *testing.T) {
	entries := schemaContractTestSchema()
	text := renderSchemaContractBaseline("header line\nsecond", entries)
	parsed, err := parseSchemaContractBaseline(text)
	require.NoError(t, err)
	assert.Equal(t, sortSchemaContractEntries(entries), parsed)
	assert.Equal(t, text, renderSchemaContractBaseline("header line\nsecond", parsed), "rendering is deterministic")

	_, err = parseSchemaContractBaseline("resource only three fields\n")
	require.Error(t, err)
	dup := entries[0].Line() + "\n" + entries[0].Line() + "\n"
	_, err = parseSchemaContractBaseline(dup)
	require.Error(t, err)
}

func TestSchemaContractFlatten_CoversNestedAttributesBlocksAndTypes(t *testing.T) {
	lines := map[string]string{}
	for _, e := range schemaContractTestSchema() {
		lines[e.Key()] = e.Line()
	}
	assert.Equal(t, "resource betterado_widget . schema - version=1", lines[schemaContractWidget+"."])
	assert.Equal(t, "resource betterado_widget token string opt,sens -", lines[schemaContractWidget+"token"])
	assert.Equal(t, "resource betterado_widget tags map(string) opt -", lines[schemaContractWidget+"tags"])
	assert.Equal(t, "resource betterado_widget rules nested opt list", lines[schemaContractWidget+"rules"])
	assert.Equal(t, "resource betterado_widget rules.kind string req -", lines[schemaContractWidget+"rules.kind"])
	assert.Equal(t, "resource betterado_widget timeouts block - single", lines[schemaContractWidget+"timeouts"])
	assert.Equal(t, "resource betterado_widget timeouts.create string opt -", lines[schemaContractWidget+"timeouts.create"])

	assert.Equal(t, "object({a=string,b?=list(number)})", schemaContractTypeText(tftypes.Object{
		AttributeTypes:     map[string]tftypes.Type{"b": tftypes.List{ElementType: tftypes.Number}, "a": tftypes.String},
		OptionalAttributes: map[string]struct{}{"b": {}},
	}))
}
