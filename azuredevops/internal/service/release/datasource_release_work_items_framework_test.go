//go:build all || release

package release

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseworkitems"
)

// releaseWorkItemsFake is a releaseworkitems.Client answering with a fixed list
// and recording the arguments it was called with.
type releaseWorkItemsFake struct {
	refs []releaseapi.ReleaseWorkItemRef
	err  error
	got  releaseworkitems.GetReleaseWorkItemsRefsArgs
}

func (f *releaseWorkItemsFake) GetReleaseWorkItemsRefs(_ context.Context, args releaseworkitems.GetReleaseWorkItemsRefsArgs) ([]releaseapi.ReleaseWorkItemRef, error) {
	f.got = args
	return f.refs, f.err
}

func releaseWorkItemsRead(t *testing.T, fake *releaseWorkItemsFake, cfg releaseWorkItemsDataSourceModel) (*datasource.ReadResponse, releaseWorkItemsDataSourceModel) {
	t.Helper()
	d := &releaseWorkItemsDataSource{client: &client.AggregatedClient{ReleaseWorkItemsClient: fake, Ctx: context.Background()}}
	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	s := sresp.Schema

	cfgState := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, cfgState.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)

	var out releaseWorkItemsDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func releaseWorkItemsConfig() releaseWorkItemsDataSourceModel {
	return releaseWorkItemsDataSourceModel{
		ID:            types.StringNull(),
		ProjectID:     types.StringValue("proj"),
		ReleaseID:     types.Int64Value(7),
		BaseReleaseID: types.Int64Null(),
		Top:           types.Int64Null(),
		ArtifactAlias: types.StringNull(),
	}
}

func releaseWorkItemsStr(s string) *string { return &s }

func TestReleaseWorkItemsDataSource_Schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewReleaseWorkItemsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	attrs := resp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	assert.True(t, attrs["release_id"].IsRequired())
	assert.True(t, attrs["base_release_id"].IsOptional())
	assert.True(t, attrs["top"].IsOptional())
	assert.True(t, attrs["artifact_alias"].IsOptional())
	assert.True(t, attrs["work_items"].IsComputed())
	assert.True(t, attrs["id"].IsComputed())
}

func TestReleaseWorkItemsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseWorkItemsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_work_items", resp.TypeName)
}

func TestReleaseWorkItemsDataSource_ReadsEveryWorkItemOfARelease(t *testing.T) {
	fake := &releaseWorkItemsFake{refs: []releaseapi.ReleaseWorkItemRef{
		{Id: releaseWorkItemsStr("12"), Title: releaseWorkItemsStr("first"), Type: releaseWorkItemsStr("Bug"), State: releaseWorkItemsStr("Active"), Provider: releaseWorkItemsStr("TFSGit")},
		{Id: releaseWorkItemsStr("13")},
	}}
	cfg := releaseWorkItemsConfig()
	cfg.BaseReleaseID = types.Int64Value(5)
	cfg.Top = types.Int64Value(20)
	cfg.ArtifactAlias = types.StringValue("_build")

	resp, out := releaseWorkItemsRead(t, fake, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, fake.got.Project)
	assert.Equal(t, "proj", *fake.got.Project)
	assert.Equal(t, 7, *fake.got.ReleaseId)
	assert.Equal(t, 5, *fake.got.BaseReleaseId)
	assert.Equal(t, 20, *fake.got.Top)
	assert.Equal(t, "_build", *fake.got.ArtifactAlias)

	assert.Equal(t, "release-work-items-proj-7", out.ID.ValueString())
	require.Len(t, out.WorkItems, 2)
	assert.Equal(t, "12", out.WorkItems[0].ID.ValueString())
	assert.Equal(t, "first", out.WorkItems[0].Title.ValueString())
	assert.Equal(t, "Bug", out.WorkItems[0].Type.ValueString())
	assert.Equal(t, "Active", out.WorkItems[0].State.ValueString())
	assert.Equal(t, "TFSGit", out.WorkItems[0].Provider.ValueString())
	assert.Equal(t, "13", out.WorkItems[1].ID.ValueString())
	assert.Equal(t, "", out.WorkItems[1].Title.ValueString(), "absent fields read as empty, not null")
}

func TestReleaseWorkItemsDataSource_OmitsUnsetFilters(t *testing.T) {
	fake := &releaseWorkItemsFake{}
	resp, out := releaseWorkItemsRead(t, fake, releaseWorkItemsConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, fake.got.BaseReleaseId)
	assert.Nil(t, fake.got.Top)
	assert.Nil(t, fake.got.ArtifactAlias)
	assert.NotNil(t, out.WorkItems, "an empty list is an empty list, not null")
	assert.Empty(t, out.WorkItems)
}

func TestReleaseWorkItemsDataSource_ErrorIsADiagnostic(t *testing.T) {
	fake := &releaseWorkItemsFake{err: errors.New("boom")}
	resp, _ := releaseWorkItemsRead(t, fake, releaseWorkItemsConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestReleaseWorkItemsDataSource_UnconfiguredClientIsADiagnostic(t *testing.T) {
	d := &releaseWorkItemsDataSource{}
	resp := &datasource.ReadResponse{}
	d.Read(context.Background(), datasource.ReadRequest{}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
