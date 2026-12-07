//go:build all || build

package build

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func build05NodesConfig() *buildInformationNodesModel {
	return &buildInformationNodesModel{ID: types.StringNull(), ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129)}
}

func build05NodesClient(f *build05ExtrasFake) *client.AggregatedClient {
	return &client.AggregatedClient{BuildRunExtrasClient: f, Ctx: context.Background()}
}

func TestBuildInformationNodes_SchemaAndMetadata(t *testing.T) {
	t.Parallel()
	s := build05Schema(t, NewBuildInformationNodesDataSource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["build_id"].IsRequired())
	assert.True(t, s.Attributes["nodes"].IsComputed())
	var resp datasource.MetadataResponse
	NewBuildInformationNodesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_build_information_nodes", resp.TypeName)
}

func TestBuildInformationNodes_ReadMapsRows(t *testing.T) {
	t.Parallel()
	at := &azuredevops.Time{Time: time.Date(2026, 7, 3, 6, 51, 43, 0, time.UTC)}
	fake := &build05ExtrasFake{nodes: &[]build.InformationNode{
		{NodeId: build05Int(1), Type: build05Str("CustomSummaryInformation"), Fields: &map[string]string{}},
		{
			NodeId: build05Int(2), ParentId: build05Int(1), Type: build05Str("CustomSummaryInformation"),
			Fields:         &map[string]string{"SectionName": "OpenedWorkItem"},
			LastModifiedBy: build05Str("svc"), LastModifiedDate: at,
		},
	}}
	resp := build05DataSourceRead(t, &BuildInformationNodesDataSource{client: build05NodesClient(fake)}, build05NodesConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildInformationNodesModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())

	assert.Equal(t, "proj", *fake.gotNodesArgs.Project)
	assert.Equal(t, 129, *fake.gotNodesArgs.BuildID)
	assert.Equal(t, "proj/129", out.ID.ValueString())
	require.Len(t, out.Nodes, 2)
	assert.True(t, out.Nodes[0].ParentID.IsNull())
	assert.Empty(t, out.Nodes[0].Fields.Elements())
	assert.Equal(t, int64(1), out.Nodes[1].ParentID.ValueInt64())
	assert.Equal(t, "OpenedWorkItem", out.Nodes[1].Fields.Elements()["SectionName"].(types.String).ValueString())
	assert.Equal(t, "svc", out.Nodes[1].LastModifiedBy.ValueString())
	assert.Equal(t, "2026-07-03T06:51:43Z", out.Nodes[1].LastModifiedDate.ValueString())
}

func TestBuildInformationNodes_NoNodesIsEmptyList(t *testing.T) {
	t.Parallel()
	fake := &build05ExtrasFake{}
	resp := build05DataSourceRead(t, &BuildInformationNodesDataSource{client: build05NodesClient(fake)}, build05NodesConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildInformationNodesModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.NotNil(t, out.Nodes)
	assert.Empty(t, out.Nodes)
}

func TestBuildInformationNodes_NotFoundAndOtherErrors(t *testing.T) {
	t.Parallel()
	resp := build05DataSourceRead(t, &BuildInformationNodesDataSource{client: build05NodesClient(&build05ExtrasFake{nodesErr: build05NotFound()})}, build05NodesConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Build not found", resp.Diagnostics.Errors()[0].Summary())

	resp = build05DataSourceRead(t, &BuildInformationNodesDataSource{client: build05NodesClient(&build05ExtrasFake{nodesErr: build05Err(500, "Boom", "boom")})}, build05NodesConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading build information nodes", resp.Diagnostics.Errors()[0].Summary())
}
