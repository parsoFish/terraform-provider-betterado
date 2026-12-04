// Package packagepromotion adds or removes a package version to or from a
// feed view through the protocol-specific packaging APIs (npm, NuGet, Maven,
// PyPI, Universal). Each protocol serves its own PATCH route for
// PackageVersionDetails.Views; this package hides the five SDK clients behind
// one call and builds each of them only when first needed, so a provider that
// never promotes a package pays for none of them.
package packagepromotion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pypiapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/universal"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// Protocol names a package ecosystem as the feed API spells it (protocolType).
type Protocol string

const (
	ProtocolNpm       Protocol = "npm"
	ProtocolNuGet     Protocol = "nuget"
	ProtocolMaven     Protocol = "maven"
	ProtocolPyPI      Protocol = "pypi"
	ProtocolUniversal Protocol = "upack"
)

// Protocols lists every supported protocol.
func Protocols() []Protocol {
	return []Protocol{ProtocolNpm, ProtocolNuGet, ProtocolMaven, ProtocolPyPI, ProtocolUniversal}
}

// viewsPatchPath is the JSON-patch path the packaging APIs use for the views
// collection of a package version.
const viewsPatchPath = "/views/-"

// ViewArgs identifies one package version and one view.
type ViewArgs struct {
	Protocol Protocol
	// Project is the project id or name; empty for an organisation-scoped feed.
	Project string
	FeedID  string
	// PackageName is the name the feed API reports: "@scope/name" for a scoped
	// npm package, "groupId:artifactId" for Maven, the plain name otherwise.
	PackageName string
	Version     string
	// ViewID is the id (or name) of the view.
	ViewID string
}

// Client moves a package version into or out of a view.
type Client interface {
	AddToView(ctx context.Context, args ViewArgs) error
	RemoveFromView(ctx context.Context, args ViewArgs) error
}

// ClientImpl implements Client over the SDK clients, constructed lazily.
type ClientImpl struct {
	connection *azuredevops.Connection

	mu        sync.Mutex
	npmC      npm.Client
	nugetC    nuget.Client
	mavenC    maven.Client
	pypiC     pypiapi.Client
	universal universal.Client
}

// NewClient returns a Client that talks to the packaging service of connection.
func NewClient(connection *azuredevops.Connection) *ClientImpl {
	return &ClientImpl{connection: connection}
}

// AddToView adds the package version to the view.
func (c *ClientImpl) AddToView(ctx context.Context, args ViewArgs) error {
	return c.patch(ctx, args, webapi.OperationValues.Add)
}

// RemoveFromView removes the package version from the view.
func (c *ClientImpl) RemoveFromView(ctx context.Context, args ViewArgs) error {
	return c.patch(ctx, args, webapi.OperationValues.Remove)
}

func (c *ClientImpl) patch(ctx context.Context, args ViewArgs, op webapi.Operation) error {
	if err := args.validate(); err != nil {
		return err
	}
	patch := &webapi.JsonPatchOperation{Op: &op, Path: ptr(viewsPatchPath), Value: args.ViewID}
	project := nilIfEmpty(args.Project)

	switch args.Protocol {
	case ProtocolNpm:
		cl, err := c.npmClient(ctx)
		if err != nil {
			return err
		}
		details := &npm.PackageVersionDetails{Views: patch}
		if scope, name, scoped := SplitNpmScope(args.PackageName); scoped {
			_, err = cl.UpdateScopedPackage(ctx, npm.UpdateScopedPackageArgs{
				PackageVersionDetails: details, FeedId: &args.FeedID, PackageScope: &scope,
				UnscopedPackageName: &name, PackageVersion: &args.Version, Project: project,
			})
			return ignoreEmptyResponse(err)
		}
		_, err = cl.UpdatePackage(ctx, npm.UpdatePackageArgs{
			PackageVersionDetails: details, FeedId: &args.FeedID, PackageName: &args.PackageName,
			PackageVersion: &args.Version, Project: project,
		})
		return ignoreEmptyResponse(err)
	case ProtocolNuGet:
		cl, err := c.nugetClient(ctx)
		if err != nil {
			return err
		}
		return cl.UpdatePackageVersion(ctx, nuget.UpdatePackageVersionArgs{
			PackageVersionDetails: &nuget.PackageVersionDetails{Views: patch}, FeedId: &args.FeedID,
			PackageName: &args.PackageName, PackageVersion: &args.Version, Project: project,
		})
	case ProtocolMaven:
		group, artifact, _ := SplitMavenName(args.PackageName)
		cl, err := c.mavenClient(ctx)
		if err != nil {
			return err
		}
		return cl.UpdatePackageVersion(ctx, maven.UpdatePackageVersionArgs{
			PackageVersionDetails: &maven.PackageVersionDetails{Views: patch}, Feed: &args.FeedID,
			GroupId: &group, ArtifactId: &artifact, Version: &args.Version, Project: project,
		})
	case ProtocolPyPI:
		cl, err := c.pypiClient(ctx)
		if err != nil {
			return err
		}
		return cl.UpdatePackageVersion(ctx, pypiapi.UpdatePackageVersionArgs{
			PackageVersionDetails: &pypiapi.PackageVersionDetails{Views: patch}, FeedId: &args.FeedID,
			PackageName: &args.PackageName, PackageVersion: &args.Version, Project: project,
		})
	default: // ProtocolUniversal; validate() rejected everything else.
		cl, err := c.universalClient(ctx)
		if err != nil {
			return err
		}
		return cl.UpdatePackageVersion(ctx, universal.UpdatePackageVersionArgs{
			PackageVersionDetails: &universal.PackageVersionDetails{Views: patch}, FeedId: &args.FeedID,
			PackageName: &args.PackageName, PackageVersion: &args.Version, Project: project,
		})
	}
}

func (a ViewArgs) validate() error {
	switch a.Protocol {
	case ProtocolNpm, ProtocolNuGet, ProtocolMaven, ProtocolPyPI, ProtocolUniversal:
	default:
		return fmt.Errorf("unsupported package protocol %q", a.Protocol)
	}
	for field, value := range map[string]string{
		"FeedID": a.FeedID, "PackageName": a.PackageName, "Version": a.Version, "ViewID": a.ViewID,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s must not be empty", field)
		}
	}
	switch a.Protocol {
	case ProtocolMaven:
		if _, _, ok := SplitMavenName(a.PackageName); !ok {
			return fmt.Errorf("maven package name %q must be groupId:artifactId", a.PackageName)
		}
	case ProtocolNpm:
		if strings.HasPrefix(a.PackageName, "@") {
			if _, _, ok := SplitNpmScope(a.PackageName); !ok {
				return fmt.Errorf("scoped npm package name %q must be @scope/name", a.PackageName)
			}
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

// SplitMavenName splits "groupId:artifactId".
func SplitMavenName(name string) (group, artifact string, ok bool) {
	group, artifact, ok = strings.Cut(name, ":")
	if !ok || group == "" || artifact == "" || strings.Contains(artifact, ":") {
		return "", "", false
	}
	return group, artifact, true
}

// ignoreEmptyResponse accepts the one failure the npm routes show after a
// successful write: the SDK decodes the reply as a Package, and the service
// answers 2xx with an empty body, which the decoder reports as a syntax error.
// A non-2xx reply never reaches the decoder (Send returns it first), so the
// write was applied; callers confirm the result by reading the view back.
func ignoreEmptyResponse(err error) error {
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) && syntaxErr.Error() == "unexpected end of JSON input" {
		return nil
	}
	return err
}

func ptr(s string) *string { return &s }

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

func (c *ClientImpl) pypiClient(ctx context.Context) (pypiapi.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pypiC == nil {
		cl, err := pypiapi.NewClient(ctx, c.connection)
		if err != nil {
			return nil, fmt.Errorf("creating pypi packaging client: %w", err)
		}
		c.pypiC = cl
	}
	return c.pypiC, nil
}

func (c *ClientImpl) universalClient(ctx context.Context) (universal.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.universal == nil {
		cl, err := universal.NewClient(ctx, c.connection)
		if err != nil {
			return nil, fmt.Errorf("creating universal packaging client: %w", err)
		}
		c.universal = cl
	}
	return c.universal, nil
}
