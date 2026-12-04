//go:build all || feedpackagestate

package feedpackagestate

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	stateTestFeed    = "11111111-1111-1111-1111-111111111111"
	stateTestProject = "22222222-2222-2222-2222-222222222222"
)

// stateFakeNpm records the npm calls; the embedded nil interface fails any call a test did not plan.
type stateFakeNpm struct {
	npm.Client
	unscoped *npm.UpdatePackageArgs
	scoped   *npm.UpdateScopedPackageArgs
	getName  string
	getScope string
	reply    *npm.Package
	err      error
}

func (f *stateFakeNpm) UpdatePackage(_ context.Context, a npm.UpdatePackageArgs) (*npm.Package, error) {
	f.unscoped = &a
	return nil, f.err
}

func (f *stateFakeNpm) UpdateScopedPackage(_ context.Context, a npm.UpdateScopedPackageArgs) (*npm.Package, error) {
	f.scoped = &a
	return nil, f.err
}

func (f *stateFakeNpm) GetPackageInfo(_ context.Context, a npm.GetPackageInfoArgs) (*npm.Package, error) {
	f.getName = *a.PackageName
	return f.reply, f.err
}

func (f *stateFakeNpm) GetScopedPackageInfo(_ context.Context, a npm.GetScopedPackageInfoArgs) (*npm.Package, error) {
	f.getScope, f.getName = *a.PackageScope, *a.UnscopedPackageName
	return f.reply, f.err
}

type stateFakeNuget struct {
	nuget.Client
	update *nuget.UpdatePackageVersionArgs
	reply  *nuget.Package
	err    error
}

func (f *stateFakeNuget) UpdatePackageVersion(_ context.Context, a nuget.UpdatePackageVersionArgs) error {
	f.update = &a
	return f.err
}

func (f *stateFakeNuget) GetPackageVersion(_ context.Context, _ nuget.GetPackageVersionArgs) (*nuget.Package, error) {
	return f.reply, f.err
}

func stateRef(name string) VersionRef {
	return VersionRef{Project: stateTestProject, FeedID: stateTestFeed, PackageName: name, Version: "1.2.3"}
}

func TestFeedPackageStateSplitNpmScope(t *testing.T) {
	for name, want := range map[string][3]any{
		"left-pad":       {"", "left-pad", false},
		"@acme/left-pad": {"acme", "left-pad", true},
		"@acme":          {"", "@acme", false},
		"@/x":            {"", "@/x", false},
		"@a/b/c":         {"", "@a/b/c", false},
	} {
		scope, un, scoped := SplitNpmScope(name)
		assert.Equal(t, want, [3]any{scope, un, scoped}, name)
	}
}

func TestFeedPackageStateSetNpmDeprecation_routesUnscopedAndScoped(t *testing.T) {
	f := &stateFakeNpm{}
	c := NewClientWith(f, nil)

	require.NoError(t, c.SetNpmDeprecation(context.Background(), stateRef("left-pad"), "use right-pad"))
	require.NotNil(t, f.unscoped)
	assert.Equal(t, "left-pad", *f.unscoped.PackageName)
	assert.Equal(t, "use right-pad", *f.unscoped.PackageVersionDetails.DeprecateMessage)
	assert.Equal(t, stateTestProject, *f.unscoped.Project)

	require.NoError(t, c.SetNpmDeprecation(context.Background(), stateRef("@acme/left-pad"), "gone"))
	require.NotNil(t, f.scoped)
	assert.Equal(t, "acme", *f.scoped.PackageScope)
	assert.Equal(t, "left-pad", *f.scoped.UnscopedPackageName)
}

func TestFeedPackageStateSetNpmDeprecation_clearSendsEmptyString(t *testing.T) {
	f := &stateFakeNpm{}
	require.NoError(t, NewClientWith(f, nil).SetNpmDeprecation(context.Background(), stateRef("left-pad"), ""))
	body, err := json.Marshal(f.unscoped.PackageVersionDetails)
	require.NoError(t, err)
	assert.JSONEq(t, `{"deprecateMessage":""}`, string(body))
}

func TestFeedPackageStateSetNpmDeprecation_orgScopedHasNoProject(t *testing.T) {
	f := &stateFakeNpm{}
	ref := stateRef("left-pad")
	ref.Project = ""
	require.NoError(t, NewClientWith(f, nil).SetNpmDeprecation(context.Background(), ref, "x"))
	assert.Nil(t, f.unscoped.Project)
}

func TestFeedPackageStateSetNpmDeprecation_errors(t *testing.T) {
	c := NewClientWith(&stateFakeNpm{err: &json.SyntaxError{}}, nil)
	// An empty reply body decodes as a syntax error of this text and is a success.
	assert.Error(t, c.SetNpmDeprecation(context.Background(), stateRef("p"), "x"), "an unrelated syntax error is not swallowed")

	boom := errors.New("boom")
	err := NewClientWith(&stateFakeNpm{err: boom}, nil).SetNpmDeprecation(context.Background(), stateRef("p"), "x")
	assert.ErrorIs(t, err, boom)

	assert.Error(t, c.SetNpmDeprecation(context.Background(), VersionRef{FeedID: stateTestFeed, PackageName: "p"}, "x"), "empty version rejected")
}

func TestFeedPackageStateIgnoreEmptyResponse(t *testing.T) {
	var syn *json.SyntaxError
	err := json.Unmarshal([]byte(""), new(npm.Package))
	require.ErrorAs(t, err, &syn)
	assert.NoError(t, ignoreEmptyResponse(err))
	assert.NoError(t, ignoreEmptyResponse(nil))
}

func TestFeedPackageStateGetNpmDeprecation(t *testing.T) {
	msg := "old"
	f := &stateFakeNpm{reply: &npm.Package{DeprecateMessage: &msg}}
	c := NewClientWith(f, nil)

	got, err := c.GetNpmDeprecation(context.Background(), stateRef("@acme/left-pad"))
	require.NoError(t, err)
	assert.Equal(t, "old", got)
	assert.Equal(t, "acme", f.getScope)

	f.reply = &npm.Package{}
	got, err = c.GetNpmDeprecation(context.Background(), stateRef("left-pad"))
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, "left-pad", f.getName)

	f.err = errors.New("boom")
	_, err = c.GetNpmDeprecation(context.Background(), stateRef("left-pad"))
	assert.Error(t, err)
}

func TestFeedPackageStateNuGetListed(t *testing.T) {
	no := false
	f := &stateFakeNuget{reply: &nuget.Package{Listed: &no}}
	c := NewClientWith(nil, f)

	require.NoError(t, c.SetNuGetListed(context.Background(), stateRef("Acme.Lib"), false))
	require.NotNil(t, f.update)
	assert.False(t, *f.update.PackageVersionDetails.Listed)
	assert.Equal(t, "Acme.Lib", *f.update.PackageName)
	body, err := json.Marshal(f.update.PackageVersionDetails)
	require.NoError(t, err)
	assert.JSONEq(t, `{"listed":false}`, string(body), "false is sent, not omitted")

	got, err := c.GetNuGetListed(context.Background(), stateRef("Acme.Lib"))
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.False(t, *got)

	f.reply = &nuget.Package{}
	got, err = c.GetNuGetListed(context.Background(), stateRef("Acme.Lib"))
	require.NoError(t, err)
	assert.Nil(t, got, "an unspecified flag is nil")

	f.err = errors.New("boom")
	assert.Error(t, c.SetNuGetListed(context.Background(), stateRef("Acme.Lib"), true))
	_, err = c.GetNuGetListed(context.Background(), stateRef("Acme.Lib"))
	assert.Error(t, err)
}
