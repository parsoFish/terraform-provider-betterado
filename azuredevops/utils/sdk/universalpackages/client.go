// Package universalpackages reads Universal Packages through the upack
// packaging APIs.
//
// Neither SDK package (upackpackaging for the package metadata, universal for
// the version state) is wrapped by the AggregatedClient. Both are created only
// when a Universal Packages data source first needs one, so a provider that
// never reads one pays for neither.
package universalpackages

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/universal"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/upackpackaging"
)

// Client is the narrow surface the Universal Packages data sources use.
type Client interface {
	// GetPackageMetadata returns the manifest id, super-root id, size and
	// description of one Universal Package version.
	GetPackageMetadata(ctx context.Context, args upackpackaging.GetPackageMetadataArgs) (*upackpackaging.UPackPackageMetadata, error)
	// GetPackageVersion returns the identity and deletion state of one
	// Universal Package version.
	GetPackageVersion(ctx context.Context, args universal.GetPackageVersionArgs) (*universal.Package, error)
}

// ClientImpl implements Client over the SDK.
type ClientImpl struct {
	connection *azuredevops.Connection

	mu        sync.Mutex
	metadataC upackpackaging.Client
	universal universal.Client
}

// NewClient returns a Client that talks to the packaging service of connection.
func NewClient(connection *azuredevops.Connection) *ClientImpl {
	return &ClientImpl{connection: connection}
}

// GetPackageMetadata implements Client.
func (c *ClientImpl) GetPackageMetadata(ctx context.Context, args upackpackaging.GetPackageMetadataArgs) (*upackpackaging.UPackPackageMetadata, error) {
	cl, err := c.metadataClient(ctx)
	if err != nil {
		return nil, err
	}
	meta, err := cl.GetPackageMetadata(ctx, args)
	return meta, asWrappedErrorValue(err)
}

// GetPackageVersion implements Client.
func (c *ClientImpl) GetPackageVersion(ctx context.Context, args universal.GetPackageVersionArgs) (*universal.Package, error) {
	cl, err := c.universalClient(ctx)
	if err != nil {
		return nil, err
	}
	pkg, err := cl.GetPackageVersion(ctx, args)
	return pkg, asWrappedErrorValue(err)
}

func (c *ClientImpl) metadataClient(ctx context.Context) (upackpackaging.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.metadataC == nil {
		cl, err := upackpackaging.NewClient(ctx, c.connection)
		if err != nil {
			return nil, fmt.Errorf("creating the Universal Packages metadata client: %w", err)
		}
		c.metadataC = cl
	}
	return c.metadataC, nil
}

func (c *ClientImpl) universalClient(ctx context.Context) (universal.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.universal == nil {
		cl, err := universal.NewClient(ctx, c.connection)
		if err != nil {
			return nil, fmt.Errorf("creating the Universal Packages client: %w", err)
		}
		c.universal = cl
	}
	return c.universal, nil
}

// asWrappedErrorValue turns the *WrappedError the SDK returns into the value
// form the provider's status helpers (utils.ResponseWasNotFound) recognise.
func asWrappedErrorValue(err error) error {
	var p *azuredevops.WrappedError
	if errors.As(err, &p) && p != nil {
		return *p
	}
	return err
}
