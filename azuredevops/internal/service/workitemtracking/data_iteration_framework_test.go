//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func iterationDataTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewIterationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func iterationDataTestNullModel(t *testing.T) iterationDataModel {
	t.Helper()
	childType := types.ObjectType{AttrTypes: iterationChildAttrTypes}
	return iterationDataModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Path: types.StringNull(),
		FetchChildren: types.BoolNull(), Depth: types.Int64Null(), Name: types.StringNull(),
		NodeID: types.Int64Null(), StructureType: types.StringNull(), HasChildren: types.BoolNull(),
		Attributes: types.MapNull(types.StringType), Children: types.ListNull(childType),
	}
}

// iterationDataTestRead runs Read with the given config and returns the response and the stored model.
func iterationDataTestRead(t *testing.T, cfg iterationDataModel, node *workitemtracking.WorkItemClassificationNode, check func(workitemtracking.GetClassificationNodeArgs)) (*datasource.ReadResponse, iterationDataModel) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.GetClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			if check != nil {
				check(a)
			}
			return node, nil
		},
	)
	d := &IterationDataSource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}

	s := iterationDataTestSchema(t)
	cfgState := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, cfgState.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: cfgState.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)

	var got iterationDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func iterationDataTestNode(id int, name, apiPath string, hasChildren bool, children ...workitemtracking.WorkItemClassificationNode) workitemtracking.WorkItemClassificationNode {
	ident := uuid.New()
	structure := workitemtracking.TreeNodeStructureTypeValues.Iteration
	n := workitemtracking.WorkItemClassificationNode{
		Id: converter.Int(id), Identifier: &ident, Name: converter.String(name),
		Path: converter.String(apiPath), StructureType: &structure, HasChildren: &hasChildren,
	}
	if len(children) > 0 {
		n.Children = &children
	}
	return n
}

func TestIterationDataSource_Schema_NewAttributes(t *testing.T) {
	s := iterationDataTestSchema(t)
	require.False(t, s.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"attributes", "node_id", "structure_type", "depth"} {
		require.Contains(t, s.Attributes, name)
	}
	assert.True(t, s.Attributes["attributes"].IsComputed())
	assert.True(t, s.Attributes["node_id"].IsComputed())
	assert.True(t, s.Attributes["structure_type"].IsComputed())
	assert.True(t, s.Attributes["depth"].IsOptional())
}

func TestIterationDataSource_Read_ExposesNodeIDStructureTypeAndAttributes(t *testing.T) {
	root := iterationDataTestNode(10, "Proj", `\Proj\Iteration`, true)
	attrs := map[string]interface{}{"owner": "me", "count": float64(3)}
	root.Attributes = &attrs

	cfg := iterationDataTestNullModel(t)
	cfg.ProjectID = types.StringValue(iterationTestProjectID)
	resp, got := iterationDataTestRead(t, cfg, &root, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, int64(10), got.NodeID.ValueInt64())
	assert.Equal(t, "iteration", got.StructureType.ValueString())
	assert.Equal(t, map[string]string{"owner": "me", "count": "3"}, iterationDataTestStringMap(t, got.Attributes))
	assert.Equal(t, "/", got.Path.ValueString())
}

func iterationDataTestStringMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	for k, v := range m.Elements() {
		out[k] = v.(types.String).ValueString()
	}
	return out
}

func TestIterationDataSource_Read_NodeWithoutAttributesYieldsAnEmptyMap(t *testing.T) {
	root := iterationDataTestNode(10, "Proj", `\Proj\Iteration`, false)
	cfg := iterationDataTestNullModel(t)
	cfg.ProjectID = types.StringValue(iterationTestProjectID)
	resp, got := iterationDataTestRead(t, cfg, &root, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Attributes.IsNull())
	assert.Empty(t, got.Attributes.Elements())
	assert.Empty(t, got.Children.Elements())
}

func TestIterationDataSource_Read_ChildrenCarryNodeIDAndAttributes(t *testing.T) {
	childAttrs := map[string]interface{}{"k": "v"}
	child := iterationDataTestNode(11, "Child", `\Proj\Iteration\Child`, false)
	child.Attributes = &childAttrs
	root := iterationDataTestNode(10, "Proj", `\Proj\Iteration`, true, child)

	cfg := iterationDataTestNullModel(t)
	cfg.ProjectID = types.StringValue(iterationTestProjectID)
	resp, got := iterationDataTestRead(t, cfg, &root, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, got.Children.Elements(), 1)
	obj := got.Children.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, int64(11), obj["node_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "Child", obj["name"].(types.String).ValueString())
	assert.Equal(t, "/Child", obj["path"].(types.String).ValueString())
	assert.Equal(t, iterationTestProjectID, obj["project_id"].(types.String).ValueString())
	assert.False(t, obj["has_children"].(types.Bool).ValueBool())
	assert.Equal(t, map[string]string{"k": "v"}, iterationDataTestStringMap(t, obj["attributes"].(types.Map)))
}

func TestIterationDataSource_Read_DepthIsSentAndTheWholeTreeIsFlattenedDepthFirst(t *testing.T) {
	grand := iterationDataTestNode(13, "Grand", `\Proj\Iteration\A\Grand`, false)
	a := iterationDataTestNode(11, "A", `\Proj\Iteration\A`, true, grand)
	b := iterationDataTestNode(12, "B", `\Proj\Iteration\B`, false)
	root := iterationDataTestNode(10, "Proj", `\Proj\Iteration`, true, a, b)

	cfg := iterationDataTestNullModel(t)
	cfg.ProjectID = types.StringValue(iterationTestProjectID)
	cfg.Depth = types.Int64Value(3)
	var sent workitemtracking.GetClassificationNodeArgs
	resp, got := iterationDataTestRead(t, cfg, &root, func(a workitemtracking.GetClassificationNodeArgs) { sent = a })
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 3, *sent.Depth)
	assert.Equal(t, int64(3), got.Depth.ValueInt64())
	assert.True(t, got.FetchChildren.ValueBool(), "fetch_children follows depth")
	var paths []string
	for _, c := range got.Children.Elements() {
		paths = append(paths, c.(types.Object).Attributes()["path"].(types.String).ValueString())
	}
	assert.Equal(t, []string{"/A", "/A/Grand", "/B"}, paths)
}

func TestIterationDataSource_Read_DepthDefaultsFollowFetchChildren(t *testing.T) {
	cases := []struct {
		name  string
		fetch types.Bool
		depth int
	}{
		{"unset means one level", types.BoolNull(), 1},
		{"true means one level", types.BoolValue(true), 1},
		{"false means none", types.BoolValue(false), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := iterationDataTestNode(10, "Proj", `\Proj\Iteration`, false)
			cfg := iterationDataTestNullModel(t)
			cfg.ProjectID = types.StringValue(iterationTestProjectID)
			cfg.FetchChildren = tc.fetch
			var sent workitemtracking.GetClassificationNodeArgs
			resp, got := iterationDataTestRead(t, cfg, &root, func(a workitemtracking.GetClassificationNodeArgs) { sent = a })
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.depth, *sent.Depth)
			assert.Equal(t, int64(tc.depth), got.Depth.ValueInt64())
		})
	}
}

func TestIterationDataSource_Read_PathIsSentWithoutItsLeadingSlash(t *testing.T) {
	for in, want := range map[string]string{"/Team/Sub": "Team/Sub", "Team/Sub": "Team/Sub", " /Team ": "Team"} {
		node := iterationDataTestNode(10, "Sub", `\Proj\Iteration\Team\Sub`, false)
		cfg := iterationDataTestNullModel(t)
		cfg.ProjectID = types.StringValue(iterationTestProjectID)
		cfg.Path = types.StringValue(in)
		var sent workitemtracking.GetClassificationNodeArgs
		resp, _ := iterationDataTestRead(t, cfg, &node, func(a workitemtracking.GetClassificationNodeArgs) { sent = a })
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		require.NotNil(t, sent.Path)
		assert.Equal(t, want, *sent.Path)
	}

	root := iterationDataTestNode(10, "Proj", `\Proj\Iteration`, false)
	cfg := iterationDataTestNullModel(t)
	cfg.ProjectID = types.StringValue(iterationTestProjectID)
	cfg.Path = types.StringValue("/")
	resp, _ := iterationDataTestRead(t, cfg, &root, func(a workitemtracking.GetClassificationNodeArgs) { assert.Nil(t, a.Path) })
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIterationAttributesToMap_RendersNonStringValuesAsJSON(t *testing.T) {
	m, err := iterationAttributesToMap(&map[string]interface{}{"s": "x", "n": float64(1.5), "b": true, "o": map[string]interface{}{"a": 1}})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"s": "x", "n": "1.5", "b": "true", "o": `{"a":1}`}, iterationDataTestStringMap(t, m))
	_, err = iterationAttributesToMap(&map[string]interface{}{"bad": make(chan int)})
	assert.Error(t, err)
}
