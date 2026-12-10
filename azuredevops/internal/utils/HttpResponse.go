package utils

import (
	"errors"
	"net/http"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// codeProjectGone is what a project-scoped route answers (as a 400) when the project it is
// asked about does not exist: "VS800075: The project with id '...' does not exist, or you do
// not have permission to access it". Every object of a gone project is gone with it.
const codeProjectGone = "VS800075"

// wrappedErrorOf finds the service's error in err's chain. The SDK returns its
// azuredevops.WrappedError by value for a body it could parse and by pointer for an empty or
// unexpected one, and a caller may have wrapped either with %w on its way up, so both forms are
// looked for. ok is false when err holds neither (or holds a nil pointer).
func wrappedErrorOf(err error) (wrapped azuredevops.WrappedError, ok bool) {
	if err == nil {
		return azuredevops.WrappedError{}, false
	}
	var byValue azuredevops.WrappedError
	if errors.As(err, &byValue) {
		return byValue, true
	}
	var byPointer *azuredevops.WrappedError
	if errors.As(err, &byPointer) && byPointer != nil {
		return *byPointer, true
	}
	return azuredevops.WrappedError{}, false
}

// ResponseWasNotFound reports whether err says the object asked for is gone: a 404, or the 400
// a project-scoped route answers when its project does not exist (VS800075).
//
// It does not treat the work item type answers VS402806 ("does not contain field") and
// VS1640142 ("not found or you do not have permission") as gone. The second one cannot tell a
// missing object from a missing permission, so a resource that lost its permission would be
// dropped from state while the object still exists. A caller whose route really answers with one
// of them for a deleted object says so with ResponseWasNotFoundOrCode.
func ResponseWasNotFound(err error) bool {
	return ResponseWasNotFoundOrCode(err)
}

// ResponseWasNotFoundOrCode is ResponseWasNotFound, and also true for a 400 that carries one of
// codes. Name each code at the call with the service answer it stands for and why that answer
// means "gone" on that route.
func ResponseWasNotFoundOrCode(err error, codes ...string) bool {
	wrapped, ok := wrappedErrorOf(err)
	if !ok || wrapped.StatusCode == nil {
		return false
	}
	switch *wrapped.StatusCode {
	case http.StatusNotFound:
		return true
	case http.StatusBadRequest:
		return messageContainsAny(wrapped, append([]string{codeProjectGone}, codes...))
	}
	return false
}

// ResponseWasStatusCode was used for check if error status code was specific http status code
func ResponseWasStatusCode(err error, statusCode int) bool {
	wrapped, ok := wrappedErrorOf(err)
	return ok && wrapped.StatusCode != nil && *wrapped.StatusCode == statusCode
}

// ResponseContainsStatusMessage is used for check if error message contains any of the specified messages
func ResponseContainsStatusMessage(err error, statusMessages ...string) bool {
	wrapped, ok := wrappedErrorOf(err)
	return ok && messageContainsAny(wrapped, statusMessages)
}

// ResponseWasTypeKey is used to check if error has a specific TypeKey
func ResponseWasTypeKey(err error, typeKey string) bool {
	wrapped, ok := wrappedErrorOf(err)
	return ok && wrapped.TypeKey != nil && *wrapped.TypeKey == typeKey
}

// ResponseStatusAndTypeKey returns the HTTP status and the exception type key of the service error
// in err's chain (by value or by pointer), each zero/empty when the service did not send it. ok is
// false when err holds no service error.
func ResponseStatusAndTypeKey(err error) (status int, typeKey string, ok bool) {
	wrapped, ok := wrappedErrorOf(err)
	if !ok {
		return 0, "", false
	}
	if wrapped.StatusCode != nil {
		status = *wrapped.StatusCode
	}
	if wrapped.TypeKey != nil {
		typeKey = *wrapped.TypeKey
	}
	return status, typeKey, true
}

// ResponseWasTransient reports whether err is the service being throttled (429) or failing on its
// side (5xx): an answer that says nothing about the object asked for, and that waiting can cure.
func ResponseWasTransient(err error) bool {
	wrapped, ok := wrappedErrorOf(err)
	return ok && wrapped.StatusCode != nil &&
		(*wrapped.StatusCode == http.StatusTooManyRequests || *wrapped.StatusCode >= http.StatusInternalServerError)
}

func messageContainsAny(wrapped azuredevops.WrappedError, fragments []string) bool {
	if wrapped.Message == nil {
		return false
	}
	for _, fragment := range fragments {
		if strings.Contains(*wrapped.Message, fragment) {
			return true
		}
	}
	return false
}
