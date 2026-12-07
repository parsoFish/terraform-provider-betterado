//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func groupDeleteTestRun(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) *resource.DeleteResponse {
	t.Helper()
	r := groupTestResource(t, mock)
	st := groupTestRawState(t, r, groupTestState())
	resp := &resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

// The service answers TF401349 while a control moved out of the group settles:
// the delete is retried until it goes through.
func TestUnitGroupResource_DeleteRetriesUnexpectedException(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	transient := azuredevops.WrappedError{TypeKey: converter.String("UnexpectedException")}
	gomock.InOrder(
		mock.EXPECT().RemoveGroup(gomock.Any(), gomock.Any()).Return(transient),
		mock.EXPECT().RemoveGroup(gomock.Any(), gomock.Any()).Return(nil),
	)

	resp := groupDeleteTestRun(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// Any other delete failure is reported at once, not retried.
func TestUnitGroupResource_DeleteOtherErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().RemoveGroup(gomock.Any(), gomock.Any()).Return(errors.New("boom")).Times(1)

	resp := groupDeleteTestRun(t, mock)
	assert.True(t, resp.Diagnostics.HasError())
}
