package adoption

import (
	"sort"
	"strings"
)

// Bag is what a property bag held for the names a resource manages when the
// resource adopted it: the value of a name that existed, nil for a name that
// did not. Restoring puts the first back and removes the second.
type Bag map[string]*string

// BagOf records the managed names against what the service holds now. A name
// that is there, even with the value the configuration sets, is recorded as
// existing.
func BagOf(managed []string, current map[string]string) Bag {
	bag := make(Bag, len(managed))
	for _, name := range managed {
		if value, ok := current[name]; ok {
			v := value
			bag[name] = &v
		} else {
			bag[name] = nil
		}
	}
	return bag
}

// Extend returns a copy of the bag that also records names it does not know
// yet (names added to the configuration after Create) against what the
// service holds now. Names already recorded keep their record.
func (b Bag) Extend(managed []string, current map[string]string) Bag {
	out := make(Bag, len(b)+len(managed))
	for name, value := range b {
		out[name] = value
	}
	for _, name := range managed {
		if _, known := out[name]; known {
			continue
		}
		for n, v := range BagOf([]string{name}, current) {
			out[n] = v
		}
	}
	return out
}

// Restorable returns the recorded values of the names that existed, and the
// names that did not, both sorted, limited to the names in managed.
func (b Bag) Restorable(managed []string) (existing map[string]string, absent []string) {
	existing = map[string]string{}
	for _, name := range managed {
		value, known := b[name]
		switch {
		case !known:
			// Not recorded: the resource never adopted it, leave it.
		case value == nil:
			absent = append(absent, name)
		default:
			existing[name] = *value
		}
	}
	sort.Strings(absent)
	return existing, absent
}

// Same reports whether two bags agree on every recorded name in managed: a
// name present in one and absent in the other, or holding two values, differs.
// A name the recorded bag does not know is not compared.
func (b Bag) Same(live Bag, managed []string) bool {
	for _, name := range managed {
		want, known := b[name]
		if !known {
			continue
		}
		got := live[name]
		if (want == nil) != (got == nil) || (want != nil && *want != *got) {
			return false
		}
	}
	return true
}

// Spellings maps each lower-cased name in managed to the spelling the service holds for it
// in held (the names the bag has). A name the bag does not hold has no spelling. A bag that
// treats names case-insensitively keeps the casing it first stored, so restoring a name
// with that spelling puts it back exactly, even when the property was removed meanwhile.
func Spellings(managed []string, held []string) map[string]string {
	want := make(map[string]bool, len(managed))
	for _, m := range managed {
		want[m] = true
	}
	out := map[string]string{}
	for _, h := range held {
		lower := strings.ToLower(h)
		if want[lower] {
			out[lower] = h
		}
	}
	return out
}

// Spelling returns the spelling recorded for name (lower-cased), or name itself.
func Spelling(spellings map[string]string, name string) string {
	if s, ok := spellings[name]; ok {
		return s
	}
	return name
}
