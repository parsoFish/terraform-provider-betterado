//go:build all || feed

package feed

import (
	"context"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackages"
	"github.com/stretchr/testify/require"
)

const (
	feedPackageTestFeedID    = "11111111-1111-1111-1111-111111111111"
	feedPackageTestProjectID = "22222222-2222-2222-2222-222222222222"
	feedPackageTestPackageID = "33333333-3333-3333-3333-333333333333"
)

// feedPackageFakeClient is an in-memory feedpackages.Client.
type feedPackageFakeClient struct {
	mu sync.Mutex

	feedIDs     []feedapi.FeedIdsResult
	feedIDsErr  error
	feedIDsArgs []string

	npmPkg  *npm.Package
	npmErr  error
	npmArgs []feedpackages.NpmVersionArgs

	nugetPkg  *nuget.Package
	nugetErr  error
	nugetArgs []nuget.GetPackageVersionArgs

	mavenPkg  *maven.Package
	mavenErr  error
	mavenArgs []maven.GetPackageVersionArgs

	// dist-tags: tags is the registry's truth; staleReads GETs after a write
	// still return the tags as they were before it.
	tags       map[string]string
	before     map[string]string
	staleReads int
	getErr     error
	setErr     error
	delErr     error
	getCalls   int
	setCalls   []string
	delCalls   []string
}

var _ feedpackages.Client = (*feedPackageFakeClient)(nil)

func (f *feedPackageFakeClient) GetFeedIds(_ context.Context, project string) ([]feedapi.FeedIdsResult, error) {
	f.feedIDsArgs = append(f.feedIDsArgs, project)
	return f.feedIDs, f.feedIDsErr
}

func (f *feedPackageFakeClient) GetNpmPackageVersion(_ context.Context, a feedpackages.NpmVersionArgs) (*npm.Package, error) {
	f.npmArgs = append(f.npmArgs, a)
	return f.npmPkg, f.npmErr
}

func (f *feedPackageFakeClient) GetNugetPackageVersion(_ context.Context, a nuget.GetPackageVersionArgs) (*nuget.Package, error) {
	f.nugetArgs = append(f.nugetArgs, a)
	return f.nugetPkg, f.nugetErr
}

func (f *feedPackageFakeClient) GetMavenPackageVersion(_ context.Context, a maven.GetPackageVersionArgs) (*maven.Package, error) {
	f.mavenArgs = append(f.mavenArgs, a)
	return f.mavenPkg, f.mavenErr
}

func (f *feedPackageFakeClient) GetNpmDistTags(context.Context, feedpackages.DistTagArgs) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.staleReads > 0 && f.before != nil {
		f.staleReads--
		return copyFeedPackageTags(f.before), nil
	}
	return copyFeedPackageTags(f.tags), nil
}

func (f *feedPackageFakeClient) SetNpmDistTag(_ context.Context, a feedpackages.DistTagArgs, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls = append(f.setCalls, a.Tag+"="+version)
	if f.setErr != nil {
		return f.setErr
	}
	f.before = copyFeedPackageTags(f.tags)
	if f.tags == nil {
		f.tags = map[string]string{}
	}
	f.tags[a.Tag] = version
	return nil
}

func (f *feedPackageFakeClient) DeleteNpmDistTag(_ context.Context, a feedpackages.DistTagArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delCalls = append(f.delCalls, a.Tag)
	if f.delErr != nil {
		return f.delErr
	}
	delete(f.tags, a.Tag)
	return nil
}

func copyFeedPackageTags(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// feedPackageDataSourceConfig builds a data source config from a map of
// attribute name -> string or bool; every other attribute is null.
func feedPackageDataSourceConfig(t *testing.T, ds datasource.DataSource, values map[string]any) (tfsdk.Config, dsschema.Schema) {
	t.Helper()
	var schemaResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	raw := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		raw[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range values {
		typ, known := objType.AttributeTypes[name]
		require.True(t, known, "no attribute %q", name)
		raw[name] = tftypes.NewValue(typ, v)
	}
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, raw)}, schemaResp.Schema
}

// feedPackageReadDataSource runs Read of ds against config values.
func feedPackageReadDataSource(t *testing.T, ds datasource.DataSource, values map[string]any) *datasource.ReadResponse {
	t.Helper()
	cfg, s := feedPackageDataSourceConfig(t, ds, values)
	objType := s.Type().TerraformType(context.Background())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}
