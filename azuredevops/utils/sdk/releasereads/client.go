// Package releasereads holds the read-only calls of the release service (the
// vsrm host) that the vendored release SDK does not have: the artifact type
// catalog, the changes of a release, the environment (stage) template list and
// the where-used listing of definition environments.
package releasereads

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// Locations and versions of the four routes (7.1 released versions).
var (
	artifactTypesLocationID          = uuid.MustParse("8efc2a3c-1fc8-4f6d-9822-75e98cecb48f")
	releaseChangesLocationID         = uuid.MustParse("8dcf9fe9-ca37-4113-8ee1-37928e98407c")
	environmentTemplatesLocationID   = uuid.MustParse("6b03b696-824e-4479-8eb2-6644a51aba89")
	definitionEnvironmentsLocationID = uuid.MustParse("12b5d21a-f54c-430e-a8c1-7515d196890e")
)

const (
	artifactTypesAPIVersion          = "7.1-preview.1"
	releaseChangesAPIVersion         = "7.1-preview.1"
	environmentTemplatesAPIVersion   = "7.1-preview.4"
	definitionEnvironmentsAPIVersion = "7.1-preview.1"
)

// Client reads the release routes the SDK lacks.
type Client interface {
	// GetArtifactTypes returns the artifact type catalog of the project.
	GetArtifactTypes(context.Context, GetArtifactTypesArgs) (*[]release.ArtifactTypeDefinition, error)
	// GetReleaseChanges returns the changes (commits) associated with a release.
	GetReleaseChanges(context.Context, GetReleaseChangesArgs) (*[]release.Change, error)
	// ListEnvironmentTemplates returns the stage templates of the project, built-in ones too.
	ListEnvironmentTemplates(context.Context, ListEnvironmentTemplatesArgs) (*[]release.ReleaseDefinitionEnvironmentTemplate, error)
	// GetDefinitionEnvironments returns the definition environments that use a task group
	// or match property filters.
	GetDefinitionEnvironments(context.Context, GetDefinitionEnvironmentsArgs) (*[]release.DefinitionEnvironmentReference, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient binds a client to the host that serves the release resource area
// (vsrm.dev.azure.com on Azure DevOps Services).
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

// GetArtifactTypes implements Client.
func (c *ClientImpl) GetArtifactTypes(ctx context.Context, args GetArtifactTypesArgs) (*[]release.ArtifactTypeDefinition, error) {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, artifactTypesLocationID, artifactTypesAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out []release.ArtifactTypeDefinition
	err = c.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}

// GetReleaseChanges implements Client.
func (c *ClientImpl) GetReleaseChanges(ctx context.Context, args GetReleaseChangesArgs) (*[]release.Change, error) {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	if args.ReleaseID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ReleaseID"}
	}
	routeValues["releaseId"] = strconv.Itoa(*args.ReleaseID)

	query := url.Values{}
	if args.BaseReleaseID != nil {
		query.Add("baseReleaseId", strconv.Itoa(*args.BaseReleaseID))
	}
	if args.Top != nil {
		query.Add("$top", strconv.Itoa(*args.Top))
	}
	if args.ArtifactAlias != nil && *args.ArtifactAlias != "" {
		query.Add("artifactAlias", *args.ArtifactAlias)
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, releaseChangesLocationID, releaseChangesAPIVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out []release.Change
	err = c.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}

// ListEnvironmentTemplates implements Client.
func (c *ClientImpl) ListEnvironmentTemplates(ctx context.Context, args ListEnvironmentTemplatesArgs) (*[]release.ReleaseDefinitionEnvironmentTemplate, error) {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if args.IsDeleted != nil {
		query.Add("isDeleted", strconv.FormatBool(*args.IsDeleted))
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, environmentTemplatesLocationID, environmentTemplatesAPIVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out []release.ReleaseDefinitionEnvironmentTemplate
	err = c.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}

// GetDefinitionEnvironments implements Client.
func (c *ClientImpl) GetDefinitionEnvironments(ctx context.Context, args GetDefinitionEnvironmentsArgs) (*[]release.DefinitionEnvironmentReference, error) {
	routeValues, err := projectRoute(args.Project)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if args.TaskGroupID != nil && *args.TaskGroupID != uuid.Nil {
		query.Add("taskGroupId", args.TaskGroupID.String())
	}
	if args.PropertyFilters != nil && len(*args.PropertyFilters) > 0 {
		query.Add("propertyFilters", strings.Join(*args.PropertyFilters, ","))
	}
	if len(query) == 0 {
		// The service answers 400 "Task group ID or property filters must be specified".
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.TaskGroupID or args.PropertyFilters"}
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, definitionEnvironmentsLocationID, definitionEnvironmentsAPIVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out []release.DefinitionEnvironmentReference
	err = c.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}
