//go:build all || provider_framework

package provider_test

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// The schema contract (AGENTS.md rule 2) is compared as text: one line per
// attribute path of every type the provider serves, taken from the protocol
// schema that `terraform providers schema -json` also shows. This file holds
// the line model: flatten a protocol schema into entries, render them as the
// baseline file, parse that file back.

const (
	schemaContractKindProvider   = "provider"
	schemaContractKindResource   = "resource"
	schemaContractKindDataSource = "data_source"

	// schemaContractTypeLine is the path of the line that stands for a whole type.
	schemaContractTypeLine = "."
	// Values of the type column that are not a value type.
	schemaContractTypeSchema = "schema"
	schemaContractTypeBlock  = "block"
	schemaContractTypeNested = "nested"
)

// schemaContractEntry is one line of the baseline.
type schemaContractEntry struct {
	Kind     string // provider, resource or data_source
	TypeName string // betterado_x
	Path     string // dotted attribute path, "." for the type itself
	Type     string // value type text, "block", "nested" or "schema"
	Required bool
	Optional bool
	Computed bool
	// Sensitive and WriteOnly are mode flags like the three above.
	Sensitive bool
	WriteOnly bool
	Nesting   string // "-", or list/set/map/single/group for a block or nested attribute
	MinItems  int64
	MaxItems  int64
	Version   int64 // schema version, on the type line only
}

// Key identifies the line independent of its content.
func (e schemaContractEntry) Key() string {
	return e.Kind + " " + e.TypeName + " " + e.Path
}

// IsContainer reports whether the entry is a block or a nested attribute.
func (e schemaContractEntry) IsContainer() bool {
	return e.Type == schemaContractTypeBlock || e.Type == schemaContractTypeNested
}

func (e schemaContractEntry) flags() string {
	var f []string
	for _, p := range []struct {
		on   bool
		name string
	}{
		{e.Required, "req"}, {e.Optional, "opt"}, {e.Computed, "comp"}, {e.Sensitive, "sens"}, {e.WriteOnly, "wo"},
	} {
		if p.on {
			f = append(f, p.name)
		}
	}
	if len(f) == 0 {
		return "-"
	}
	return strings.Join(f, ",")
}

func (e schemaContractEntry) nestingText() string {
	if e.Path == schemaContractTypeLine {
		return "version=" + strconv.FormatInt(e.Version, 10)
	}
	n := e.Nesting
	if n == "" {
		n = "-"
	}
	var bounds []string
	if e.MinItems > 0 {
		bounds = append(bounds, "min="+strconv.FormatInt(e.MinItems, 10))
	}
	if e.MaxItems > 0 {
		bounds = append(bounds, "max="+strconv.FormatInt(e.MaxItems, 10))
	}
	if len(bounds) > 0 {
		n += "(" + strings.Join(bounds, ",") + ")"
	}
	return n
}

// Line renders the entry: kind type_name path type flags nesting.
func (e schemaContractEntry) Line() string {
	return strings.Join([]string{e.Kind, e.TypeName, e.Path, e.Type, e.flags(), e.nestingText()}, " ")
}

var schemaContractNestingPattern = regexp.MustCompile(`^([a-z-]+)(?:\((.*)\))?$`)

// parseSchemaContractLine is the inverse of Line.
func parseSchemaContractLine(line string) (schemaContractEntry, error) {
	f := strings.Fields(line)
	if len(f) != 6 {
		return schemaContractEntry{}, fmt.Errorf("want 6 fields (kind type path type flags nesting), got %d in %q", len(f), line)
	}
	e := schemaContractEntry{Kind: f[0], TypeName: f[1], Path: f[2], Type: f[3]}
	if f[4] != "-" {
		for _, flag := range strings.Split(f[4], ",") {
			switch flag {
			case "req":
				e.Required = true
			case "opt":
				e.Optional = true
			case "comp":
				e.Computed = true
			case "sens":
				e.Sensitive = true
			case "wo":
				e.WriteOnly = true
			default:
				return schemaContractEntry{}, fmt.Errorf("unknown flag %q in %q", flag, line)
			}
		}
	}
	if e.Path == schemaContractTypeLine {
		v, err := strconv.ParseInt(strings.TrimPrefix(f[5], "version="), 10, 64)
		if err != nil || !strings.HasPrefix(f[5], "version=") {
			return schemaContractEntry{}, fmt.Errorf("type line needs version=N, got %q in %q", f[5], line)
		}
		e.Version = v
		return e, nil
	}
	m := schemaContractNestingPattern.FindStringSubmatch(f[5])
	if m == nil {
		return schemaContractEntry{}, fmt.Errorf("bad nesting %q in %q", f[5], line)
	}
	e.Nesting = m[1]
	if m[2] != "" {
		for _, b := range strings.Split(m[2], ",") {
			name, num, ok := strings.Cut(b, "=")
			n, err := strconv.ParseInt(num, 10, 64)
			if !ok || err != nil {
				return schemaContractEntry{}, fmt.Errorf("bad bound %q in %q", b, line)
			}
			switch name {
			case "min":
				e.MinItems = n
			case "max":
				e.MaxItems = n
			default:
				return schemaContractEntry{}, fmt.Errorf("unknown bound %q in %q", name, line)
			}
		}
	}
	return e, nil
}

// parseSchemaContractBaseline reads a baseline file: blank lines and lines
// starting with # are skipped, every other line is an entry.
func parseSchemaContractBaseline(text string) ([]schemaContractEntry, error) {
	var out []schemaContractEntry
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		e, err := parseSchemaContractLine(line)
		if err != nil {
			return nil, fmt.Errorf("baseline line %d: %w", i+1, err)
		}
		if seen[e.Key()] {
			return nil, fmt.Errorf("baseline line %d: duplicate %s", i+1, e.Key())
		}
		seen[e.Key()] = true
		out = append(out, e)
	}
	return out, nil
}

// sortSchemaContractEntries orders by kind, type name, path (the type line
// first); it returns a new slice.
func sortSchemaContractEntries(in []schemaContractEntry) []schemaContractEntry {
	out := append([]schemaContractEntry(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.TypeName != b.TypeName {
			return a.TypeName < b.TypeName
		}
		if (a.Path == schemaContractTypeLine) != (b.Path == schemaContractTypeLine) {
			return a.Path == schemaContractTypeLine
		}
		return a.Path < b.Path
	})
	return out
}

// renderSchemaContractBaseline renders the entries under header comment lines.
func renderSchemaContractBaseline(header string, entries []schemaContractEntry) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimRight(header, "\n"), "\n") {
		b.WriteString("# " + l + "\n")
	}
	for _, e := range sortSchemaContractEntries(entries) {
		b.WriteString(e.Line() + "\n")
	}
	return b.String()
}

// flattenSchemaContract turns one protocol schema into entries: a type line,
// then a line per attribute, nested attribute and block, recursively.
func flattenSchemaContract(kind, typeName string, s *tfprotov6.Schema) []schemaContractEntry {
	out := []schemaContractEntry{{
		Kind: kind, TypeName: typeName, Path: schemaContractTypeLine, Type: schemaContractTypeSchema,
		Version: s.Version,
	}}
	return append(out, flattenSchemaContractBlock(kind, typeName, "", s.Block)...)
}

func flattenSchemaContractBlock(kind, typeName, prefix string, b *tfprotov6.SchemaBlock) []schemaContractEntry {
	if b == nil {
		return nil
	}
	var out []schemaContractEntry
	for _, a := range b.Attributes {
		out = append(out, flattenSchemaContractAttribute(kind, typeName, prefix, a)...)
	}
	for _, nb := range b.BlockTypes {
		path := prefix + nb.TypeName
		out = append(out, schemaContractEntry{
			Kind: kind, TypeName: typeName, Path: path, Type: schemaContractTypeBlock,
			Nesting: schemaContractBlockNesting(nb.Nesting), MinItems: nb.MinItems, MaxItems: nb.MaxItems,
			// A block with a minimum is one the practitioner must write.
			Required: nb.MinItems > 0,
		})
		out = append(out, flattenSchemaContractBlock(kind, typeName, path+".", nb.Block)...)
	}
	return out
}

func flattenSchemaContractAttribute(kind, typeName, prefix string, a *tfprotov6.SchemaAttribute) []schemaContractEntry {
	e := schemaContractEntry{
		Kind: kind, TypeName: typeName, Path: prefix + a.Name,
		Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, WriteOnly: a.WriteOnly,
		Nesting: "-",
	}
	if a.NestedType == nil {
		e.Type = schemaContractTypeText(a.Type)
		return []schemaContractEntry{e}
	}
	e.Type = schemaContractTypeNested
	e.Nesting = schemaContractObjectNesting(a.NestedType.Nesting)
	out := []schemaContractEntry{e}
	for _, child := range a.NestedType.Attributes {
		out = append(out, flattenSchemaContractAttribute(kind, typeName, e.Path+".", child)...)
	}
	return out
}

func schemaContractBlockNesting(n tfprotov6.SchemaNestedBlockNestingMode) string {
	switch n {
	case tfprotov6.SchemaNestedBlockNestingModeSingle:
		return "single"
	case tfprotov6.SchemaNestedBlockNestingModeList:
		return "list"
	case tfprotov6.SchemaNestedBlockNestingModeSet:
		return "set"
	case tfprotov6.SchemaNestedBlockNestingModeMap:
		return "map"
	case tfprotov6.SchemaNestedBlockNestingModeGroup:
		return "group"
	}
	return "invalid"
}

func schemaContractObjectNesting(n tfprotov6.SchemaObjectNestingMode) string {
	switch n {
	case tfprotov6.SchemaObjectNestingModeSingle:
		return "single"
	case tfprotov6.SchemaObjectNestingModeList:
		return "list"
	case tfprotov6.SchemaObjectNestingModeSet:
		return "set"
	case tfprotov6.SchemaObjectNestingModeMap:
		return "map"
	}
	return "invalid"
}

// schemaContractTypeText renders a value type without spaces, with object
// attributes sorted: string, list(string), object({a=string,b?=number}).
func schemaContractTypeText(t tftypes.Type) string {
	switch v := t.(type) {
	case nil:
		return "unknown"
	case tftypes.List:
		return "list(" + schemaContractTypeText(v.ElementType) + ")"
	case tftypes.Set:
		return "set(" + schemaContractTypeText(v.ElementType) + ")"
	case tftypes.Map:
		return "map(" + schemaContractTypeText(v.ElementType) + ")"
	case tftypes.Tuple:
		parts := make([]string, 0, len(v.ElementTypes))
		for _, et := range v.ElementTypes {
			parts = append(parts, schemaContractTypeText(et))
		}
		return "tuple([" + strings.Join(parts, ",") + "])"
	case tftypes.Object:
		names := make([]string, 0, len(v.AttributeTypes))
		for n := range v.AttributeTypes {
			names = append(names, n)
		}
		sort.Strings(names)
		parts := make([]string, 0, len(names))
		for _, n := range names {
			opt := ""
			if v.OptionalAttributes != nil {
				if _, ok := v.OptionalAttributes[n]; ok {
					opt = "?"
				}
			}
			parts = append(parts, n+opt+"="+schemaContractTypeText(v.AttributeTypes[n]))
		}
		return "object({" + strings.Join(parts, ",") + "})"
	}
	return strings.ToLower(strings.TrimPrefix(t.String(), "tftypes."))
}
