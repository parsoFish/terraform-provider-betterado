package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// queuePermissionResourceType is the pipeline-permissions resource type of an agent queue.
	queuePermissionResourceType = "queue"
	// queueAuthorizationTimeout bounds how long Create/Update wait for the all-pipelines
	// authorization to become visible: the permissions service is eventually consistent.
	queueAuthorizationTimeout = 2 * time.Minute
)

// queueAuthorizationPollInterval is a variable so unit tests can poll quickly.
var queueAuthorizationPollInterval = 2 * time.Second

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
	deadline := time.Now().Add(queueAuthorizationTimeout)
	for {
		got, err := readQueueAuthorization(ctx, c, projectID, queueID)
		if err != nil {
			return err
		}
		if got == want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("authorize_pipelines of queue %d is still %t after %s, wanted %t",
				queueID, got, queueAuthorizationTimeout, want)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(queueAuthorizationPollInterval):
		}
	}
}
