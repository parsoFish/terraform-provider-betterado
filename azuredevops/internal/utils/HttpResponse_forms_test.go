package utils

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// httpResponseForms returns err in every shape the SDK and a caller can hand
// back: by value, by pointer (what UnwrapError returns for an empty body or an
// improper body), and each of those wrapped once with %w.
func httpResponseForms(status int, message, typeKey string) map[string]error {
	value := azuredevops.WrappedError{StatusCode: &status, Message: &message}
	if typeKey != "" {
		value.TypeKey = &typeKey
	}
	pointer := value
	return map[string]error{
		"value":           value,
		"pointer":         &pointer,
		"wrapped value":   fmt.Errorf("reading it: %w", value),
		"wrapped pointer": fmt.Errorf("reading it: %w", &pointer),
	}
}

func TestResponseWasNotFound_BothForms(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		message string
		want    bool
	}{
		{"404 without a message", http.StatusNotFound, "", true},
		{"404 with a message", http.StatusNotFound, "TF401019: The Git repository does not exist", true},
		{"400 project gone", http.StatusBadRequest, "VS800075: The project with id 'x' does not exist", true},
		// VS402806 and VS1640142 are no answer for "gone": the second one reads "...or you do not
		// have permission", so treating it as gone drops a resource that lost permission.
		{"400 work item type does not contain field", http.StatusBadRequest, "VS402806: Work item type does not contain field", false},
		{"400 work item type not found or no permission", http.StatusBadRequest, "VS1640142: Work item type not found or you do not have permission in the process", false},
		{"400 other", http.StatusBadRequest, "Some different issue", false},
		{"403 forbidden", http.StatusForbidden, "VS800075", false},
		{"500 with the project message", http.StatusInternalServerError, "VS800075", false},
	}
	for _, tc := range cases {
		for form, err := range httpResponseForms(tc.status, tc.message, "") {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				if got := ResponseWasNotFound(err); got != tc.want {
					t.Errorf("ResponseWasNotFound() = %v, want %v", got, tc.want)
				}
			})
		}
	}
	if ResponseWasNotFound(nil) {
		t.Error("ResponseWasNotFound(nil) = true")
	}
	if ResponseWasNotFound(fmt.Errorf("not the service")) {
		t.Error("ResponseWasNotFound(plain error) = true")
	}
	var nilPointer *azuredevops.WrappedError
	if ResponseWasNotFound(nilPointer) {
		t.Error("ResponseWasNotFound(nil *WrappedError) = true")
	}
}

func TestResponseWasNotFoundOrCode(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		message string
		want    bool
	}{
		{"404", http.StatusNotFound, "", true},
		{"project gone", http.StatusBadRequest, "VS800075: gone", true},
		{"the named code on a 400", http.StatusBadRequest, "VS402806: Work item type does not contain field", true},
		{"the named code on a 403", http.StatusForbidden, "VS402806: Work item type does not contain field", false},
		{"another code", http.StatusBadRequest, "VS1640142: not found or no permission", false},
	}
	for _, tc := range cases {
		for form, err := range httpResponseForms(tc.status, tc.message, "") {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				if got := ResponseWasNotFoundOrCode(err, "VS402806"); got != tc.want {
					t.Errorf("ResponseWasNotFoundOrCode() = %v, want %v", got, tc.want)
				}
			})
		}
	}
}

func TestResponseHelpers_BothForms(t *testing.T) {
	for form, err := range httpResponseForms(http.StatusTooManyRequests, "slow down", "ThrottledException") {
		t.Run(form, func(t *testing.T) {
			if !ResponseWasStatusCode(err, http.StatusTooManyRequests) || ResponseWasStatusCode(err, http.StatusNotFound) {
				t.Error("ResponseWasStatusCode does not read the status")
			}
			if !ResponseContainsStatusMessage(err, "nothing", "slow") || ResponseContainsStatusMessage(err, "fast") {
				t.Error("ResponseContainsStatusMessage does not read the message")
			}
			if !ResponseWasTypeKey(err, "ThrottledException") || ResponseWasTypeKey(err, "Other") {
				t.Error("ResponseWasTypeKey does not read the type key")
			}
			if !ResponseWasTransient(err) {
				t.Error("ResponseWasTransient: a 429 is transient")
			}
		})
	}
	for form, err := range httpResponseForms(http.StatusBadGateway, "", "") {
		t.Run("502/"+form, func(t *testing.T) {
			if !ResponseWasTransient(err) {
				t.Error("ResponseWasTransient: a 502 is transient")
			}
		})
	}
	for form, err := range httpResponseForms(http.StatusNotFound, "", "") {
		t.Run("404/"+form, func(t *testing.T) {
			if ResponseWasTransient(err) {
				t.Error("ResponseWasTransient: a 404 is not transient")
			}
		})
	}
}

func TestResponseStatusAndTypeKey_BothForms(t *testing.T) {
	for name, err := range httpResponseForms(http.StatusConflict, "stale", "CannotUpdateStaleDefinitionException") {
		status, typeKey, ok := ResponseStatusAndTypeKey(err)
		if !ok || status != http.StatusConflict || typeKey != "CannotUpdateStaleDefinitionException" {
			t.Errorf("%s: got (%d, %q, %v)", name, status, typeKey, ok)
		}
	}
	if _, _, ok := ResponseStatusAndTypeKey(fmt.Errorf("plain")); ok {
		t.Error("a plain error holds no service error")
	}
	if _, _, ok := ResponseStatusAndTypeKey(nil); ok {
		t.Error("nil holds no service error")
	}
}
