// Package agentpackages is a minimal client for the agent download package
// route (GET _apis/distributedtask/packages/{packageType}/{platform}/{version}),
// which the vendored taskagent SDK has a model for (PackageMetadata) but no
// method.
package agentpackages

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

const (
	locationID = "8ffcd551-079c-493a-9c02-54346299d144"
	apiVersion = "7.1-preview.2"
)

// Client reads the downloadable agent packages.
type Client interface {
	// GetPackage returns one package (type, platform and version are all
	// required). A package that does not exist yields the SDK's wrapped 404.
	GetPackage(ctx context.Context, args GetPackageArgs) (*taskagent.PackageMetadata, error)
	// GetPackages lists the packages of a type, optionally narrowed to one
	// platform. The service returns the ten newest versions per platform.
	GetPackages(ctx context.Context, args GetPackagesArgs) (*[]taskagent.PackageMetadata, error)
}

// GetPackageArgs are the arguments of GetPackage.
type GetPackageArgs struct {
	// PackageType is the package type, for example "agent".
	PackageType *string
	// Platform is the platform, for example "linux-x64".
	Platform *string
	// Version is the dotted version, for example "5.282.0".
	Version *string
}

// GetPackagesArgs are the arguments of GetPackages.
type GetPackagesArgs struct {
	// PackageType is the package type, for example "agent".
	PackageType *string
	// Platform narrows the list to one platform when set.
	Platform *string
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func (c *ClientImpl) GetPackage(ctx context.Context, args GetPackageArgs) (*taskagent.PackageMetadata, error) {
	if args.PackageType == nil || *args.PackageType == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PackageType"}
	}
	if args.Platform == nil || *args.Platform == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Platform"}
	}
	if args.Version == nil || *args.Version == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Version"}
	}
	routeValues := map[string]string{
		"packageType": *args.PackageType,
		"platform":    *args.Platform,
		"version":     *args.Version,
	}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue taskagent.PackageMetadata
	err = c.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

func (c *ClientImpl) GetPackages(ctx context.Context, args GetPackagesArgs) (*[]taskagent.PackageMetadata, error) {
	if args.PackageType == nil || *args.PackageType == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PackageType"}
	}
	routeValues := map[string]string{"packageType": *args.PackageType}
	queryParams := url.Values{}
	if args.Platform != nil && *args.Platform != "" {
		queryParams.Add("platform", *args.Platform)
	}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []taskagent.PackageMetadata
	err = c.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}
