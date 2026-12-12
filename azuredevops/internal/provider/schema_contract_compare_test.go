//go:build all || provider_framework

package provider_test

import (
	"fmt"
	"sort"
	"strings"
)

// Kinds of break the comparer reports. An allow-list entry names one of them
// (or "*") to permit it.
const (
	schemaBreakTypeRemoved    = "type-removed"
	schemaBreakRemoved        = "removed"
	schemaBreakRetyped        = "retyped"
	schemaBreakNewlyRequired  = "newly-required"
	schemaBreakNestingChanged = "nesting-changed"
	schemaBreakSensitiveLost  = "sensitive-removed"
	schemaBreakNotSettable    = "not-settable"
	schemaBreakVersionLowered = "version-lowered"
	schemaBreakAny            = "*"
)

var schemaBreakKinds = map[string]bool{
	schemaBreakTypeRemoved: true, schemaBreakRemoved: true, schemaBreakRetyped: true,
	schemaBreakNewlyRequired: true, schemaBreakNestingChanged: true, schemaBreakSensitiveLost: true,
	schemaBreakNotSettable: true, schemaBreakVersionLowered: true, schemaBreakAny: true,
}

// schemaContractBreak is one incompatibility between baseline and current.
type schemaContractBreak struct {
	Key    string // "kind type path"
	Kind   string // one of the schemaBreak* constants
	Detail string
}

func (b schemaContractBreak) String() string {
	return fmt.Sprintf("%s: %s (%s)", b.Key, b.Kind, b.Detail)
}

// schemaContractAllowed permits one break, with the reason it is deliberate.
type schemaContractAllowed struct {
	Key    string
	Kind   string
	Reason string
}

// parseSchemaContractAllowList reads the allow-list file: `kind type path
// break-kind reason...` per line; # comments and blank lines are skipped. An
// entry without a reason, or naming an unknown break kind, is an error.
func parseSchemaContractAllowList(text string) ([]schemaContractAllowed, error) {
	var out []schemaContractAllowed
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 5 {
			return nil, fmt.Errorf("allow-list line %d: want `kind type path break-kind reason`, a reason is required: %q", i+1, line)
		}
		if !schemaBreakKinds[f[3]] {
			return nil, fmt.Errorf("allow-list line %d: unknown break kind %q", i+1, f[3])
		}
		out = append(out, schemaContractAllowed{
			Key: strings.Join(f[:3], " "), Kind: f[3], Reason: strings.Join(f[4:], " "),
		})
	}
	return out, nil
}

// schemaContractResult is the outcome of comparing current with baseline.
type schemaContractResult struct {
	Breaks  []schemaContractBreak // not allowed: fail
	Allowed []schemaContractBreak // permitted by the allow-list
	Stale   []string              // every line that differs, as "+ line" / "- line"
}

// compareSchemaContract compares the current schema entries with the baseline.
// It never mutates its inputs.
func compareSchemaContract(baseline, current []schemaContractEntry, allow []schemaContractAllowed) schemaContractResult {
	base := indexSchemaContract(baseline)
	cur := indexSchemaContract(current)

	var all []schemaContractBreak
	all = append(all, schemaContractRemovals(baseline, cur)...)
	all = append(all, schemaContractChanges(baseline, cur)...)
	all = append(all, schemaContractAdditions(current, base)...)

	var res schemaContractResult
	for _, b := range all {
		if schemaContractIsAllowed(b, allow) {
			res.Allowed = append(res.Allowed, b)
		} else {
			res.Breaks = append(res.Breaks, b)
		}
	}
	res.Stale = schemaContractLineDiff(baseline, current)
	return res
}

func indexSchemaContract(in []schemaContractEntry) map[string]schemaContractEntry {
	m := make(map[string]schemaContractEntry, len(in))
	for _, e := range in {
		m[e.Key()] = e
	}
	return m
}

func schemaContractIsAllowed(b schemaContractBreak, allow []schemaContractAllowed) bool {
	for _, a := range allow {
		if a.Key == b.Key && (a.Kind == schemaBreakAny || a.Kind == b.Kind) {
			return true
		}
	}
	return false
}

func schemaContractTypeKey(e schemaContractEntry) string { return e.Kind + " " + e.TypeName }

func schemaContractParent(path string) string {
	if i := strings.LastIndex(path, "."); i > 0 {
		return path[:i]
	}
	return schemaContractTypeLine
}

// schemaContractRemovals reports a removed type once, and a removed attribute
// or block once at its topmost path.
func schemaContractRemovals(baseline []schemaContractEntry, cur map[string]schemaContractEntry) []schemaContractBreak {
	var out []schemaContractBreak
	for _, e := range sortSchemaContractEntries(baseline) {
		if _, ok := cur[e.Key()]; ok {
			continue
		}
		typeKey := schemaContractTypeKey(e)
		typeLine := typeKey + " " + schemaContractTypeLine
		if _, typeStays := cur[typeLine]; !typeStays {
			if e.Path == schemaContractTypeLine {
				out = append(out, schemaContractBreak{Key: typeLine, Kind: schemaBreakTypeRemoved, Detail: e.Kind + " " + e.TypeName + " is no longer served"})
			}
			continue
		}
		// Skip when an ancestor was removed too: the ancestor carries the report.
		if schemaContractAncestorRemoved(e, cur) {
			continue
		}
		out = append(out, schemaContractBreak{Key: e.Key(), Kind: schemaBreakRemoved, Detail: "was " + e.Type})
	}
	return out
}

func schemaContractAncestorRemoved(e schemaContractEntry, cur map[string]schemaContractEntry) bool {
	typeKey := schemaContractTypeKey(e)
	for p := schemaContractParent(e.Path); p != schemaContractTypeLine; p = schemaContractParent(p) {
		if _, stays := cur[typeKey+" "+p]; !stays {
			return true
		}
	}
	return false
}

// schemaContractChanges reports the incompatible changes to a path present in both.
func schemaContractChanges(baseline []schemaContractEntry, cur map[string]schemaContractEntry) []schemaContractBreak {
	var out []schemaContractBreak
	for _, was := range sortSchemaContractEntries(baseline) {
		now, ok := cur[was.Key()]
		if !ok {
			continue
		}
		add := func(kind, detail string) {
			out = append(out, schemaContractBreak{Key: was.Key(), Kind: kind, Detail: detail})
		}
		if was.Path == schemaContractTypeLine {
			if now.Version < was.Version {
				add(schemaBreakVersionLowered, fmt.Sprintf("schema version %d -> %d", was.Version, now.Version))
			}
			continue
		}
		if was.IsContainer() != now.IsContainer() || (was.IsContainer() && was.Type != now.Type) {
			add(schemaBreakNestingChanged, was.Type+" -> "+now.Type)
			continue
		}
		if was.IsContainer() {
			if was.Nesting != now.Nesting {
				add(schemaBreakNestingChanged, was.Nesting+" -> "+now.Nesting)
			}
			if now.MaxItems > 0 && (was.MaxItems == 0 || now.MaxItems < was.MaxItems) {
				add(schemaBreakNestingChanged, fmt.Sprintf("max items %d -> %d", was.MaxItems, now.MaxItems))
			}
			if now.MinItems > was.MinItems {
				add(schemaBreakNewlyRequired, fmt.Sprintf("min items %d -> %d", was.MinItems, now.MinItems))
			}
		} else if was.Type != now.Type {
			add(schemaBreakRetyped, was.Type+" -> "+now.Type)
		}
		if !was.IsContainer() || was.Type == schemaContractTypeNested {
			if now.Required && !was.Required {
				add(schemaBreakNewlyRequired, was.flags()+" -> "+now.flags())
			}
			if (was.Optional || was.Required) && !now.Optional && !now.Required {
				add(schemaBreakNotSettable, was.flags()+" -> "+now.flags())
			}
			if was.Sensitive && !now.Sensitive {
				add(schemaBreakSensitiveLost, "no longer sensitive")
			}
		}
	}
	return out
}

// schemaContractAdditions reports a new required attribute or block on a type
// or a nested object that already existed.
func schemaContractAdditions(current []schemaContractEntry, base map[string]schemaContractEntry) []schemaContractBreak {
	var out []schemaContractBreak
	for _, e := range sortSchemaContractEntries(current) {
		if _, ok := base[e.Key()]; ok || e.Path == schemaContractTypeLine || !e.Required {
			continue
		}
		typeKey := schemaContractTypeKey(e)
		if _, typeExisted := base[typeKey+" "+schemaContractTypeLine]; !typeExisted {
			continue
		}
		if parent := schemaContractParent(e.Path); parent != schemaContractTypeLine {
			if _, parentExisted := base[typeKey+" "+parent]; !parentExisted {
				continue
			}
		}
		out = append(out, schemaContractBreak{Key: e.Key(), Kind: schemaBreakNewlyRequired, Detail: "new required " + e.Type})
	}
	return out
}

// schemaContractLineDiff lists the lines that are only in one side.
func schemaContractLineDiff(baseline, current []schemaContractEntry) []string {
	b := map[string]bool{}
	for _, e := range baseline {
		b[e.Line()] = true
	}
	c := map[string]bool{}
	for _, e := range current {
		c[e.Line()] = true
	}
	var out []string
	for l := range c {
		if !b[l] {
			out = append(out, "+ "+l)
		}
	}
	for l := range b {
		if !c[l] {
			out = append(out, "- "+l)
		}
	}
	sort.Strings(out)
	return out
}
