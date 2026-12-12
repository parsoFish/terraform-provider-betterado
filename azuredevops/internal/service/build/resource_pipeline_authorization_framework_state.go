package build

// resource_pipeline_authorization_framework_state.go — the request identity, the permission
// lookup and the state mapping shared by betterado_pipeline_authorization (resource) and the
// betterado_pipeline_authorization data source.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	pipelineAuthorizationTypeRepository = "repository"
)

// pipelineAuthorizationTypes lists the resource types the pipelinepermissions route serves
// (the service answers "Resource type is invalid." for any other).
var pipelineAuthorizationTypes = []string{"endpoint", "queue", "variablegroup", "environment", "repository", "securefile", "agentpool"}

// pipelineAuthorizationTypesText is pipelineAuthorizationTypes as the schema descriptions print it.
var pipelineAuthorizationTypesText = strings.Join(pipelineAuthorizationTypes, ", ")

// pipelineAuthorizationTarget is the project, type and id of one pipelinepermissions call.
type pipelineAuthorizationTarget struct {
	project      string
	resourceType string
	resourceID   string
}

// pipelineAuthorizationTargetFor builds the call identity. A repository is addressed as
// "<project id>.<repository id>"; the call runs in pipelineProjectID when it is set.
func pipelineAuthorizationTargetFor(projectID string, pipelineProjectID types.String, resourceType, resourceID string) pipelineAuthorizationTarget {
	project := projectID
	if !pipelineProjectID.IsNull() && !pipelineProjectID.IsUnknown() && pipelineProjectID.ValueString() != "" {
		project = pipelineProjectID.ValueString()
	}
	if strings.EqualFold(resourceType, pipelineAuthorizationTypeRepository) {
		resourceID = projectID + "." + resourceID
	}
	return pipelineAuthorizationTarget{project: project, resourceType: resourceType, resourceID: resourceID}
}

func (t pipelineAuthorizationTarget) getArgs() pipelinepermissions.GetPipelinePermissionsForResourceArgs {
	return pipelinepermissions.GetPipelinePermissionsForResourceArgs{Project: &t.project, ResourceType: &t.resourceType, ResourceId: &t.resourceID}
}

// pipelineAuthorizationPermission is what one permission entry says about the authorization.
type pipelineAuthorizationPermission struct {
	authorized   bool
	authorizedBy types.String
	authorizedOn types.String
}

// pipelineAuthorizationPermissionFrom reads the entry that governs an authorization: the
// allPipelines entry when pipelineID is nil, otherwise the entry of that pipeline.
func pipelineAuthorizationPermissionFrom(result *pipelinepermissions.ResourcePipelinePermissions, pipelineID *int) pipelineAuthorizationPermission {
	none := pipelineAuthorizationPermission{authorizedBy: types.StringNull(), authorizedOn: types.StringNull()}
	if result == nil {
		return none
	}
	if pipelineID == nil {
		if result.AllPipelines == nil {
			return none
		}
		return pipelineAuthorizationEntry(result.AllPipelines.Authorized, result.AllPipelines.AuthorizedBy, result.AllPipelines.AuthorizedOn, false)
	}
	if result.Pipelines != nil {
		for _, pipe := range *result.Pipelines {
			if pipe.Id != nil && *pipe.Id == *pipelineID {
				return pipelineAuthorizationEntry(pipe.Authorized, pipe.AuthorizedBy, pipe.AuthorizedOn, true)
			}
		}
	}
	return none
}

// pipelineAuthorizationEntry maps one entry. A pipeline listed without an explicit flag is
// authorized (presence in the list is the grant); allPipelines needs the flag to be true.
func pipelineAuthorizationEntry(authorized *bool, by *webapi.IdentityRef, on *azuredevops.Time, presenceGrants bool) pipelineAuthorizationPermission {
	perm := pipelineAuthorizationPermission{authorizedBy: types.StringNull(), authorizedOn: types.StringNull()}
	if authorized == nil {
		perm.authorized = presenceGrants
	} else {
		perm.authorized = *authorized
	}
	if by != nil && by.Id != nil {
		perm.authorizedBy = types.StringValue(*by.Id)
	}
	if on != nil && !on.Time.IsZero() {
		perm.authorizedOn = types.StringValue(on.Time.UTC().Format(time.RFC3339Nano))
	}
	return perm
}

// pipelineAuthorizationFlatten returns the model with the computed attributes taken from perm.
func pipelineAuthorizationFlatten(m pipelineAuthorizationFrameworkModel, perm pipelineAuthorizationPermission) pipelineAuthorizationFrameworkModel {
	m.AuthorizedBy = perm.authorizedBy
	m.AuthorizedOn = perm.authorizedOn
	return m
}

// pipelineAuthorizationWait reads the permissions until they show the authorization, re-sending
// the write each round (the service is eventually consistent after a write). It returns the
// permission entry that shows it, or an error when ctx ends or the timeout passes.
func pipelineAuthorizationWait(
	ctx context.Context,
	clients *client.AggregatedClient,
	target pipelineAuthorizationTarget,
	pipelineID *int,
	interval, timeout time.Duration,
	resend func(context.Context) (*pipelinepermissions.ResourcePipelinePermissions, error),
) (pipelineAuthorizationPermission, error) {
	perm, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("the authorization of %s/%s to show in a read", target.resourceType, target.resourceID),
		Timeout:  retry.Or(timeout, pipelineAuthorizationPollTimeout),
		Interval: interval,
	}, func(ctx context.Context) (pipelineAuthorizationPermission, bool, error) {
		got, err := clients.PipelinePermissionsClient.GetPipelinePermissionsForResource(ctx, target.getArgs())
		if err != nil {
			return pipelineAuthorizationPermission{}, false, fmt.Errorf("reading pipeline permissions: %w", err)
		}
		if perm := pipelineAuthorizationPermissionFrom(got, pipelineID); perm.authorized {
			return perm, true, nil
		}
		if _, err := resend(ctx); err != nil {
			return pipelineAuthorizationPermission{}, false, fmt.Errorf("re-sending the authorization: %w", err)
		}
		return pipelineAuthorizationPermission{}, false, nil
	})
	if err != nil {
		return pipelineAuthorizationPermission{}, err
	}
	return perm, nil
}

// pipelineAuthorizationPollTimeout bounds how long Create waits for a read to show a write.
const pipelineAuthorizationPollTimeout = 2 * time.Minute
