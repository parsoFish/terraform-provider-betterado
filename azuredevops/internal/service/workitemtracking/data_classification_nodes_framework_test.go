//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func classificationNodesTestNode(id int, name, apiPath string, structure workitemtracking.TreeNodeStructureType, children ...workitemtracking.WorkItemClassificationNode) workitemtracking.WorkItemClassificationNode {
	ident := uuid.MustParse("aaaaaaaa-0000-0000-0000-00000000000" + string(rune('0'+id%10)))
	n := workitemtracking.WorkItemClassificationNode{
		Id: &id, Identifier: &ident, Name: converter.String(name), Path: converter.String(apiPath),
		StructureType: &structure, HasChildren: converter.Bool(len(children) > 0),
	}
	if len(children) > 0 {
		n.Children = &children
	}
	return n
}

func classificationNodesTestConfig(ids []int64, depth *int64, policy string) classificationNodesDataModel {
	m := classificationNodesDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(witMiscTestProjectID),
		Ids: types.SetNull(types.Int64Type), Depth: types.Int64Null(), ErrorPolicy: types.StringNull(),
		Nodes: types.ListNull(types.ObjectType{AttrTypes: classificationNodesNodeAttrTypes}),
	}
	if ids != nil {
		values := make([]attr.Value, 0, len(ids))
		for _, id := range ids {
			values = append(values, types.Int64Value(id))
		}
		m.Ids = types.SetValueMust(types.Int64Type, values)
	}
	if depth != nil {
		m.Depth = types.Int64Value(*depth)
	}
	if policy != "" {
		m.ErrorPolicy = types.StringValue(policy)
	}
	return m
}

func classificationNodesTestNodeAt(t *testing.T, m classificationNodesDataModel, i int) map[string]attr.Value {
	t.Helper()
	require.Greater(t, len(m.Nodes.Elements()), i)
	return m.Nodes.Elements()[i].(types.Object).Attributes()
}

func TestClassificationNodesDataSource_RootNodes(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetRootNodes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetRootNodesArgs) (*[]workitemtracking.WorkItemClassificationNode, error) {
			assert.Equal(t, witMiscTestProjectID, *args.Project)
			require.NotNil(t, args.Depth)
			assert.Equal(t, 2, *args.Depth)
			return &[]workitemtracking.WorkItemClassificationNode{
				classificationNodesTestNode(1277, "proj", `\proj\Area`, workitemtracking.TreeNodeStructureTypeValues.Area),
				classificationNodesTestNode(
					1272, "proj", `\proj\Iteration`, workitemtracking.TreeNodeStructureTypeValues.Iteration,
					classificationNodesTestNode(1274, "Iteration 1", `\proj\Iteration\Iteration 1`, workitemtracking.TreeNodeStructureTypeValues.Iteration),
					classificationNodesTestNode(1275, "Sprint", `\proj\Iteration\Release\Sprint`, workitemtracking.TreeNodeStructureTypeValues.Iteration),
				),
			}, nil
		},
	)

	depth := int64(2)
	var got classificationNodesDataModel
	resp := witMiscTestDataSourceRead(t, &ClassificationNodesDataSource{client: c}, classificationNodesTestConfig(nil, &depth, ""), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, witMiscTestProjectID, got.ID.ValueString())
	require.Len(t, got.Nodes.Elements(), 4, "two roots and the two descendants of the iteration root, depth first")

	root := classificationNodesTestNodeAt(t, got, 0)
	assert.Equal(t, types.Int64Value(1277), root["id"])
	assert.Equal(t, types.StringValue("area"), root["structure_type"])
	assert.Equal(t, types.StringValue("/"), root["path"])
	assert.Equal(t, types.BoolValue(false), root["has_children"])

	assert.Equal(t, types.StringValue("/"), classificationNodesTestNodeAt(t, got, 1)["path"])
	assert.Equal(t, types.BoolValue(true), classificationNodesTestNodeAt(t, got, 1)["has_children"])
	assert.Equal(t, types.StringValue("/Iteration 1"), classificationNodesTestNodeAt(t, got, 2)["path"])
	assert.Equal(t, types.StringValue("/Release/Sprint"), classificationNodesTestNodeAt(t, got, 3)["path"])
}

func TestClassificationNodesDataSource_ByIDs(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetClassificationNodesArgs) (*[]workitemtracking.WorkItemClassificationNode, error) {
			assert.Equal(t, witMiscTestProjectID, *args.Project)
			assert.ElementsMatch(t, []int{1274, 1275}, *args.Ids)
			assert.Nil(t, args.Depth)
			require.NotNil(t, args.ErrorPolicy)
			assert.Equal(t, workitemtracking.ClassificationNodesErrorPolicyValues.Omit, *args.ErrorPolicy)
			return &[]workitemtracking.WorkItemClassificationNode{
				classificationNodesTestNode(1274, "Iteration 1", `\proj\Iteration\Iteration 1`, workitemtracking.TreeNodeStructureTypeValues.Iteration),
			}, nil
		},
	)

	var got classificationNodesDataModel
	resp := witMiscTestDataSourceRead(t, &ClassificationNodesDataSource{client: c}, classificationNodesTestConfig([]int64{1274, 1275}, nil, "omit"), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.Nodes.Elements(), 1)
	assert.Equal(t, types.StringValue("Iteration 1"), classificationNodesTestNodeAt(t, got, 0)["name"])
}

// errorPolicy=omit answers null for an unknown id: it decodes to an empty node, which is not listed.
func TestClassificationNodesDataSource_OmittedIDIsSkipped(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{
		classificationNodesTestNode(1277, "proj", `\proj\Area`, workitemtracking.TreeNodeStructureTypeValues.Area),
		{},
	}, nil)

	var got classificationNodesDataModel
	resp := witMiscTestDataSourceRead(t, &ClassificationNodesDataSource{client: c}, classificationNodesTestConfig([]int64{1277, 2147000000}, nil, "omit"), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.Nodes.Elements(), 1)
}

func TestClassificationNodesDataSource_ErrorsAreReturned(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetRootNodes(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())

	assert.True(t, witMiscTestDataSourceRead(t, &ClassificationNodesDataSource{client: c}, classificationNodesTestConfig(nil, nil, ""), nil).Diagnostics.HasError())
	assert.True(t, witMiscTestDataSourceRead(t, &ClassificationNodesDataSource{client: c}, classificationNodesTestConfig([]int64{5}, nil, ""), nil).Diagnostics.HasError())
}

func TestClassificationNodesRelativePath(t *testing.T) {
	for in, want := range map[string]string{
		`\proj\Area`:                     "/",
		`\proj\Area\Team`:                "/Team",
		`\proj\Iteration\A\B C`:          "/A/B C",
		`proj\Area\Team`:                 "/Team",
		`/proj/Iteration/Release/Sprint`: "/Release/Sprint",
		"":                               "/",
	} {
		p := in
		assert.Equal(t, want, classificationNodesRelativePath(&p), in)
	}
	assert.Equal(t, "/", classificationNodesRelativePath(nil))
}

func TestClassificationNodesDataSource_SchemaValidation(t *testing.T) {
	var resp datasource.SchemaResponse
	NewClassificationNodesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	attrs := resp.Schema.Attributes

	// The config the validators see: ids is set, so error_policy has what it requires.
	cfgState := tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, cfgState.Set(context.Background(), classificationNodesTestConfig([]int64{5}, nil, "omit")).HasError())
	config := tfsdk.Config{Schema: resp.Schema, Raw: cfgState.Raw}

	rejected := func(vs []validator.String, value string) bool {
		out := &validator.StringResponse{}
		for _, v := range vs {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("error_policy"), Config: config, ConfigValue: types.StringValue(value)}, out)
		}
		return out.Diagnostics.HasError()
	}
	policy := attrs["error_policy"].(dschema.StringAttribute).Validators
	assert.False(t, rejected(policy, "fail"))
	assert.False(t, rejected(policy, "omit"))
	assert.True(t, rejected(policy, "explode"))
	// error_policy without ids is refused.
	noIDs := tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, noIDs.Set(context.Background(), classificationNodesTestConfig(nil, nil, "omit")).HasError())
	out := &validator.StringResponse{}
	for _, v := range policy {
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("error_policy"), Config: tfsdk.Config{Schema: resp.Schema, Raw: noIDs.Raw}, ConfigValue: types.StringValue("omit")}, out)
	}
	assert.True(t, out.Diagnostics.HasError(), "error_policy needs ids")
	assert.True(t, rejected(attrs["project_id"].(dschema.StringAttribute).Validators, "my-project"))

	setRejected := func(values ...int64) bool {
		elems := make([]attr.Value, 0, len(values))
		for _, v := range values {
			elems = append(elems, types.Int64Value(v))
		}
		out := &validator.SetResponse{}
		for _, v := range attrs["ids"].(dschema.SetAttribute).Validators {
			v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("ids"), ConfigValue: types.SetValueMust(types.Int64Type, elems)}, out)
		}
		return out.Diagnostics.HasError()
	}
	assert.False(t, setRejected(1274, 1275))
	assert.True(t, setRejected(), "an empty id list is not a request for the roots: leave ids unset")
	assert.True(t, setRejected(0))
	assert.True(t, setRejected(-3))

	depthRejected := func(value int64) bool {
		out := &validator.Int64Response{}
		for _, v := range attrs["depth"].(dschema.Int64Attribute).Validators {
			v.ValidateInt64(context.Background(), validator.Int64Request{Path: path.Root("depth"), ConfigValue: types.Int64Value(value)}, out)
		}
		return out.Diagnostics.HasError()
	}
	assert.False(t, depthRejected(0))
	assert.False(t, depthRejected(3))
	assert.True(t, depthRejected(-1))
}
