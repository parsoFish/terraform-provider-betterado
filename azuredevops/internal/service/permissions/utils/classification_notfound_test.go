//go:build all || utils || classification_helper

package utils

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// A path under a root that has no children means the node is gone: callers must
// be able to tell that apart from a failed request.
func TestClassificationNode_CreateToken_PathUnderChildlessRootIsNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(&workitemtracking.WorkItemClassificationNode{Identifier: converter.UUID(iterationRootID)}, nil)

	_, err := CreateClassificationNodeSecurityToken(context.Background(), wit, workitemtracking.TreeStructureGroupValues.Areas, iterationProjectID, "Team")

	assert.ErrorIs(t, err, ErrClassificationNodeNotFound)
}
