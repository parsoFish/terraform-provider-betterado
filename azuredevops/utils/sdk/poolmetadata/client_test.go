//go:build all || resource_agent_pool

package poolmetadata

import (
	"errors"
	"net/http"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
)

func TestIsNotFound(t *testing.T) {
	notFound, badRequest := http.StatusNotFound, http.StatusBadRequest
	assert.True(t, isNotFound(azuredevops.WrappedError{StatusCode: &notFound}))
	assert.True(t, isNotFound(&azuredevops.WrappedError{StatusCode: &notFound}))
	assert.False(t, isNotFound(azuredevops.WrappedError{StatusCode: &badRequest}))
	assert.False(t, isNotFound(&azuredevops.WrappedError{}))
	assert.False(t, isNotFound(errors.New("boom")))
	assert.False(t, isNotFound(nil))
}
