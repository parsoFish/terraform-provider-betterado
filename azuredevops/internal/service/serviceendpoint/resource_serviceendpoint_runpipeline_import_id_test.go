//go:build all || serviceendpoint

package serviceendpoint

import (
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// The import example of betterado_serviceendpoint_runpipeline is an ID the resource accepts.
func TestServiceEndpointRunPipelineImportID_documentedExampleParses(t *testing.T) {
	example, err := os.ReadFile("../../../../examples/resources/betterado_serviceendpoint_runpipeline/import.sh")
	require.NoError(t, err)

	match := regexp.MustCompile(`(?m)^terraform import betterado_serviceendpoint_runpipeline\.\S+ (\S+)$`).FindStringSubmatch(string(example))
	require.NotNil(t, match, "the example has an import command")
	project, endpointID, err := parseServiceEndpointImportID(match[1])
	require.NoError(t, err, "documented import ID %q", match[1])
	require.NotEmpty(t, project)
	require.NotEmpty(t, endpointID)
}
