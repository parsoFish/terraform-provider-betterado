package taskagent

import (
	"context"
	"fmt"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// secureFilePermissionResourceType is the pipeline-permissions resource type of a secure file.
	secureFilePermissionResourceType = "securefile"
	// secureFileAuthorizationTimeout bounds how long Create/Update wait for the all-pipelines
	// authorization to become visible: the permissions service is eventually consistent.
	secureFileAuthorizationTimeout = 2 * time.Minute
)

// secureFileAuthorizationPollInterval is a variable so unit tests can poll quickly.
var secureFileAuthorizationPollInterval = 2 * time.Second

// readSecureFileAuthorization reports whether every pipeline of the project may use the file.
func readSecureFileAuthorization(ctx context.Context, c *client.AggregatedClient, projectID, fileID string) (bool, error) {
	resType := secureFilePermissionResourceType
	perms, err := c.PipelinePermissionsClient.GetPipelinePermissionsForResource(ctx,
		pipelinepermissions.GetPipelinePermissionsForResourceArgs{
			Project:      &projectID,
			ResourceType: &resType,
			ResourceId:   &fileID,
		})
	if err != nil {
		return false, err
	}
	if perms == nil || perms.AllPipelines == nil || perms.AllPipelines.Authorized == nil {
		return false, nil
	}
	return *perms.AllPipelines.Authorized, nil
}

// writeSecureFileAuthorization sets the all-pipelines authorization of the file.
func writeSecureFileAuthorization(ctx context.Context, c *client.AggregatedClient, projectID, fileID string, authorized bool) error {
	resType := secureFilePermissionResourceType
	_, err := c.PipelinePermissionsClient.UpdatePipelinePermisionsForResource(ctx,
		pipelinepermissions.UpdatePipelinePermisionsForResourceArgs{
			Project:      &projectID,
			ResourceType: &resType,
			ResourceId:   &fileID,
			ResourceAuthorization: &pipelinepermissions.ResourcePipelinePermissions{
				AllPipelines: &pipelinepermissions.Permission{Authorized: converter.Bool(authorized)},
			},
		})
	return err
}

// waitForSecureFileAuthorization polls until the file's all-pipelines authorization equals want.
func waitForSecureFileAuthorization(ctx context.Context, c *client.AggregatedClient, projectID, fileID string, want bool) error {
	deadline := time.Now().Add(secureFileAuthorizationTimeout)
	for {
		got, err := readSecureFileAuthorization(ctx, c, projectID, fileID)
		if err != nil {
			return err
		}
		if got == want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("allow_access of secure file %s is still %t after %s, wanted %t",
				fileID, got, secureFileAuthorizationTimeout, want)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(secureFileAuthorizationPollInterval):
		}
	}
}
