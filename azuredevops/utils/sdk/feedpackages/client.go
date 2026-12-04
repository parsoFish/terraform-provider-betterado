// Package feedpackages reads package versions through the protocol-specific
// packaging APIs (npm, NuGet, Maven), lists the feed ids of an organisation or
// project, and manages npm dist-tags.
//
// None of these routes is wrapped by the shared SDK clients on the
// AggregatedClient: FeedIds has no client method, and dist-tags are an npm
// registry route that has none in any SDK. The three protocol clients are built
// only when first needed, so a provider that never reads a package version pays
// for none of them.
package feedpackages

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
)

// feedIdsLocationID is the resource location of Packaging/FeedIds
// ({project}/_apis/Packaging/FeedIds, api-version 7.1-preview.1).
const feedIdsLocationID = "84a58441-8918-432f-b2ad-332814928cbc"

// NpmVersionArgs identifies one npm package version.
type NpmVersionArgs struct {
	// Project is the project id or name; empty for an organisation-scoped feed.
	Project string
	FeedID  string
	// PackageName is "name" or "@scope/name".
	PackageName string
	Version     string
}

// DistTagArgs identifies one dist-tag of an npm package. Tag is unused when
// listing every tag of the package.
type DistTagArgs struct {
	// Project is the project id or name; empty for an organisation-scoped feed.
	Project string
	FeedID  string
	// PackageName is "name" or "@scope/name".
	PackageName string
	Tag         string
}

// Client is the narrow surface the feed package data sources and the dist-tag
// resource use.
type Client interface {
	// GetFeedIds lists the id, name and project of every feed visible in the
	// project, or in the whole organisation when project is empty.
	GetFeedIds(ctx context.Context, project string) ([]feed.FeedIdsResult, error)
	GetNpmPackageVersion(ctx context.Context, args NpmVersionArgs) (*npm.Package, error)
	GetNugetPackageVersion(ctx context.Context, args nuget.GetPackageVersionArgs) (*nuget.Package, error)
	GetMavenPackageVersion(ctx context.Context, args maven.GetPackageVersionArgs) (*maven.Package, error)
	// GetNpmDistTags returns every dist-tag of the package as tag -> version.
	GetNpmDistTags(ctx context.Context, args DistTagArgs) (map[string]string, error)
	// SetNpmDistTag points the tag at version.
	SetNpmDistTag(ctx context.Context, args DistTagArgs, version string) error
	// DeleteNpmDistTag removes the tag.
	DeleteNpmDistTag(ctx context.Context, args DistTagArgs) error
}

// ClientImpl implements Client over the SDK.
type ClientImpl struct {
	connection *azuredevops.Connection

	mu       sync.Mutex
	npmC     npm.Client
	nugetC   nuget.Client
	mavenC   maven.Client
	feedC    *azuredevops.Client
	distTags distTagTransport
}

// NewClient returns a Client that talks to the packaging services of connection.
func NewClient(connection *azuredevops.Connection) *ClientImpl {
	return &ClientImpl{connection: connection}
}

// GetFeedIds implements Client.
func (c *ClientImpl) GetFeedIds(ctx context.Context, project string) ([]feed.FeedIdsResult, error) {
	cl, err := c.feedHTTP(ctx)
	if err != nil {
		return nil, err
	}
	locationID, err := uuid.Parse(feedIdsLocationID)
	if err != nil {
		return nil, fmt.Errorf("parsing the FeedIds location id: %w", err)
	}
	routeValues := map[string]string{}
	if project != "" {
		routeValues["project"] = project
	}
	resp, err := cl.Send(ctx, http.MethodGet, locationID, "7.1-preview.1", routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, asWrappedErrorValue(err)
	}
	var result []feed.FeedIdsResult
	if err := cl.UnmarshalCollectionBody(resp, &result); err != nil {
		return nil, fmt.Errorf("decoding the FeedIds response: %w", err)
	}
	return result, nil
}

// GetNpmPackageVersion implements Client.
func (c *ClientImpl) GetNpmPackageVersion(ctx context.Context, args NpmVersionArgs) (*npm.Package, error) {
	cl, err := c.npmClient(ctx)
	if err != nil {
		return nil, err
	}
	project := nilIfEmpty(args.Project)
	var pkg *npm.Package
	if scope, name, scoped := SplitNpmScope(args.PackageName); scoped {
		pkg, err = cl.GetScopedPackageInfo(ctx, npm.GetScopedPackageInfoArgs{
			FeedId: &args.FeedID, PackageScope: &scope, UnscopedPackageName: &name,
			PackageVersion: &args.Version, Project: project,
		})
	} else {
		pkg, err = cl.GetPackageInfo(ctx, npm.GetPackageInfoArgs{
			FeedId: &args.FeedID, PackageName: &args.PackageName,
			PackageVersion: &args.Version, Project: project,
		})
	}
	return pkg, asWrappedErrorValue(err)
}

// GetNugetPackageVersion implements Client.
func (c *ClientImpl) GetNugetPackageVersion(ctx context.Context, args nuget.GetPackageVersionArgs) (*nuget.Package, error) {
	cl, err := c.nugetClient(ctx)
	if err != nil {
		return nil, err
	}
	pkg, err := cl.GetPackageVersion(ctx, args)
	return pkg, asWrappedErrorValue(err)
}

// GetMavenPackageVersion implements Client.
func (c *ClientImpl) GetMavenPackageVersion(ctx context.Context, args maven.GetPackageVersionArgs) (*maven.Package, error) {
	cl, err := c.mavenClient(ctx)
	if err != nil {
		return nil, err
	}
	pkg, err := cl.GetPackageVersion(ctx, args)
	return pkg, asWrappedErrorValue(err)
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

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// registryPath builds the path below the area root of an npm registry route:
// [project/]_packaging/<feed>/npm/registry/-/package/<package>/dist-tags[/<tag>].
// The package name keeps its scope as one path segment ("@scope%2Fname").
func registryPath(args DistTagArgs, withTag bool) (string, error) {
	if strings.TrimSpace(args.FeedID) == "" {
		return "", fmt.Errorf("the feed id must not be empty")
	}
	if strings.TrimSpace(args.PackageName) == "" {
		return "", fmt.Errorf("the package name must not be empty")
	}
	var b strings.Builder
	if args.Project != "" {
		b.WriteString(url.PathEscape(args.Project))
		b.WriteString("/")
	}
	b.WriteString("_packaging/")
	b.WriteString(url.PathEscape(args.FeedID))
	b.WriteString("/npm/registry/-/package/")
	b.WriteString(url.PathEscape(args.PackageName))
	b.WriteString("/dist-tags")
	if withTag {
		if strings.TrimSpace(args.Tag) == "" {
			return "", fmt.Errorf("the dist-tag must not be empty")
		}
		b.WriteString("/")
		b.WriteString(url.PathEscape(args.Tag))
	}
	return b.String(), nil
}

func (c *ClientImpl) feedHTTP(ctx context.Context) (*azuredevops.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.feedC == nil {
		cl, err := c.connection.GetClientByResourceAreaId(ctx, feed.ResourceAreaId)
		if err != nil {
			return nil, fmt.Errorf("creating feed client: %w", err)
		}
		c.feedC = cl
	}
	return c.feedC, nil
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

func (c *ClientImpl) mavenClient(ctx context.Context) (maven.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mavenC == nil {
		cl, err := maven.NewClient(ctx, c.connection)
		if err != nil {
			return nil, fmt.Errorf("creating maven packaging client: %w", err)
		}
		c.mavenC = cl
	}
	return c.mavenC, nil
}
