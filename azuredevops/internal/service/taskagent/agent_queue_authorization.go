package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// queuePermissionResourceType is the pipeline-permissions resource type of an agent queue.
	queuePermissionResourceType = "queue"
)

// queueAuthorizationPollInterval is a variable so unit tests can poll quickly.
var queueAuthorizationPollInterval time.Duration // zero: the retry package's default

// readQueueAuthorization reports whether every pipeline of the project is authorized
// to use the queue (the "authorize for all pipelines" toggle of the queue).
func readQueueAuthorization(ctx context.Context, c *client.AggregatedClient, projectID string, queueID int) (bool, error) {
	resType := queuePermissionResourceType
	resID := strconv.Itoa(queueID)
	perms, err := c.PipelinePermissionsClient.GetPipelinePermissionsForResource(ctx,
		pipelinepermissions.GetPipelinePermissionsForResourceArgs{
			Project:      &projectID,
			ResourceType: &resType,
			ResourceId:   &resID,
		})
	if err != nil {
		return false, err
	}
	if perms == nil || perms.AllPipelines == nil || perms.AllPipelines.Authorized == nil {
		return false, nil
	}
	return *perms.AllPipelines.Authorized, nil
}

// writeQueueAuthorization sets the all-pipelines authorization of the queue.
func writeQueueAuthorization(ctx context.Context, c *client.AggregatedClient, projectID string, queueID int, authorized bool) error {
	resType := queuePermissionResourceType
	resID := strconv.Itoa(queueID)
	_, err := c.PipelinePermissionsClient.UpdatePipelinePermisionsForResource(ctx,
		pipelinepermissions.UpdatePipelinePermisionsForResourceArgs{
			Project:      &projectID,
			ResourceType: &resType,
			ResourceId:   &resID,
			ResourceAuthorization: &pipelinepermissions.ResourcePipelinePermissions{
				AllPipelines: &pipelinepermissions.Permission{Authorized: converter.Bool(authorized)},
			},
		})
	return err
}

// waitForQueueAuthorization polls until the queue's all-pipelines authorization equals want.
func waitForQueueAuthorization(ctx context.Context, c *client.AggregatedClient, projectID string, queueID int, want bool) error {
	var got bool
	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("authorize_pipelines of queue %d to be %t", queueID, want),
		Timeout:  queueAuthorizationTimeout,
		Interval: queueAuthorizationPollInterval,
	}, func(ctx context.Context) (bool, error) {
		var err error
		got, err = readQueueAuthorization(ctx, c, projectID, queueID)
		return got == want, err
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		return fmt.Sprintf("authorize_pipelines of queue %d is still %t after %s, wanted %t", queueID, got, timeout.Timeout, want)
	})
}

// queueAuthorizationTimeout bounds how long Create/Update wait for the all-pipelines
// authorization to become visible: the permissions service is eventually consistent.
const queueAuthorizationTimeout = 2 * time.Minute
