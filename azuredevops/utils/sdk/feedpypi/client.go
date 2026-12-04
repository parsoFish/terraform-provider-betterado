// Package feedpypi reads Python (PyPI) package versions through the PyPI
// packaging API. The shared SDK client for that API is built only when a
// version is first read, so a provider that never reads one pays nothing for it.
package feedpypi

import (
	"context"
	"sync"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pypiapi"
)

// Client is the narrow surface the PyPI package version data source uses.
type Client interface {
	// GetPackageVersion returns the PyPI-specific state of one package version.
	GetPackageVersion(ctx context.Context, args pypiapi.GetPackageVersionArgs) (*pypiapi.Package, error)
}

// ClientImpl implements Client over the SDK.
type ClientImpl struct {
	connection *azuredevops.Connection

	mu     sync.Mutex
	client pypiapi.Client
}

// NewClient returns a Client that talks to the PyPI packaging service of connection.
func NewClient(connection *azuredevops.Connection) *ClientImpl {
	return &ClientImpl{connection: connection}
}

func (c *ClientImpl) sdk(ctx context.Context) (pypiapi.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		return c.client, nil
	}
	cl, err := pypiapi.NewClient(ctx, c.connection)
	if err != nil {
		return nil, err
	}
	c.client = cl
	return cl, nil
}

// GetPackageVersion implements Client.
func (c *ClientImpl) GetPackageVersion(ctx context.Context, args pypiapi.GetPackageVersionArgs) (*pypiapi.Package, error) {
	cl, err := c.sdk(ctx)
	if err != nil {
		return nil, err
	}
	return cl.GetPackageVersion(ctx, args)
}
