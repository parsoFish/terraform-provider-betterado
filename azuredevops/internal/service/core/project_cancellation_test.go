//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/operations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func projectCancellationState(t *testing.T, timeouts map[string]string) tfsdk.State {
	t.Helper()
	state := nullProjectModel()
	state.ID = types.StringValue(testProjectID.String())
	if timeouts != nil {
		state.Timeouts = timeoutsObject(t, timeouts)
	}
	return tfsdk.State{Schema: projectSchema(t), Raw: rawOfProject(t, state)}
}

// A cancelled apply (Ctrl-C) must reach the call to the service: the mock answers with the
// error of the context it was handed, which is what the SDK's HTTP call returns.
func TestProjectResource_ACancelledReadReachesTheServiceCall(t *testing.T) {
	r, m := newProjectResource(t)
	var received error
	m.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ core.GetProjectArgs) (*core.TeamProject, error) {
			received = ctx.Err()
			return nil, ctx.Err()
		},
	)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	resp := &resource.ReadResponse{State: projectCancellationState(t, nil)}
	r.Read(ctx, resource.ReadRequest{State: projectCancellationState(t, nil)}, resp)

	require.ErrorIs(t, received, context.Canceled)
	require.True(t, resp.Diagnostics.HasError(), "a cancelled read is an error, never 'gone'")
	assert.False(t, resp.State.Raw.IsNull())
}

// The timeouts block bounds every call of the operation: the context the service call gets
// carries the configured deadline.
func TestProjectResource_TheTimeoutsBlockBoundsTheCallsOfTheOperation(t *testing.T) {
	deadlineOf := func(t *testing.T, capture *time.Duration) func(context.Context) {
		return func(ctx context.Context) {
			deadline, ok := ctx.Deadline()
			require.True(t, ok, "the call carries a deadline")
			*capture = time.Until(deadline)
		}
	}
	inRange := func(t *testing.T, got, configured time.Duration) {
		t.Helper()
		assert.Greater(t, got, configured-time.Minute)
		assert.LessOrEqual(t, got, configured)
	}

	t.Run("Read", func(t *testing.T) {
		r, m := newProjectResource(t)
		var left time.Duration
		capture := deadlineOf(t, &left)
		m.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, _ core.GetProjectArgs) (*core.TeamProject, error) {
				capture(ctx)
				return nil, errors.New("stop here")
			},
		)
		resp := &resource.ReadResponse{State: projectCancellationState(t, map[string]string{"read": "42m"})}
		r.Read(context.Background(), resource.ReadRequest{State: projectCancellationState(t, map[string]string{"read": "42m"})}, resp)
		inRange(t, left, 42*time.Minute)
	})

	t.Run("Delete", func(t *testing.T) {
		r, m := newProjectResource(t)
		var left time.Duration
		capture := deadlineOf(t, &left)
		m.core.EXPECT().QueueDeleteProject(gomock.Any(), gomock.Any()).
			Return(&operations.OperationReference{Id: &testOperation}, nil)
		failed := operations.OperationStatusValues.Failed
		m.ops.EXPECT().GetOperation(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, _ operations.GetOperationArgs) (*operations.Operation, error) {
				capture(ctx)
				return &operations.Operation{Status: &failed}, nil
			},
		)
		state := projectCancellationState(t, map[string]string{"delete": "37m"})
		resp := &resource.DeleteResponse{State: state}
		r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
		require.True(t, resp.Diagnostics.HasError())
		inRange(t, left, 37*time.Minute)
	})
}

func TestProjectWaitTimeLeft_TheOperationsDeadlineGoverns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	left := projectWaitTimeLeft(ctx, time.Hour)
	assert.Greater(t, left, 9*time.Minute)
	assert.LessOrEqual(t, left, 10*time.Minute, "never longer than what the operation has left")
	assert.Equal(t, time.Hour, projectWaitTimeLeft(context.Background(), time.Hour), "no deadline: the configured bound")
}
