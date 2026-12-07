// Package releaseruntimereads is a small client for three read-only routes of
// the release (vsrm) host that the vendored release SDK has models for and no
// method: the change history of a release, the issues recorded for a build and
// the tags of a release.
package releaseruntimereads

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

const (
	// releaseHistoryLocationID is the resource location of GET releases/{releaseId}/history.
	releaseHistoryLocationID = "23f461c8-629a-4144-a076-3054fa5f268a"
	// releaseBuildIssuesLocationID is the resource location of GET issues/{buildId}.
	releaseBuildIssuesLocationID = "cd42261a-f5c6-41c8-9259-f078989b9f25"
	// releaseTagsLocationID is the resource location of GET releases/{releaseId}/tags.
	releaseTagsLocationID = "c5b602b6-d1b3-4363-8a51-94384f78068f"

	releaseRuntimeReadsAPIVersion = "7.1"
)

// Client reads release runtime data the release SDK cannot.
type Client interface {
	// GetReleaseHistory returns the change history of a release.
	GetReleaseHistory(ctx context.Context, args GetReleaseHistoryArgs) (*[]release.ReleaseRevision, error)
	// GetBuildIssues returns the issues recorded for a build by the release triggers.
	GetBuildIssues(ctx context.Context, args GetBuildIssuesArgs) (*[]release.Issue, error)
	// GetReleaseTags returns the tags of a release.
	GetReleaseTags(ctx context.Context, args GetReleaseTagsArgs) (*[]string, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient binds the client to the host that serves the release resource area
// (vsrm.dev.azure.com on Azure DevOps Services).
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	releaseHost, err := connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *releaseHost}, nil
}

// GetReleaseHistoryArgs are the arguments of GetReleaseHistory.
type GetReleaseHistoryArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the release.
	ReleaseId *int
}

// GetBuildIssuesArgs are the arguments of GetBuildIssues.
type GetBuildIssuesArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the build.
	BuildId *int
}

// GetReleaseTagsArgs are the arguments of GetReleaseTags.
type GetReleaseTagsArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the release.
	ReleaseId *int
}

func releaseRuntimeReadsRoute(project *string, key, routeKey string, id *int, location string) (map[string]string, uuid.UUID, error) {
	if project == nil || *project == "" {
		return nil, uuid.Nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if id == nil {
		return nil, uuid.Nil, &azuredevops.ArgumentNilError{ArgumentName: "args." + key}
	}
	locationID, err := uuid.Parse(location)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("parsing resource location id %q: %w", location, err)
	}
	return map[string]string{"project": *project, routeKey: strconv.Itoa(*id)}, locationID, nil
}

func (client *ClientImpl) GetReleaseHistory(ctx context.Context, args GetReleaseHistoryArgs) (*[]release.ReleaseRevision, error) {
	routeValues, locationID, err := releaseRuntimeReadsRoute(args.Project, "ReleaseId", "releaseId", args.ReleaseId, releaseHistoryLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, releaseRuntimeReadsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []release.ReleaseRevision
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

func (client *ClientImpl) GetBuildIssues(ctx context.Context, args GetBuildIssuesArgs) (*[]release.Issue, error) {
	routeValues, locationID, err := releaseRuntimeReadsRoute(args.Project, "BuildId", "buildId", args.BuildId, releaseBuildIssuesLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, releaseRuntimeReadsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []release.Issue
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

func (client *ClientImpl) GetReleaseTags(ctx context.Context, args GetReleaseTagsArgs) (*[]string, error) {
	routeValues, locationID, err := releaseRuntimeReadsRoute(args.Project, "ReleaseId", "releaseId", args.ReleaseId, releaseTagsLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, releaseRuntimeReadsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []string
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}
