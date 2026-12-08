//go:build all || resource_extension_install

package extensionmanagement

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestExtensionInstallResource_SchemaIsDeprecatedInFavourOfExtension holds the
// deprecation of betterado_extension_install: it manages the same installed
// extension as betterado_extension and goes in the next major version.
func TestExtensionInstallResource_SchemaIsDeprecatedInFavourOfExtension(t *testing.T) {
	resp := extensionInstallTestSchema(t)
	require.Equal(t,
		"Use betterado_extension, which manages the same installed extension. "+
			"betterado_extension_install will be removed in the next major version.",
		resp.Schema.DeprecationMessage)
}
