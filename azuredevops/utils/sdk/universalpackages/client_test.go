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

func TestUniversalPackagesAsWrappedErrorValue(t *testing.T) {
	status := 404
	wrapped := &azuredevops.WrappedError{StatusCode: &status}

	got := asWrappedErrorValue(fmt.Errorf("context: %w", wrapped))
	assert.True(t, utils.ResponseWasNotFound(got), "the pointer the SDK returns must become the value the status helpers match")

	plain := errors.New("boom")
	assert.Same(t, plain, asWrappedErrorValue(plain), "any other error is returned as it is")
	assert.NoError(t, asWrappedErrorValue(nil))
}
