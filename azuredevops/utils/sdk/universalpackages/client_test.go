//go:build all || feed

package universalpackages

import (
	"errors"
	"fmt"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/stretchr/testify/assert"
)

func TestUniversalPackagesThePointerFormOfTheServiceErrorIsRecognised(t *testing.T) {
	status := 404
	wrapped := &azuredevops.WrappedError{StatusCode: &status}

	assert.True(t, utils.ResponseWasNotFound(fmt.Errorf("context: %w", wrapped)), "the pointer form the SDK returns for an empty body is a not found")
	assert.False(t, utils.ResponseWasNotFound(errors.New("boom")))
}
