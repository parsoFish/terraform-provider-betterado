// Package releasetracking is a small read client for release routes the vendored
// release SDK has no method for: the source branches and tags of release
// definitions, the deployment tracking record of a deployment resource and the
// task list of a release environment. Every call is a GET on the host that serves
// the release resource area (vsrm.dev.azure.com on Azure DevOps Services).
package releasetracking

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

var (
	// sourceBranchesLocationID is {project}/_apis/release/definitions/{definitionId}/sourcebranches.
	sourceBranchesLocationID = uuid.MustParse("0e5def23-78b3-461f-8198-1558f25041c8")
	// projectTagsLocationID is {project}/_apis/release/tags.
	projectTagsLocationID = uuid.MustParse("86cee25a-68ba-4ba3-9171-8ad6ffc6df93")
	// definitionTagsLocationID is {project}/_apis/release/definitions/{releaseDefinitionId}/tags/{*tag}.
	definitionTagsLocationID = uuid.MustParse("3d21b4c8-c32e-45b2-a7cb-770a369012f4")
	// deploymentResourceLocationID is {project}/_apis/DeploymentTracking/deploymentresources/{resourceId}.
	deploymentResourceLocationID = uuid.MustParse("e3c30451-f373-45bf-9cf5-afe941256aad")
	// environmentTasksLocationID is {project}/_apis/release/releases/{releaseId}/environments/{environmentId}/tasks.
	environmentTasksLocationID = uuid.MustParse("36b276e0-3c70-4320-a63c-1a2e1466a0d1")
	// deployPhaseTasksLocationID is the same route below deployPhases/{releaseDeployPhaseId}.
	deployPhaseTasksLocationID = uuid.MustParse("4259191d-4b0a-4409-9fb3-09f22ab9bc47")
)

const (
	// apiVersionV1 is the released version of the routes of resource version 1 (7.1).
	apiVersionV1 = "7.1-preview.1"
	// apiVersionV2 is the released version of the routes of resource version 2 (7.1).
	apiVersionV2 = "7.1-preview.2"
)

// Client reads the release routes this package covers.
type Client interface {
	// GetSourceBranches returns the source branches of the artifacts of a release definition.
	GetSourceBranches(ctx context.Context, args GetSourceBranchesArgs) ([]string, error)
	// GetProjectTags returns every tag in use on a release definition of the project.
	GetProjectTags(ctx context.Context, args GetProjectTagsArgs) ([]string, error)
	// GetDefinitionTags returns the tags of one release definition.
	GetDefinitionTags(ctx context.Context, args GetDefinitionTagsArgs) ([]string, error)
	// GetDeploymentResource returns the deployment tracking record as the service sent it (JSON).
	GetDeploymentResource(ctx context.Context, args GetDeploymentResourceArgs) ([]byte, error)
	// GetEnvironmentTasks returns the tasks of a release environment, or of one of its deploy phases.
	GetEnvironmentTasks(ctx context.Context, args GetEnvironmentTasksArgs) ([]release.ReleaseTask, error)
}

// GetSourceBranchesArgs are the arguments of GetSourceBranches.
type GetSourceBranchesArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the release definition.
	DefinitionID *int
}

// GetProjectTagsArgs are the arguments of GetProjectTags.
type GetProjectTagsArgs struct {
	// (required) Project ID or project name.
	Project *string
}

// GetDefinitionTagsArgs are the arguments of GetDefinitionTags.
type GetDefinitionTagsArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the release definition.
	DefinitionID *int
}

// GetDeploymentResourceArgs are the arguments of GetDeploymentResource.
type GetDeploymentResourceArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the deployment resource.
	ResourceID *int
}

// GetEnvironmentTasksArgs are the arguments of GetEnvironmentTasks.
type GetEnvironmentTasksArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the release.
	ReleaseID *int
	// (required) Id of the release environment.
	EnvironmentID *int
	// (optional) Id of a deploy phase: lists the tasks of that phase instead of the environment.
	DeployPhaseID *int
	// (optional) Deployment attempt of the environment; the service defaults to the latest.
	AttemptID *int
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient binds a client to the host that serves the release resource area.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	releaseHost, err := connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *releaseHost}, nil
}

func projectRoute(project *string) (map[string]string, error) {
	if project == nil || *project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	return map[string]string{"project": *project}, nil
}

func addIntRoute(route map[string]string, key, argName string, value *int) error {
	if value == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: argName}
	}
	route[key] = strconv.Itoa(*value)
	return nil
}

func (c *ClientImpl) GetSourceBranches(ctx context.Context, args GetSourceBranchesArgs) ([]string, error) {
	route, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	if err := addIntRoute(route, "definitionId", "args.DefinitionID", args.DefinitionID); err != nil {
		return nil, err
	}
	return c.getStrings(ctx, sourceBranchesLocationID, apiVersionV1, route, "source branches")
}

func (c *ClientImpl) GetProjectTags(ctx context.Context, args GetProjectTagsArgs) ([]string, error) {
	route, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	return c.getStrings(ctx, projectTagsLocationID, apiVersionV1, route, "release definition tags")
}

func (c *ClientImpl) GetDefinitionTags(ctx context.Context, args GetDefinitionTagsArgs) ([]string, error) {
	route, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	if err := addIntRoute(route, "releaseDefinitionId", "args.DefinitionID", args.DefinitionID); err != nil {
		return nil, err
	}
	return c.getStrings(ctx, definitionTagsLocationID, apiVersionV1, route, "release definition tags")
}

func (c *ClientImpl) getStrings(ctx context.Context, location uuid.UUID, version string, route map[string]string, what string) ([]string, error) {
	resp, err := c.Client.Send(ctx, http.MethodGet, location, version, route, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var values []string
	if err := c.Client.UnmarshalCollectionBody(resp, &values); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", what, err)
	}
	return values, nil
}

func (c *ClientImpl) GetDeploymentResource(ctx context.Context, args GetDeploymentResourceArgs) ([]byte, error) {
	route, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	if err := addIntRoute(route, "resourceId", "args.ResourceID", args.ResourceID); err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, deploymentResourceLocationID, apiVersionV1, route, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the deployment resource: %w", err)
	}
	return body, nil
}

func (c *ClientImpl) GetEnvironmentTasks(ctx context.Context, args GetEnvironmentTasksArgs) ([]release.ReleaseTask, error) {
	route, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	if err := addIntRoute(route, "releaseId", "args.ReleaseID", args.ReleaseID); err != nil {
		return nil, err
	}
	if err := addIntRoute(route, "environmentId", "args.EnvironmentID", args.EnvironmentID); err != nil {
		return nil, err
	}
	location := environmentTasksLocationID
	if args.DeployPhaseID != nil {
		route["releaseDeployPhaseId"] = strconv.Itoa(*args.DeployPhaseID)
		location = deployPhaseTasksLocationID
	}
	query := url.Values{}
	if args.AttemptID != nil {
		query.Add("attemptId", strconv.Itoa(*args.AttemptID))
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, location, apiVersionV2, route, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var tasks []release.ReleaseTask
	if err := c.Client.UnmarshalCollectionBody(resp, &tasks); err != nil {
		return nil, fmt.Errorf("decoding release tasks: %w", err)
	}
	return tasks, nil
}
