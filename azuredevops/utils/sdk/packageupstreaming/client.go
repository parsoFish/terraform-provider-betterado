// Package packageupstreaming reads and sets the upstreaming behaviour of one
// package in a feed (versionsFromExternalUpstreams: auto or allowExternalVersions)
// through the protocol-specific packaging APIs (npm, NuGet, Maven, PyPI, Cargo).
// Each protocol serves its own route; this package hides the SDK clients and the
// Cargo client behind one pair of calls and builds each only when first needed.
package packageupstreaming

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/packagingshared"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pypiapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/cargo"
)

// Protocol names a package ecosystem as the feed API spells it.
type Protocol string

const (
	ProtocolNpm   Protocol = "npm"
	ProtocolNuGet Protocol = "nuget"
	ProtocolMaven Protocol = "maven"
	ProtocolPyPI  Protocol = "pypi"
	ProtocolCargo Protocol = "cargo"
)

// Protocols lists every supported protocol.
func Protocols() []Protocol {
	return []Protocol{ProtocolNpm, ProtocolNuGet, ProtocolMaven, ProtocolPyPI, ProtocolCargo}
}

// The two behaviours the service defines.
const (
	BehaviorAuto                  = "auto"
	BehaviorAllowExternalVersions = "allowExternalVersions"
)

// Behaviors lists the values of versionsFromExternalUpstreams.
func Behaviors() []string { return []string{BehaviorAuto, BehaviorAllowExternalVersions} }

// PackageArgs identifies one package.
type PackageArgs struct {
	Protocol Protocol
	// Project is the project id or name; empty for an organisation-scoped feed.
	Project string
	FeedID  string
	// PackageName is the name the feed API reports: "@scope/name" for a scoped
	// npm package, "groupId:artifactId" for Maven, the plain name otherwise.
	PackageName string
}

// Client reads and sets the upstreaming behaviour of a package.
type Client interface {
	Get(ctx context.Context, args PackageArgs) (string, error)
	Set(ctx context.Context, args PackageArgs, behavior string) error
}

// ClientImpl implements Client over the SDK clients, constructed lazily.
type ClientImpl struct {
	connection *azuredevops.Connection
	cargoC     cargo.Client

	mu     sync.Mutex
	npmC   npm.Client
	nugetC nuget.Client
	mavenC maven.Client
	pypiC  pypiapi.Client
}

// NewClient returns a Client for the organisation of connection. cargoClient
// serves the Cargo protocol, which the SDK does not cover.
func NewClient(connection *azuredevops.Connection, cargoClient cargo.Client) *ClientImpl {
	return &ClientImpl{connection: connection, cargoC: cargoClient}
}

// Validate checks the arguments for the protocol.
func (a PackageArgs) Validate() error {
	switch a.Protocol {
	case ProtocolNpm, ProtocolNuGet, ProtocolMaven, ProtocolPyPI, ProtocolCargo:
	default:
		return fmt.Errorf("unsupported package protocol %q", a.Protocol)
	}
	if strings.TrimSpace(a.FeedID) == "" {
		return fmt.Errorf("FeedID must not be empty")
	}
	if strings.TrimSpace(a.PackageName) == "" {
		return fmt.Errorf("PackageName must not be empty")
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

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Get returns versionsFromExternalUpstreams of the package. The service answers
// "auto" for a package it has never seen.
func (c *ClientImpl) Get(ctx context.Context, args PackageArgs) (string, error) {
	if err := args.Validate(); err != nil {
		return "", err
	}
	project := nilIfEmpty(args.Project)
	var behavior *packagingshared.UpstreamingBehavior
	var err error

	switch args.Protocol {
	case ProtocolNpm:
		var cl npm.Client
		if cl, err = c.npmClient(ctx); err != nil {
			return "", err
		}
		if scope, name, scoped := SplitNpmScope(args.PackageName); scoped {
			behavior, err = cl.GetScopedUpstreamingBehavior(ctx, npm.GetScopedUpstreamingBehaviorArgs{
				FeedId: &args.FeedID, PackageScope: &scope, UnscopedPackageName: &name, Project: project,
			})
		} else {
			behavior, err = cl.GetUpstreamingBehavior(ctx, npm.GetUpstreamingBehaviorArgs{
				FeedId: &args.FeedID, PackageName: &args.PackageName, Project: project,
			})
		}
	case ProtocolNuGet:
		var cl nuget.Client
		if cl, err = c.nugetClient(ctx); err != nil {
			return "", err
		}
		behavior, err = cl.GetUpstreamingBehavior(ctx, nuget.GetUpstreamingBehaviorArgs{
			FeedId: &args.FeedID, PackageName: &args.PackageName, Project: project,
		})
	case ProtocolMaven:
		group, artifact, _ := SplitMavenName(args.PackageName)
		var cl maven.Client
		if cl, err = c.mavenClient(ctx); err != nil {
			return "", err
		}
		behavior, err = cl.GetUpstreamingBehavior(ctx, maven.GetUpstreamingBehaviorArgs{
			Feed: &args.FeedID, GroupId: &group, ArtifactId: &artifact, Project: project,
		})
	case ProtocolPyPI:
		var cl pypiapi.Client
		if cl, err = c.pypiClient(ctx); err != nil {
			return "", err
		}
		behavior, err = cl.GetUpstreamingBehavior(ctx, pypiapi.GetUpstreamingBehaviorArgs{
			FeedId: &args.FeedID, PackageName: &args.PackageName, Project: project,
		})
	default: // ProtocolCargo; Validate rejected everything else.
		return c.cargoC.GetUpstreamingBehavior(ctx, cargo.PackageRef{Project: args.Project, FeedID: args.FeedID, Name: args.PackageName})
	}
	if err != nil {
		return "", err
	}
	if behavior == nil || behavior.VersionsFromExternalUpstreams == nil {
		return "", fmt.Errorf("the service returned no upstreaming behaviour for %s package %s", args.Protocol, args.PackageName)
	}
	return string(*behavior.VersionsFromExternalUpstreams), nil
}

// Set sets versionsFromExternalUpstreams of the package.
func (c *ClientImpl) Set(ctx context.Context, args PackageArgs, behavior string) error {
	if err := args.Validate(); err != nil {
		return err
	}
	if behavior != BehaviorAuto && behavior != BehaviorAllowExternalVersions {
		return fmt.Errorf("unsupported upstreaming behaviour %q", behavior)
	}
	project := nilIfEmpty(args.Project)
	value := packagingshared.UpstreamVersionVisibility(behavior)
	body := &packagingshared.UpstreamingBehavior{VersionsFromExternalUpstreams: &value}

	switch args.Protocol {
	case ProtocolNpm:
		cl, err := c.npmClient(ctx)
		if err != nil {
			return err
		}
		if scope, name, scoped := SplitNpmScope(args.PackageName); scoped {
			return cl.SetScopedUpstreamingBehavior(ctx, npm.SetScopedUpstreamingBehaviorArgs{
				FeedId: &args.FeedID, PackageScope: &scope, UnscopedPackageName: &name, Behavior: body, Project: project,
			})
		}
		return cl.SetUpstreamingBehavior(ctx, npm.SetUpstreamingBehaviorArgs{
			FeedId: &args.FeedID, PackageName: &args.PackageName, Behavior: body, Project: project,
		})
	case ProtocolNuGet:
		cl, err := c.nugetClient(ctx)
		if err != nil {
			return err
		}
		return cl.SetUpstreamingBehavior(ctx, nuget.SetUpstreamingBehaviorArgs{
			FeedId: &args.FeedID, PackageName: &args.PackageName, Behavior: body, Project: project,
		})
	case ProtocolMaven:
		group, artifact, _ := SplitMavenName(args.PackageName)
		cl, err := c.mavenClient(ctx)
		if err != nil {
			return err
		}
		return cl.SetUpstreamingBehavior(ctx, maven.SetUpstreamingBehaviorArgs{
			Feed: &args.FeedID, GroupId: &group, ArtifactId: &artifact, Behavior: body, Project: project,
		})
	case ProtocolPyPI:
		cl, err := c.pypiClient(ctx)
		if err != nil {
			return err
		}
		return cl.SetUpstreamingBehavior(ctx, pypiapi.SetUpstreamingBehaviorArgs{
			FeedId: &args.FeedID, PackageName: &args.PackageName, Behavior: body, Project: project,
		})
	default: // ProtocolCargo
		return c.cargoC.SetUpstreamingBehavior(ctx, cargo.PackageRef{Project: args.Project, FeedID: args.FeedID, Name: args.PackageName}, behavior)
	}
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
