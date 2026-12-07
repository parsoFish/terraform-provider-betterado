package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

const (
	// settingsEntryHostScope is the only user scope the resource manages: the
	// entries every user of the organisation sees. The "me" scope holds one
	// person's UI preferences and is never declarative.
	settingsEntryHostScope = "host"

	// settingsEntryIDSeparator joins the four parts of the resource id.
	settingsEntryIDSeparator = "/"
)

var (
	// settingsEntrySegmentPattern is one path segment of an entry key. The SDK
	// substitutes the key into the route unescaped, so only characters that
	// are safe in a path are accepted.
	settingsEntrySegmentPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

	settingsEntryScopeNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)

	settingsEntryUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	// settingsEntryReservedKeys are entries another resource of this provider
	// owns. Managing them here as well would make the two fight over one value.
	settingsEntryReservedKeys = map[string]string{
		"Pipelines/General/Settings": "betterado_project_pipeline_settings",
		"Features":                   "betterado_project_features",
	}
)

// settingsEntryValidateKey reports why key is not a usable entry path, or "".
func settingsEntryValidateKey(key string) string {
	if key == "" {
		return "the key must not be empty"
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == "" {
			return "the key must be slash-separated segments with none empty (no leading, trailing or doubled slash)"
		}
		if !settingsEntrySegmentPattern.MatchString(segment) {
			return fmt.Sprintf("the key segment %q may only contain letters, digits, '.', '_', '~' and '-'", segment)
		}
	}
	for reserved, owner := range settingsEntryReservedKeys {
		if key == reserved || strings.HasPrefix(key, reserved+"/") {
			return fmt.Sprintf("the key %q is owned by %s", reserved, owner)
		}
	}
	return ""
}

// settingsEntrySplitKey splits an entry key into the path above it and its
// last segment. The service lists the entries under a path relative to it, so
// reading one entry means listing its parent.
func settingsEntrySplitKey(key string) (parent, leaf string) {
	idx := strings.LastIndex(key, "/")
	if idx < 0 {
		return "", key
	}
	return key[:idx], key[idx+1:]
}

// settingsEntryParseValue decodes a JSON document. Null is refused: the
// service removes an entry that is set to null.
func settingsEntryParseValue(raw string) (interface{}, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value interface{}
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("value is not valid JSON: %w", err)
	}
	if decoder.More() {
		return nil, fmt.Errorf("value must be a single JSON document")
	}
	if value == nil {
		return nil, fmt.Errorf("value must not be null: the service removes an entry set to null")
	}
	return value, nil
}

// settingsEntryEncodeValue renders a value as compact JSON with sorted keys,
// the form jsonencode() produces.
func settingsEntryEncodeValue(value interface{}) (string, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(true)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// settingsEntryValuesEqual reports whether two JSON documents carry the same
// value, ignoring whitespace and key order. A document that does not parse
// is never equal to anything.
func settingsEntryValuesEqual(a, b string) bool {
	left, err := settingsEntryParseValue(a)
	if err != nil {
		return false
	}
	right, err := settingsEntryParseValue(b)
	if err != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

// settingsEntryID builds the composite resource id
// "<user_scope>/<scope_name>/<scope_value>/<key>"; the scope name and value are
// empty for an organisation-wide entry.
func settingsEntryID(userScope, scopeName, scopeValue, key string) string {
	return strings.Join([]string{userScope, scopeName, scopeValue, key}, settingsEntryIDSeparator)
}

// settingsEntryParseID is the inverse of settingsEntryID.
func settingsEntryParseID(id string) (userScope, scopeName, scopeValue, key string, err error) {
	parts := strings.SplitN(id, settingsEntryIDSeparator, 4)
	if len(parts) != 4 {
		return "", "", "", "", fmt.Errorf("invalid id %q: expected <user_scope>/<scope_name>/<scope_value>/<key>, with the scope name and value empty for an organisation-wide entry (for example host///Contoso/Flag)", id)
	}
	userScope, scopeName, scopeValue, key = parts[0], parts[1], parts[2], parts[3]
	if userScope != settingsEntryHostScope {
		return "", "", "", "", fmt.Errorf("invalid id %q: the user scope must be %q", id, settingsEntryHostScope)
	}
	if (scopeName == "") != (scopeValue == "") {
		return "", "", "", "", fmt.Errorf("invalid id %q: scope name and scope value are set together or not at all", id)
	}
	if msg := settingsEntryValidateKey(key); msg != "" {
		return "", "", "", "", fmt.Errorf("invalid id %q: %s", id, msg)
	}
	return userScope, scopeName, scopeValue, key, nil
}
