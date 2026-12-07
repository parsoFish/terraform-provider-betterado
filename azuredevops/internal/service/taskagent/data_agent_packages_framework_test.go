//go:build all || data_agent_packages

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/agentpackages"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// agentPackagesFake is an in-memory agentpackages.Client that records its calls.
type agentPackagesFake struct {
	one       *taskagent.PackageMetadata
	list      []taskagent.PackageMetadata
	err       error
	gotOne    []agentpackages.GetPackageArgs
	gotList   []agentpackages.GetPackagesArgs
	listCalls int
}

func (f *agentPackagesFake) GetPackage(_ context.Context, args agentpackages.GetPackageArgs) (*taskagent.PackageMetadata, error) {
	f.gotOne = append(f.gotOne, args)
	return f.one, f.err
}

func (f *agentPackagesFake) GetPackages(_ context.Context, args agentpackages.GetPackagesArgs) (*[]taskagent.PackageMetadata, error) {
	f.listCalls++
	f.gotList = append(f.gotList, args)
	if f.err != nil {
		return nil, f.err
	}
	return &f.list, nil
}

func agentPackagesAPIItem(platform string, major, minor, patch int) taskagent.PackageMetadata {
	created := azuredevops.Time{Time: time.Date(2026, 11, 16, 5, 11, 26, 747000000, time.UTC)}
	return taskagent.PackageMetadata{
		Type:        converter.String("agent"),
		Platform:    converter.String(platform),
		Version:     &taskagent.PackageVersion{Major: &major, Minor: &minor, Patch: &patch},
		DownloadUrl: converter.String("https://example.invalid/vsts-agent-" + platform + ".tar.gz"),
		HashValue:   converter.String("0123abcd"),
		Filename:    converter.String("vsts-agent-" + platform + ".tar.gz"),
		InfoUrl:     converter.String("https://example.invalid/info"),
		CreatedOn:   &created,
	}
}

func agentPackagesConfig(packageType, platform, version types.String) agentPackagesDataModel {
	return agentPackagesDataModel{
		ID: types.StringNull(), PackageType: packageType, Platform: platform, Version: version,
		Packages: nil,
	}
}

func readAgentPackages(t *testing.T, fake *agentPackagesFake, cfg agentPackagesDataModel) (*datasource.ReadResponse, agentPackagesDataModel) {
	t.Helper()
	d := &AgentPackagesDataSource{client: &client.AggregatedClient{AgentPackagesClient: fake, Ctx: context.Background()}}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	config := tfsdk.Config{Schema: schemaResp.Schema}
	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config.Raw = st.Raw

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got agentPackagesDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitAgentPackagesDataSource_ListsEveryPlatformByDefault(t *testing.T) {
	fake := &agentPackagesFake{list: []taskagent.PackageMetadata{
		agentPackagesAPIItem("linux-x64", 5, 282, 0),
		agentPackagesAPIItem("win-x64", 5, 282, 0),
	}}
	resp, got := readAgentPackages(t, fake, agentPackagesConfig(types.StringNull(), types.StringNull(), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, 1, fake.listCalls)
	assert.Equal(t, "agent", *fake.gotList[0].PackageType)
	assert.Equal(t, "", *fake.gotList[0].Platform)
	assert.Equal(t, "agent", got.ID.ValueString())
	assert.Equal(t, "agent", got.PackageType.ValueString())
	require.Len(t, got.Packages, 2)
	first := got.Packages[0]
	assert.Equal(t, "agent", first.Type.ValueString())
	assert.Equal(t, "linux-x64", first.Platform.ValueString())
	assert.Equal(t, "5.282.0", first.Version.ValueString())
	assert.Equal(t, "https://example.invalid/vsts-agent-linux-x64.tar.gz", first.DownloadURL.ValueString())
	assert.Equal(t, "0123abcd", first.HashValue.ValueString())
	assert.Equal(t, "vsts-agent-linux-x64.tar.gz", first.Filename.ValueString())
	assert.Equal(t, "https://example.invalid/info", first.InfoURL.ValueString())
	assert.Equal(t, "2026-11-16T05:11:26Z", first.CreatedOn.ValueString())
}

func TestUnitAgentPackagesDataSource_FiltersByPlatform(t *testing.T) {
	fake := &agentPackagesFake{list: []taskagent.PackageMetadata{agentPackagesAPIItem("win-x64", 5, 281, 1)}}
	resp, got := readAgentPackages(t, fake, agentPackagesConfig(types.StringValue("agent"), types.StringValue("win-x64"), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, 1, fake.listCalls)
	assert.Equal(t, "win-x64", *fake.gotList[0].Platform)
	assert.Equal(t, "agent/win-x64", got.ID.ValueString())
	require.Len(t, got.Packages, 1)
	assert.Equal(t, "5.281.1", got.Packages[0].Version.ValueString())
}

func TestUnitAgentPackagesDataSource_ReadsOneVersion(t *testing.T) {
	one := agentPackagesAPIItem("linux-x64", 5, 282, 0)
	fake := &agentPackagesFake{one: &one}
	resp, got := readAgentPackages(t, fake, agentPackagesConfig(types.StringNull(), types.StringValue("linux-x64"), types.StringValue("5.282.0")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 0, fake.listCalls)
	require.Len(t, fake.gotOne, 1)
	assert.Equal(t, "agent", *fake.gotOne[0].PackageType)
	assert.Equal(t, "linux-x64", *fake.gotOne[0].Platform)
	assert.Equal(t, "5.282.0", *fake.gotOne[0].Version)
	assert.Equal(t, "agent/linux-x64/5.282.0", got.ID.ValueString())
	require.Len(t, got.Packages, 1)
	assert.Equal(t, "linux-x64", got.Packages[0].Platform.ValueString())
}

func TestUnitAgentPackagesDataSource_UnknownTypeYieldsEmptyList(t *testing.T) {
	fake := &agentPackagesFake{list: []taskagent.PackageMetadata{}}
	resp, got := readAgentPackages(t, fake, agentPackagesConfig(types.StringValue("nonsense"), types.StringNull(), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.Packages)
	assert.Empty(t, got.Packages)
	assert.Equal(t, "nonsense", got.PackageType.ValueString())
}

func TestUnitAgentPackagesDataSource_MissingPackagePartsStayNull(t *testing.T) {
	bare := taskagent.PackageMetadata{Platform: converter.String("linux-x64")}
	out := flattenAgentPackages([]taskagent.PackageMetadata{bare})
	require.Len(t, out, 1)
	assert.True(t, out[0].Version.IsNull())
	assert.True(t, out[0].CreatedOn.IsNull())
	assert.True(t, out[0].DownloadURL.IsNull())
	assert.Equal(t, "linux-x64", out[0].Platform.ValueString())
}

func TestUnitAgentPackagesDataSource_ApiErrorsAreDiagnostics(t *testing.T) {
	boom := errors.New("service unavailable")
	listFake := &agentPackagesFake{err: boom}
	resp, _ := readAgentPackages(t, listFake, agentPackagesConfig(types.StringNull(), types.StringNull(), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service unavailable")

	oneFake := &agentPackagesFake{err: boom}
	resp, _ = readAgentPackages(t, oneFake, agentPackagesConfig(types.StringNull(), types.StringValue("linux-x64"), types.StringValue("1.0.0")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service unavailable")
}

func TestUnitAgentPackagesDataSource_VersionValidator(t *testing.T) {
	d := &AgentPackagesDataSource{}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	attr, ok := schemaResp.Schema.Attributes["version"].(datasourceschema.StringAttribute)
	require.True(t, ok)
	require.Len(t, attr.Validators, 2, "a format validator and the platform dependency")

	// The first validator is the format check; the second (AlsoRequires) reads the whole config.
	accepts := func(value string) bool {
		resp := &validator.StringResponse{}
		attr.Validators[0].ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("version"), ConfigValue: types.StringValue(value),
		}, resp)
		return !resp.Diagnostics.HasError()
	}
	for _, good := range []string{"5.282.0", "10.0.12"} {
		assert.True(t, accepts(good), good)
	}
	for _, bad := range []string{"latest", "5.282", "5.282.0.1", "v5.282.0", "5.x.0", ""} {
		assert.False(t, accepts(bad), bad)
	}
}
