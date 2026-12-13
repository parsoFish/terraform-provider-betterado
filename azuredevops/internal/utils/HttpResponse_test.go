package utils

import (
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

func TestResponseContainsStatusMessage(t *testing.T) {
	cases := []struct {
		Name               string
		Error              error
		StatusMessageRegex string
		Result             bool
	}{
		{
			Name:               "ProjectNotFound",
			Error:              GetError(400, "VS800075: The project with id"),
			StatusMessageRegex: "VS800075",
			Result:             true,
		},
		{
			Name:               "RandomError",
			Error:              GetError(400, "VS800075: The project with id"),
			StatusMessageRegex: "VS800076",
			Result:             false,
		},
		{
			Name:               "MissingMessage",
			Error:              azuredevops.WrappedError{},
			StatusMessageRegex: "VS800076",
			Result:             false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			result := ResponseContainsStatusMessage(tc.Error, tc.StatusMessageRegex)

			if result != tc.Result {
				t.Errorf("ResponseContainsStatusMessage returned unexpected result.")
			}
		})
	}
}

func TestResponseWasNotFound(t *testing.T) {
	cases := []struct {
		Name   string
		Error  error
		Result bool
	}{
		{
			Name:   "NoStatus",
			Error:  azuredevops.WrappedError{},
			Result: false,
		},
		{
			Name:   "404NotFound",
			Error:  GetError(404, ""),
			Result: true,
		},
		{
			Name:   "400NotFound",
			Error:  GetError(400, "VS800075: The project with id"),
			Result: true,
		},
		{
			// Not "gone" any more: a caller whose route answers this for a deleted object
			// opts in with ResponseWasNotFoundOrCode (see HttpResponse_forms_test.go).
			Name:   "400FieldNotContained",
			Error:  GetError(400, "VS402806: Work item type does not contain field"),
			Result: false,
		},
		{
			// "...or you do not have permission": it cannot tell a missing object from a missing
			// permission, so it is not "gone".
			Name:   "400WorkItemTypeNotFoundOrNoPermission",
			Error:  GetError(400, "VS1640142: Work item type not found or you do not have permission in the process"),
			Result: false,
		},
		{
			Name:   "400Different",
			Error:  GetError(400, "Some different issue"),
			Result: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			result := ResponseWasNotFound(tc.Error)

			if result != tc.Result {
				t.Errorf("ResponseWasNotFound returned unexpected result.")
			}
		})
	}
}

func GetError(statusCode int, message string) azuredevops.WrappedError {
	return azuredevops.WrappedError{
		StatusCode: &statusCode,
		Message:    &message,
	}
}
