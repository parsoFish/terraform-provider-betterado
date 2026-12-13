package taskagent

import (
	"context"
	"fmt"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// secureFilePermissionResourceType is the pipeline-permissions resource type of a secure file.
	secureFilePermissionResourceType = "securefile"
)

// secureFileAuthorizationPollInterval is a variable so unit tests can poll quickly.
var secureFileAuthorizationPollInterval time.Duration // zero: the retry package's default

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
	var got bool
	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("allow_access of secure file %s to be %t", fileID, want),
		Timeout:  secureFileAuthorizationTimeout,
		Interval: secureFileAuthorizationPollInterval,
	}, func(ctx context.Context) (bool, error) {
		var err error
		got, err = readSecureFileAuthorization(ctx, c, projectID, fileID)
		return got == want, err
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		return fmt.Sprintf("allow_access of secure file %s is still %t after %s, wanted %t", fileID, got, timeout.Timeout, want)
	})
}

// secureFileAuthorizationTimeout bounds how long a write waits for the authorization to show.
const secureFileAuthorizationTimeout = 2 * time.Minute
