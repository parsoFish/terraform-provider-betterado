//go:build all || resource_pipeline_authorization_framework

package build

import (
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// pipelineAuthorizationDocPath is the template of the resource's documentation page.
const pipelineAuthorizationDocPath = "../../../../templates/resources/pipeline_authorization.md.tmpl"

func TestPipelineAuthorizationImportID_forms(t *testing.T) {
	const project, resourceID = "00000000-0000-0000-0000-000000000000", "00000000-0000-0000-0000-000000000001"

	all, err := parsePipelineAuthorizationId(project + "/endpoint/" + resourceID)
	require.NoError(t, err)
	require.Equal(t, project, all.projectId)
	require.Equal(t, "endpoint", all.typ)
	require.Equal(t, resourceID, all.resourceId)
	require.Nil(t, all.pipelineId)

	one, err := parsePipelineAuthorizationId(project + "/endpoint/" + resourceID + ";pipeline_id=42")
	require.NoError(t, err)
	require.NotNil(t, one.pipelineId)
	require.Equal(t, 42, *one.pipelineId)
	require.Equal(t, project+"/endpoint/"+resourceID+";pipeline_id=42", one.id(), "the id round-trips")

	// The form the page used to show.
	_, err = parsePipelineAuthorizationId(project + "/endpoint/" + resourceID + "/42")
	require.Error(t, err)
}

// Every `terraform import` example of the documentation page is an ID the resource accepts, and the
// page shows both forms.
func TestPipelineAuthorizationImportID_documentedExamplesParse(t *testing.T) {
	page, err := os.ReadFile(pipelineAuthorizationDocPath)
	require.NoError(t, err)

	examples := regexp.MustCompile(`(?m)^terraform import betterado_pipeline_authorization\.\S+ '([^']+)'$`).FindAllStringSubmatch(string(page), -1)
	require.Len(t, examples, 2, "the page documents an import of all pipelines and of one pipeline")
	withPipeline := 0
	for _, example := range examples {
		id, err := parsePipelineAuthorizationId(example[1])
		require.NoError(t, err, "documented import ID %q", example[1])
		if id.pipelineId != nil {
			withPipeline++
		}
	}
	require.Equal(t, 1, withPipeline)
}
