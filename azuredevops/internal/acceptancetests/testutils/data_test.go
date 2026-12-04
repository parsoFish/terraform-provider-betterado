package testutils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// terraformOutput is the error of a duplicate service endpoint name as Terraform
// printed it: the summary, then the API's text wrapped at about 78 columns.
const terraformOutput = `Error running apply: exit status 1
        
        Error: Error creating service endpoint
        
          with betterado_serviceendpoint_aws.import,
          on terraform_plugin_test.tf line 25, in resource "betterado_serviceendpoint_aws" "import":
          25: resource "betterado_serviceendpoint_aws" "import" {
        
        Service connection with name test-acc-p185-spobw11rwe already exists. Only a
        user having Administrator/User role permissions on service connection
        test-acc-p185-spobw11rwe can see it. `

func TestRequiresImportErrorMatchesWrappedTerraformOutput(t *testing.T) {
	assert.Regexp(t, RequiresImportError("test-acc-p185-spobw11rwe"), terraformOutput)
}

func TestRequiresImportErrorNeedsTheSameName(t *testing.T) {
	assert.NotRegexp(t, RequiresImportError("test-acc-p185-other"), terraformOutput)
}

func TestRequiresImportErrorNeedsTheDuplicateMessage(t *testing.T) {
	assert.NotRegexp(t, RequiresImportError("test-acc-p185-spobw11rwe"),
		"Error: Error creating service endpoint\n\nUnable to find service connection type 'x'.")
}
