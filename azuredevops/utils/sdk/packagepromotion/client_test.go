//go:build all || packagepromotion

package packagepromotion

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pypiapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/universal"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type promotionFakeNpm struct {
	npm.Client
	unscoped *npm.UpdatePackageArgs
	scoped   *npm.UpdateScopedPackageArgs
	err      error
}

func (f *promotionFakeNpm) UpdatePackage(_ context.Context, a npm.UpdatePackageArgs) (*npm.Package, error) {
	f.unscoped = &a
	return &npm.Package{}, f.err
}

func (f *promotionFakeNpm) UpdateScopedPackage(_ context.Context, a npm.UpdateScopedPackageArgs) (*npm.Package, error) {
	f.scoped = &a
	return &npm.Package{}, f.err
}

type promotionFakeNuget struct {
	nuget.Client
	got *nuget.UpdatePackageVersionArgs
}

func (f *promotionFakeNuget) UpdatePackageVersion(_ context.Context, a nuget.UpdatePackageVersionArgs) error {
	f.got = &a
	return nil
}

type promotionFakeMaven struct {
	maven.Client
	got *maven.UpdatePackageVersionArgs
}

func (f *promotionFakeMaven) UpdatePackageVersion(_ context.Context, a maven.UpdatePackageVersionArgs) error {
	f.got = &a
	return nil
}

type promotionFakePypi struct {
	pypiapi.Client
	got *pypiapi.UpdatePackageVersionArgs
}

func (f *promotionFakePypi) UpdatePackageVersion(_ context.Context, a pypiapi.UpdatePackageVersionArgs) error {
	f.got = &a
	return nil
}

type promotionFakeUniversal struct {
	universal.Client
	got *universal.UpdatePackageVersionArgs
}

func (f *promotionFakeUniversal) UpdatePackageVersion(_ context.Context, a universal.UpdatePackageVersionArgs) error {
	f.got = &a
	return nil
}

func promotionTestClient() (*ClientImpl, *promotionFakeNpm, *promotionFakeNuget, *promotionFakeMaven, *promotionFakePypi, *promotionFakeUniversal) {
	n, g, m, p, u := &promotionFakeNpm{}, &promotionFakeNuget{}, &promotionFakeMaven{}, &promotionFakePypi{}, &promotionFakeUniversal{}
	return &ClientImpl{npmC: n, nugetC: g, mavenC: m, pypiC: p, universal: u}, n, g, m, p, u
}

func promotionAssertPatch(t *testing.T, patch *webapi.JsonPatchOperation, op webapi.Operation) {
	t.Helper()
	require.NotNil(t, patch)
	assert.Equal(t, op, *patch.Op)
	assert.Equal(t, "/views/-", *patch.Path)
	assert.Equal(t, "view-1", patch.Value)
}

func TestPackagePromotion_RoutesEachProtocol(t *testing.T) {
	ctx := context.Background()
	base := ViewArgs{Project: "proj", FeedID: "feed-1", Version: "1.2.3", ViewID: "view-1"}

	t.Run("npm unscoped add", func(t *testing.T) {
		c, n, _, _, _, _ := promotionTestClient()
		a := base
		a.Protocol, a.PackageName = ProtocolNpm, "left-pad"
		require.NoError(t, c.AddToView(ctx, a))
		require.NotNil(t, n.unscoped)
		assert.Nil(t, n.scoped)
		assert.Equal(t, "left-pad", *n.unscoped.PackageName)
		assert.Equal(t, "proj", *n.unscoped.Project)
		promotionAssertPatch(t, n.unscoped.PackageVersionDetails.Views, webapi.OperationValues.Add)
	})
	t.Run("npm scoped remove", func(t *testing.T) {
		c, n, _, _, _, _ := promotionTestClient()
		a := base
		a.Protocol, a.PackageName = ProtocolNpm, "@acme/widget"
		require.NoError(t, c.RemoveFromView(ctx, a))
		require.NotNil(t, n.scoped)
		assert.Nil(t, n.unscoped)
		assert.Equal(t, "acme", *n.scoped.PackageScope)
		assert.Equal(t, "widget", *n.scoped.UnscopedPackageName)
		promotionAssertPatch(t, n.scoped.PackageVersionDetails.Views, webapi.OperationValues.Remove)
	})
	t.Run("nuget", func(t *testing.T) {
		c, _, g, _, _, _ := promotionTestClient()
		a := base
		a.Protocol, a.PackageName = ProtocolNuGet, "Acme.Lib"
		require.NoError(t, c.AddToView(ctx, a))
		assert.Equal(t, "Acme.Lib", *g.got.PackageName)
		promotionAssertPatch(t, g.got.PackageVersionDetails.Views, webapi.OperationValues.Add)
	})
	t.Run("maven splits group and artifact; org-scoped sends no project", func(t *testing.T) {
		c, _, _, m, _, _ := promotionTestClient()
		a := base
		a.Project = ""
		a.Protocol, a.PackageName = ProtocolMaven, "com.acme:core"
		require.NoError(t, c.AddToView(ctx, a))
		assert.Equal(t, "com.acme", *m.got.GroupId)
		assert.Equal(t, "core", *m.got.ArtifactId)
		assert.Equal(t, "feed-1", *m.got.Feed)
		assert.Nil(t, m.got.Project)
		promotionAssertPatch(t, m.got.PackageVersionDetails.Views, webapi.OperationValues.Add)
	})
	t.Run("pypi", func(t *testing.T) {
		c, _, _, _, p, _ := promotionTestClient()
		a := base
		a.Protocol, a.PackageName = ProtocolPyPI, "acme-lib"
		require.NoError(t, c.RemoveFromView(ctx, a))
		assert.Equal(t, "acme-lib", *p.got.PackageName)
		promotionAssertPatch(t, p.got.PackageVersionDetails.Views, webapi.OperationValues.Remove)
	})
	t.Run("universal", func(t *testing.T) {
		c, _, _, _, _, u := promotionTestClient()
		a := base
		a.Protocol, a.PackageName = ProtocolUniversal, "bundle"
		require.NoError(t, c.AddToView(ctx, a))
		assert.Equal(t, "bundle", *u.got.PackageName)
		promotionAssertPatch(t, u.got.PackageVersionDetails.Views, webapi.OperationValues.Add)
	})
}

func TestPackagePromotion_RejectsBadArguments(t *testing.T) {
	ctx := context.Background()
	good := ViewArgs{Protocol: ProtocolNuGet, FeedID: "f", PackageName: "p", Version: "1", ViewID: "v"}
	cases := map[string]func(a *ViewArgs){
		"unknown protocol":   func(a *ViewArgs) { a.Protocol = "cargo" },
		"empty feed":         func(a *ViewArgs) { a.FeedID = " " },
		"empty package":      func(a *ViewArgs) { a.PackageName = "" },
		"empty version":      func(a *ViewArgs) { a.Version = "" },
		"empty view":         func(a *ViewArgs) { a.ViewID = "" },
		"maven without :":    func(a *ViewArgs) { a.Protocol, a.PackageName = ProtocolMaven, "core" },
		"maven too many :":   func(a *ViewArgs) { a.Protocol, a.PackageName = ProtocolMaven, "a:b:c" },
		"npm scope no name":  func(a *ViewArgs) { a.Protocol, a.PackageName = ProtocolNpm, "@acme" },
		"npm scope no slash": func(a *ViewArgs) { a.Protocol, a.PackageName = ProtocolNpm, "@acme/a/b" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c, n, g, m, p, u := promotionTestClient()
			a := good
			mutate(&a)
			require.Error(t, c.AddToView(ctx, a))
			assert.Nil(t, n.unscoped)
			assert.Nil(t, n.scoped)
			assert.Nil(t, g.got)
			assert.Nil(t, m.got)
			assert.Nil(t, p.got)
			assert.Nil(t, u.got)
		})
	}
}

func TestPackagePromotion_Splitters(t *testing.T) {
	scope, name, ok := SplitNpmScope("@acme/widget")
	assert.True(t, ok)
	assert.Equal(t, "acme", scope)
	assert.Equal(t, "widget", name)
	_, name, ok = SplitNpmScope("widget")
	assert.False(t, ok)
	assert.Equal(t, "widget", name)

	g, a, ok := SplitMavenName("com.acme:core")
	assert.True(t, ok)
	assert.Equal(t, "com.acme", g)
	assert.Equal(t, "core", a)
	_, _, ok = SplitMavenName(":core")
	assert.False(t, ok)
}

func TestPackagePromotion_Protocols(t *testing.T) {
	assert.Equal(t, []Protocol{"npm", "nuget", "maven", "pypi", "upack"}, Protocols())
}

// The npm routes answer a successful PATCH with an empty body, which the SDK
// reports as a JSON syntax error; the write must still count as done, while a
// real failure must not.
func TestPackagePromotion_NpmEmptyResponseBodyIsSuccess(t *testing.T) {
	ctx := context.Background()
	emptyBody := json.Unmarshal(nil, &npm.Package{})
	require.Error(t, emptyBody, "the SDK's decode error for an empty body")

	for _, name := range []string{"left-pad", "@acme/widget"} {
		c, n, _, _, _, _ := promotionTestClient()
		n.err = emptyBody
		a := ViewArgs{Protocol: ProtocolNpm, FeedID: "f", PackageName: name, Version: "1", ViewID: "v"}
		assert.NoError(t, c.AddToView(ctx, a), name)

		n.err = errors.New("service unavailable")
		assert.Error(t, c.AddToView(ctx, a), name)

		n.err = &json.SyntaxError{}
		assert.Error(t, c.AddToView(ctx, a), "a different syntax error is not an empty body")
	}
}
