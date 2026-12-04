// Package feedpackagestate reads and writes the mutable state of one published
// package version that the protocol-specific packaging APIs own: the npm
// deprecation message and the NuGet listed flag. Each protocol serves its own
// route, so the package hides the npm and NuGet SDK clients behind one small
// interface and builds each of them only when first needed.
package feedpackagestate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
)

// VersionRef identifies one published package version.
type VersionRef struct {
	// Project is the project id or name; empty for an organisation-scoped feed.
	Project string
	FeedID  string
	// PackageName is the name the feed API reports: "@scope/name" for a scoped
	// npm package, the plain name otherwise.
	PackageName string
	Version     string
}

// Client reads and writes the protocol-owned state of a package version.
type Client interface {
	// SetNpmDeprecation sets the deprecation message of an npm package
	// version. An empty message removes the deprecation.
	SetNpmDeprecation(ctx context.Context, ref VersionRef, message string) error
	// GetNpmDeprecation returns the deprecation message of an npm package
	// version, empty when the version is not deprecated.
	GetNpmDeprecation(ctx context.Context, ref VersionRef) (string, error)
	// SetNuGetListed lists or unlists a NuGet package version.
	SetNuGetListed(ctx context.Context, ref VersionRef, listed bool) error
	// GetNuGetListed returns the listed flag of a NuGet package version. The
	// service may leave it unspecified, which is returned as nil.
	GetNuGetListed(ctx context.Context, ref VersionRef) (*bool, error)
}

// ClientImpl implements Client over the SDK clients, constructed lazily.
type ClientImpl struct {
	connection *azuredevops.Connection

	mu     sync.Mutex
	npmC   npm.Client
	nugetC nuget.Client
}

// NewClient returns a Client that talks to the packaging service of connection.
func NewClient(connection *azuredevops.Connection) *ClientImpl {
	return &ClientImpl{connection: connection}
}

// NewClientWith returns a Client over already-built SDK clients (tests).
func NewClientWith(npmC npm.Client, nugetC nuget.Client) *ClientImpl {
	return &ClientImpl{npmC: npmC, nugetC: nugetC}
}

// SetNpmDeprecation implements Client.
func (c *ClientImpl) SetNpmDeprecation(ctx context.Context, ref VersionRef, message string) error {
	if err := ref.validate(); err != nil {
		return err
	}
	cl, err := c.npmClient(ctx)
	if err != nil {
		return err
	}
	details := &npm.PackageVersionDetails{DeprecateMessage: &message}
	project := nilIfEmpty(ref.Project)
	if scope, name, scoped := SplitNpmScope(ref.PackageName); scoped {
		_, err = cl.UpdateScopedPackage(ctx, npm.UpdateScopedPackageArgs{
			PackageVersionDetails: details, FeedId: &ref.FeedID, PackageScope: &scope,
			UnscopedPackageName: &name, PackageVersion: &ref.Version, Project: project,
		})
		return ignoreEmptyResponse(err)
	}
	_, err = cl.UpdatePackage(ctx, npm.UpdatePackageArgs{
		PackageVersionDetails: details, FeedId: &ref.FeedID, PackageName: &ref.PackageName,
		PackageVersion: &ref.Version, Project: project,
	})
	return ignoreEmptyResponse(err)
}

// GetNpmDeprecation implements Client.
func (c *ClientImpl) GetNpmDeprecation(ctx context.Context, ref VersionRef) (string, error) {
	if err := ref.validate(); err != nil {
		return "", err
	}
	cl, err := c.npmClient(ctx)
	if err != nil {
		return "", err
	}
	project := nilIfEmpty(ref.Project)
	var pkg *npm.Package
	if scope, name, scoped := SplitNpmScope(ref.PackageName); scoped {
		pkg, err = cl.GetScopedPackageInfo(ctx, npm.GetScopedPackageInfoArgs{
			FeedId: &ref.FeedID, PackageScope: &scope, UnscopedPackageName: &name,
			PackageVersion: &ref.Version, Project: project,
		})
	} else {
		pkg, err = cl.GetPackageInfo(ctx, npm.GetPackageInfoArgs{
			FeedId: &ref.FeedID, PackageName: &ref.PackageName, PackageVersion: &ref.Version, Project: project,
		})
	}
	if err != nil {
		return "", err
	}
	if pkg == nil || pkg.DeprecateMessage == nil {
		return "", nil
	}
	return *pkg.DeprecateMessage, nil
}

// SetNuGetListed implements Client.
func (c *ClientImpl) SetNuGetListed(ctx context.Context, ref VersionRef, listed bool) error {
	if err := ref.validate(); err != nil {
		return err
	}
	cl, err := c.nugetClient(ctx)
	if err != nil {
		return err
	}
	return cl.UpdatePackageVersion(ctx, nuget.UpdatePackageVersionArgs{
		PackageVersionDetails: &nuget.PackageVersionDetails{Listed: &listed}, FeedId: &ref.FeedID,
		PackageName: &ref.PackageName, PackageVersion: &ref.Version, Project: nilIfEmpty(ref.Project),
	})
}

// GetNuGetListed implements Client.
func (c *ClientImpl) GetNuGetListed(ctx context.Context, ref VersionRef) (*bool, error) {
	if err := ref.validate(); err != nil {
		return nil, err
	}
	cl, err := c.nugetClient(ctx)
	if err != nil {
		return nil, err
	}
	pkg, err := cl.GetPackageVersion(ctx, nuget.GetPackageVersionArgs{
		FeedId: &ref.FeedID, PackageName: &ref.PackageName, PackageVersion: &ref.Version, Project: nilIfEmpty(ref.Project),
	})
	if err != nil {
		return nil, err
	}
	if pkg == nil {
		return nil, nil
	}
	return pkg.Listed, nil
}

func (r VersionRef) validate() error {
	for field, value := range map[string]string{"FeedID": r.FeedID, "PackageName": r.PackageName, "Version": r.Version} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s must not be empty", field)
		}
	}
	return nil
}

// SplitNpmScope splits "@scope/name" into ("scope", "name", true). An unscoped
// or malformed name returns scoped == false.
func SplitNpmScope(name string) (scope, unscoped string, scoped bool) {
	rest, found := strings.CutPrefix(name, "@")
	if !found {
		return "", name, false
	}
	scope, unscoped, found = strings.Cut(rest, "/")
	if !found || scope == "" || unscoped == "" || strings.Contains(unscoped, "/") {
		return "", name, false
	}
	return scope, unscoped, true
}

// ignoreEmptyResponse accepts the one failure the npm PATCH routes show after a
// successful write: the SDK decodes the reply as a Package and the service may
// answer 2xx with an empty body, which the decoder reports as a syntax error.
// A non-2xx reply never reaches the decoder, so the write was applied; callers
// confirm the result by reading the version back.
func ignoreEmptyResponse(err error) error {
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) && syntaxErr.Error() == "unexpected end of JSON input" {
		return nil
	}
	return err
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (c *ClientImpl) npmClient(ctx context.Context) (npm.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.npmC == nil {
		cl, err := npm.NewClient(ctx, c.connection)
		if err != nil {
			return nil, fmt.Errorf("creating npm packaging client: %w", err)
		}
		c.npmC = cl
	}
	return c.npmC, nil
}

func (c *ClientImpl) nugetClient(ctx context.Context) (nuget.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.nugetC == nil {
		cl, err := nuget.NewClient(ctx, c.connection)
		if err != nil {
			return nil, fmt.Errorf("creating nuget packaging client: %w", err)
		}
		c.nugetC = cl
	}
	return c.nugetC, nil
}
