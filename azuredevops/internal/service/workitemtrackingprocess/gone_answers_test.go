//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"net/http"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
)

// The answers the service gives on the process routes, read live with GETs of objects that do not
// exist. The resources and data sources of this package call utils.ResponseWasNotFound on them; this
// pins which answers mean "gone" there. No route answers 400 with VS402806 or VS1640142 for a gone
// object, and VS1640142 ("...or you do not have permission") never means gone.
func TestUnitProcessRoutes_WhichAnswersMeanGone(t *testing.T) {
	answer := func(status int, message, typeKey string) error {
		return azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String(message), TypeKey: converter.String(typeKey)}
	}
	cases := []struct {
		name string
		err  error
		gone bool
	}{
		{"field of a work item type, field missing (404 VS402645)", answer(http.StatusNotFound, "VS402645: The field Custom.NoField does not exists in work item type X", "ProcessWorkItemTypeFieldDoesNotExistException"), true},
		{"state, state missing (404 VS403087)", answer(http.StatusNotFound, "VS403087: The state 1111 does not exist", "WorkItemStateDefinitionNotFoundException"), true},
		{"field, state, rule or system controls of a missing work item type (404 VS402805)", answer(http.StatusNotFound, "VS402805: Cannot find work item type with reference name 'Custom.X'", "ProcessWorkItemTypeDoesNotExistException"), true},
		{"rule, rule missing (404, empty body)", answer(http.StatusNotFound, "", ""), true},
		{"the work item type read itself (500 VS1640142) is for witNotFound, by its type key", answer(http.StatusInternalServerError, "VS1640142: Work item type not found or you do not have permission in the process", "ProcessWorkItemTypeNotFoundException"), false},
		{"the layout of a system type (400 VS403115) is a refusal", answer(http.StatusBadRequest, "VS403115:You cannot modify form layout information for work item types", "FormLayoutInfoNotAvailableException"), false},
		{"400 VS1640142 may be a missing permission", answer(http.StatusBadRequest, "VS1640142: Work item type not found or you do not have permission in the process", ""), false},
		{"400 VS402806 says a type still references the field", answer(http.StatusBadRequest, "VS402806: Work item type does not contain field", ""), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.gone, utils.ResponseWasNotFound(tc.err))
		})
	}
	assert.True(t, witNotFound(answer(http.StatusInternalServerError, "VS1640142: Work item type not found or you do not have permission in the process", "ProcessWorkItemTypeNotFoundException")))
}
