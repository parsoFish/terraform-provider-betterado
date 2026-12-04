// Package extensionmanagementextras reads what the vendored extensionmanagement client cannot:
// the marketplaceBaseUri the service returns on an installed extension, the installation issues of
// the by-name route, and the extension-states route (lastVersionCheck).
//
// This package cannot be under "internal": the unit tests of the extension package fake its Client.
package extensionmanagementextras

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
)

const (
	extensionAPIVersion = "7.1-preview.1"

	// installedExtensionByNameLocation is the location id of installedextensionsbyname.
	installedExtensionByNameLocation = "fb0da285-f23e-4b56-8b53-3ef5f9f6de66"
	// extensionStatesLocation is the location id of extensionstates.
	extensionStatesLocation = "92755d3d-9a8a-42b3-8a4d-87359fe5aa93"
)

// InstalledExtension is the SDK model plus the field the SDK model lacks.
type InstalledExtension struct {
	extensionmanagement.InstalledExtension
	// Uri of the marketplace assets of this version, returned by the service on every installed extension.
	MarketplaceBaseUri *string `json:"marketplaceBaseUri,omitempty"`
}

type Client interface {
	// GetInstalledExtensionByName reads one installed extension, with its files and installation issues.
	GetInstalledExtensionByName(context.Context, GetInstalledExtensionByNameArgs) (*InstalledExtension, error)
	// GetExtensionStates lists the state (including lastVersionCheck) of every installed extension.
	GetExtensionStates(context.Context) (*[]extensionmanagement.ExtensionState, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, extensionmanagement.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

// GetInstalledExtensionByNameArgs are the arguments of GetInstalledExtensionByName.
type GetInstalledExtensionByNameArgs struct {
	// (required) Name of the publisher.
	PublisherName *string
	// (required) Name of the extension.
	ExtensionName *string
	// (optional) Which files are returned in the files array: '*' for all, or a list of asset types.
	AssetTypes *[]string
	// (optional) Ask for the installation issues in installState.
	IncludeInstallationIssues *bool
}

func (client *ClientImpl) GetInstalledExtensionByName(ctx context.Context, args GetInstalledExtensionByNameArgs) (*InstalledExtension, error) {
	routeValues := make(map[string]string)
	if args.PublisherName == nil || *args.PublisherName == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PublisherName"}
	}
	routeValues["publisherName"] = *args.PublisherName
	if args.ExtensionName == nil || *args.ExtensionName == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.ExtensionName"}
	}
	routeValues["extensionName"] = *args.ExtensionName

	queryParams := url.Values{}
	if args.AssetTypes != nil {
		queryParams.Add("assetTypes", strings.Join(*args.AssetTypes, ":"))
	}
	if args.IncludeInstallationIssues != nil {
		queryParams.Add("includeInstallationIssues", strconv.FormatBool(*args.IncludeInstallationIssues))
	}
	locationID, err := uuid.Parse(installedExtensionByNameLocation)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, extensionAPIVersion, routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue InstalledExtension
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

func (client *ClientImpl) GetExtensionStates(ctx context.Context) (*[]extensionmanagement.ExtensionState, error) {
	locationID, err := uuid.Parse(extensionStatesLocation)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, extensionAPIVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []extensionmanagement.ExtensionState
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}
