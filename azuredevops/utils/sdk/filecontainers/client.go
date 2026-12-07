// Package filecontainers is a minimal read client for file containers and
// their items (resources area, Containers route). The vendored filecontainer
// SDK cannot decode the containers the service returns (size is -1) and is
// not used for that reason.
package filecontainers

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	locationID = "e4f5c81e-e250-447b-9fef-bd48471bea5e"
	apiVersion = "7.1-preview.4"
)

// ListContainersArgs filter the container list; empty fields are not sent.
type ListContainersArgs struct {
	// Scope is the scope (often the project id) the containers belong to.
	Scope string
	// ArtifactURIs is a comma separated list of artifact URIs.
	ArtifactURIs string
}

// ListItemsArgs select the items of one container.
type ListItemsArgs struct {
	ContainerID uint64
	// Scope is the scope (often the project id) of the container.
	Scope string
	// ItemPath limits the result to the item at the path and its descendants.
	ItemPath string
	// IsShallow lists only the direct children of ItemPath.
	IsShallow bool
	// IncludeBlobMetadata asks for the blob store references of the files.
	IncludeBlobMetadata bool
}

// Client reads file containers.
type Client interface {
	ListContainers(ctx context.Context, args ListContainersArgs) ([]Container, error)
	ListItems(ctx context.Context, args ListItemsArgs) ([]Item, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// ListContainers implements Client.
func (c *ClientImpl) ListContainers(ctx context.Context, args ListContainersArgs) ([]Container, error) {
	query := url.Values{}
	if args.Scope != "" {
		query.Set("scope", args.Scope)
	}
	if args.ArtifactURIs != "" {
		query.Set("artifactUris", args.ArtifactURIs)
	}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, nil, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var containers []Container
	if err := c.Client.UnmarshalCollectionBody(resp, &containers); err != nil {
		return nil, err
	}
	return containers, nil
}

// ListItems implements Client.
func (c *ClientImpl) ListItems(ctx context.Context, args ListItemsArgs) ([]Item, error) {
	query := url.Values{}
	if args.Scope != "" {
		query.Set("scope", args.Scope)
	}
	if args.ItemPath != "" {
		query.Set("itemPath", args.ItemPath)
	}
	if args.IsShallow {
		query.Set("isShallow", "true")
	}
	if args.IncludeBlobMetadata {
		query.Set("includeBlobMetadata", "true")
	}
	route := map[string]string{"containerId": strconv.FormatUint(args.ContainerID, 10)}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, route, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var items []Item
	if err := c.Client.UnmarshalCollectionBody(resp, &items); err != nil {
		return nil, err
	}
	return items, nil
}
