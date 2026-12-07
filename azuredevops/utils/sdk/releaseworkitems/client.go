// Package releaseworkitems is a minimal client for the release work items route
// (GET {project}/_apis/release/releases/{releaseId}/workitems), which the
// vendored release SDK has the model for (ReleaseWorkItemRef) but no client
// method.
package releaseworkitems

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

const (
	locationID = "4f165cc0-875c-4768-b148-f12f78769fab"
	apiVersion = "7.1"
)

// Client reads the work items linked to a release.
type Client interface {
	GetReleaseWorkItemsRefs(ctx context.Context, args GetReleaseWorkItemsRefsArgs) ([]release.ReleaseWorkItemRef, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the host that serves the release resource area
// (vsrm.dev.azure.com on Azure DevOps Services). The host is resolved on the
// first call, so configuring the provider costs no extra request.
func NewClient(connection *azuredevops.Connection) Client {
	return &lazyClient{connection: connection}
}

// GetReleaseWorkItemsRefsArgs are the arguments of GetReleaseWorkItemsRefs.
type GetReleaseWorkItemsRefsArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the release.
	ReleaseId *int
	// (optional) Id of a base release: only work items new since that release are returned.
	BaseReleaseId *int
	// (optional) Maximum number of work items to return.
	Top *int
	// (optional) Alias of the artifact whose work items are returned.
	ArtifactAlias *string
}

func (c *ClientImpl) GetReleaseWorkItemsRefs(ctx context.Context, args GetReleaseWorkItemsRefsArgs) ([]release.ReleaseWorkItemRef, error) {
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if args.ReleaseId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ReleaseId"}
	}
	routeValues := map[string]string{
		"project":   *args.Project,
		"releaseId": strconv.Itoa(*args.ReleaseId),
	}
	query := url.Values{}
	if args.BaseReleaseId != nil {
		query.Add("baseReleaseId", strconv.Itoa(*args.BaseReleaseId))
	}
	if args.Top != nil {
		query.Add("$top", strconv.Itoa(*args.Top))
	}
	if args.ArtifactAlias != nil && *args.ArtifactAlias != "" {
		query.Add("artifactAlias", *args.ArtifactAlias)
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(locationID), apiVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var refs []release.ReleaseWorkItemRef
	if err := c.Client.UnmarshalCollectionBody(resp, &refs); err != nil {
		return nil, fmt.Errorf("decoding release work items: %w", err)
	}
	return refs, nil
}

// lazyClient resolves the release host when first used.
type lazyClient struct {
	connection *azuredevops.Connection
}

func (l *lazyClient) GetReleaseWorkItemsRefs(ctx context.Context, args GetReleaseWorkItemsRefsArgs) ([]release.ReleaseWorkItemRef, error) {
	host, err := l.connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, fmt.Errorf("resolving the release host: %w", err)
	}
	return (&ClientImpl{Client: *host}).GetReleaseWorkItemsRefs(ctx, args)
}
