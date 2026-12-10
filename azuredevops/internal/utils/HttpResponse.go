package utils

import (
	"errors"
	"net/http"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// ResponseWasNotFound was used for check if error is due to resource not found
func ResponseWasNotFound(err error) bool {
	// If API returns 404, resource was not found
	statusNotFound := ResponseWasStatusCode(err, http.StatusNotFound)
	if statusNotFound {
		return statusNotFound
	}

	// Some APIs return 400 BadRequest with specific error codes when resources don't exist:
	// - VS800075: DevOps Project doesn't exist (all child resources are considered "doesn't exist")
	// - VS402806: Work item type does not contain field (field was removed or work item type deleted)
	// - VS1640142: Work item type not found or you do not have permission in the process
	statusBadRequest := ResponseWasStatusCode(err, http.StatusBadRequest)
	if statusBadRequest {
		return ResponseContainsStatusMessage(err, "VS800075", "VS402806", "VS1640142")
	}
	return false
}

// ResponseWasStatusCode was used for check if error status code was specific http status code
func ResponseWasStatusCode(err error, statusCode int) bool {
	if err == nil {
		return false
	}
	// errors.As: the service's error may be wrapped (fmt.Errorf %w, a retry timeout) on its way up.
	var wrapperErr azuredevops.WrappedError
	if errors.As(err, &wrapperErr) {
		if wrapperErr.StatusCode != nil && *wrapperErr.StatusCode == statusCode {
			return true
		}
	}
	return false
}

// ResponseContainsStatusMessage is used for check if error message contains any of the specified messages
func ResponseContainsStatusMessage(err error, statusMessages ...string) bool {
	if err == nil {
		return false
	}
	var wrapperErr azuredevops.WrappedError
	if errors.As(err, &wrapperErr) {
		if wrapperErr.Message == nil {
			return false
		}
		for _, statusMessage := range statusMessages {
			if strings.Contains(*wrapperErr.Message, statusMessage) {
				return true
			}
		}
	}
	return false
}

// ResponseWasTypeKey is used to check if error has a specific TypeKey
func ResponseWasTypeKey(err error, typeKey string) bool {
	if err == nil {
		return false
	}
	var wrapperErr azuredevops.WrappedError
	if errors.As(err, &wrapperErr) {
		if wrapperErr.TypeKey != nil && *wrapperErr.TypeKey == typeKey {
			return true
		}
	}
	return false
}

// ResponseWasTransient reports whether err is the service being throttled (429) or failing on its
// side (5xx): an answer that says nothing about the object asked for, and that waiting can cure.
func ResponseWasTransient(err error) bool {
	if err == nil {
		return false
	}
	var wrapperErr azuredevops.WrappedError
	if errors.As(err, &wrapperErr) {
		return wrapperErr.StatusCode != nil && (*wrapperErr.StatusCode == http.StatusTooManyRequests || *wrapperErr.StatusCode >= http.StatusInternalServerError)
	}
	return false
}
