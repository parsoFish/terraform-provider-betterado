// Package extensionmgmtreads holds the read-only Extension Management routes
// the vendored azure-devops-go-api extensionmanagement client does not expose:
// ExtensionStates and the two ExtensionScopes routes. It lives outside
// "internal" because azdosdkmocks depends on it.
package extensionmgmtreads

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
)

// ResourceAreaId is the Extension Management resource area.
var ResourceAreaId, _ = uuid.Parse("6c2b0933-3600-42ae-bf8b-93d4f7e83594") //nolint:errcheck

const (
	// extensionStatesLocationID is the ExtensionStates route.
	extensionStatesLocationID = "92755d3d-9a8a-42b3-8a4d-87359fe5aa93"
	// extensionScopesLocationID is the ExtensionScopes route (by extension id).
	extensionScopesLocationID = "df4ee8a9-78b2-4b56-b91e-4de5845819b5"
	// extensionScopesByNameLocationID is the ExtensionScopesByName route.
	extensionScopesByNameLocationID = "a60ac636-f0e8-4676-8ebf-015937a7dcde"

	extensionStatesAPIVersion = "7.1-preview.2"
	extensionScopesAPIVersion = "7.1-preview.1"
)

// Client is the set of read-only routes served by this package.
type Client interface {
	// [Preview API] List the state of every installed extension.
	GetExtensionStates(context.Context, GetExtensionStatesArgs) (*[]extensionmanagement.ExtensionState, error)
	// [Preview API] List the scopes an extension requests, by extension id.
	GetExtensionScopes(context.Context, GetExtensionScopesArgs) (*[]extensionmanagement.Scope, error)
	// [Preview API] List the scopes a specific extension version requests, by publisher and extension name.
	GetExtensionScopesByName(context.Context, GetExtensionScopesByNameArgs) (*[]extensionmanagement.Scope, error)
}

// ClientImpl talks to the Extension Management service.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient resolves the Extension Management host and returns a Client.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

// GetExtensionStatesArgs are the arguments of GetExtensionStates.
type GetExtensionStatesArgs struct {
	// (optional) If true (the default), include disabled extensions in the results.
	IncludeDisabled *bool
	// (optional) If true, include installed extensions in an error state in the results.
	IncludeErrors *bool
	// (optional) If true, include installation issues in the results.
	IncludeInstallationIssues *bool
	// (optional) If true, always fetch fresh state instead of a cached copy.
	ForceRefresh *bool
}

// GetExtensionStates lists the state of every installed extension.
func (client *ClientImpl) GetExtensionStates(ctx context.Context, args GetExtensionStatesArgs) (*[]extensionmanagement.ExtensionState, error) {
	queryParams := url.Values{}
	if args.IncludeDisabled != nil {
		queryParams.Add("includeDisabled", strconv.FormatBool(*args.IncludeDisabled))
	}
	if args.IncludeErrors != nil {
		queryParams.Add("includeErrors", strconv.FormatBool(*args.IncludeErrors))
	}
	if args.IncludeInstallationIssues != nil {
		queryParams.Add("includeInstallationIssues", strconv.FormatBool(*args.IncludeInstallationIssues))
	}
	if args.ForceRefresh != nil {
		queryParams.Add("forceRefresh", strconv.FormatBool(*args.ForceRefresh))
	}
	locationID, err := uuid.Parse(extensionStatesLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, extensionStatesAPIVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []extensionmanagement.ExtensionState
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// GetExtensionScopesArgs are the arguments of GetExtensionScopes.
type GetExtensionScopesArgs struct {
	// (required) The extension id.
	ExtensionId *string
}

// GetExtensionScopes lists the scopes an extension requests, by extension id.
func (client *ClientImpl) GetExtensionScopes(ctx context.Context, args GetExtensionScopesArgs) (*[]extensionmanagement.Scope, error) {
	if args.ExtensionId == nil || *args.ExtensionId == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.ExtensionId"}
	}
	routeValues := map[string]string{"extensionId": *args.ExtensionId}
	return client.getScopes(ctx, extensionScopesLocationID, routeValues)
}

// GetExtensionScopesByNameArgs are the arguments of GetExtensionScopesByName.
type GetExtensionScopesByNameArgs struct {
	// (required) Name of the publisher.
	PublisherName *string
	// (required) Name of the extension.
	ExtensionName *string
	// (required) Version of the extension.
	Version *string
}

// GetExtensionScopesByName lists the scopes a specific extension version requests.
func (client *ClientImpl) GetExtensionScopesByName(ctx context.Context, args GetExtensionScopesByNameArgs) (*[]extensionmanagement.Scope, error) {
	if args.PublisherName == nil || *args.PublisherName == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PublisherName"}
	}
	if args.ExtensionName == nil || *args.ExtensionName == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.ExtensionName"}
	}
	if args.Version == nil || *args.Version == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Version"}
	}
	routeValues := map[string]string{
		"publisherName": *args.PublisherName,
		"extensionName": *args.ExtensionName,
		"version":       *args.Version,
	}
	return client.getScopes(ctx, extensionScopesByNameLocationID, routeValues)
}

func (client *ClientImpl) getScopes(ctx context.Context, location string, routeValues map[string]string) (*[]extensionmanagement.Scope, error) {
	locationID, err := uuid.Parse(location)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, extensionScopesAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []extensionmanagement.Scope
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}
