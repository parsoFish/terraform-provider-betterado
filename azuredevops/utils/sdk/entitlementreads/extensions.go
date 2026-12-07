package entitlementreads

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// userExtensionsFromWire turns the per-user extension answer, keyed by
// extension id, into records sorted by extension id. An entry is either an
// ExtensionSource object, or the bare licensing source string; null is an entry
// with no detail. Any other JSON type is an error naming the extension.
func userExtensionsFromWire(raw map[string]json.RawMessage) ([]UserExtension, error) {
	ids := make([]string, 0, len(raw))
	for id := range raw {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	extensions := make([]UserExtension, 0, len(ids))
	for _, id := range ids {
		entry := bytes.TrimSpace(raw[id])
		extension := UserExtension{ExtensionID: id}
		switch {
		case len(entry) == 0 || string(entry) == "null":
		case entry[0] == '"':
			var source string
			if err := json.Unmarshal(entry, &source); err != nil {
				return nil, fmt.Errorf("extension %q: %w", id, err)
			}
			extension.LicensingSource = &source
		case entry[0] == '{':
			var wire extensionSourceWire
			if err := json.Unmarshal(entry, &wire); err != nil {
				return nil, fmt.Errorf("extension %q: %w", id, err)
			}
			extension.AssignmentSource = wire.AssignmentSource
			extension.ExtensionGalleryID = wire.ExtensionGalleryId
			extension.LicensingSource = wire.LicensingSource
		default:
			return nil, fmt.Errorf("extension %q: expected an object or a licensing source string, got %s", id, string(entry))
		}
		extensions = append(extensions, extension)
	}
	return extensions, nil
}
