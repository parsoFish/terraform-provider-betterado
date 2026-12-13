//go:build all || resource_agent_pool

package poolmetadata

import (
	"errors"
	"net/http"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestIsNotFound holds that the client's not-found answers, by value and by pointer, are what the
// shared utils.ResponseWasNotFound recognises.
func TestIsNotFound(t *testing.T) {
	notFound, badRequest := http.StatusNotFound, http.StatusBadRequest
	assert.True(t, utils.ResponseWasNotFound(azuredevops.WrappedError{StatusCode: &notFound}))
	assert.True(t, utils.ResponseWasNotFound(&azuredevops.WrappedError{StatusCode: &notFound}))
	assert.False(t, utils.ResponseWasNotFound(azuredevops.WrappedError{StatusCode: &badRequest}))
	assert.False(t, utils.ResponseWasNotFound(&azuredevops.WrappedError{}))
	assert.False(t, utils.ResponseWasNotFound(errors.New("boom")))
	assert.False(t, utils.ResponseWasNotFound(nil))
}
