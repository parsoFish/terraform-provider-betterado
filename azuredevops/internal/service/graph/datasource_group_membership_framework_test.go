//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	groupMembershipDSSubjectA = "vssgp.subject-a"
	groupMembershipDSSubjectB = "vssgp.subject-b"
	groupMembershipDSParent   = "vssgp.parent"
)

func groupMembershipDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGroupMembershipDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func groupMembershipDSNullModel() groupMembershipDataSourceModel {
	objType := types.ObjectType{AttrTypes: groupMembershipEdgeAttrTypes}
	return groupMembershipDataSourceModel{
		ID: types.StringNull(), GroupDescriptor: types.StringNull(),
		SubjectDescriptors: types.SetNull(types.StringType), Direction: types.StringNull(),
		Members: types.ListNull(types.StringType), ContainerDescriptor: types.ListNull(types.StringType),
		Memberships: types.ListNull(objType),
	}
}

func groupMembershipDSRaw(t *testing.T, m groupMembershipDataSourceModel) tftypes.Value {
	t.Helper()
	s := groupMembershipDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st.Raw
}

func groupMembershipDSRead(t *testing.T, mock *azdosdkmocks.MockGraphClient, cfg groupMembershipDataSourceModel) (*datasource.ReadResponse, groupMembershipDataSourceModel) {
	t.Helper()
	s := groupMembershipDSSchema(t)
	d := &groupMembershipDataSource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: groupMembershipDSRaw(t, groupMembershipDSNullModel())}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: groupMembershipDSRaw(t, cfg)}}, resp)
	var got groupMembershipDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func groupMembershipDSMock(t *testing.T) *azdosdkmocks.MockGraphClient {
	t.Helper()
	return azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
}

func groupMembershipDSEdge(member, container string) graph.GraphMembership {
	return graph.GraphMembership{MemberDescriptor: converter.String(member), ContainerDescriptor: converter.String(container)}
}

func groupMembershipDSStrings(t *testing.T, l types.List) []string {
	t.Helper()
	var out []string
	require.False(t, l.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestGroupMembershipDataSource_Schema_ExposesDirectionAndContainers(t *testing.T) {
	s := groupMembershipDSSchema(t)
	for _, name := range []string{"group_descriptor", "subject_descriptors", "direction"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsOptional(), name)
	}
	for _, name := range []string{"id", "members", "container_descriptors", "memberships"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
	}
	_, hasDepth := s.Attributes["depth"]
	assert.False(t, hasDepth, "the service only traverses one level (VS860019), so depth is not an input")
}

func TestGroupMembershipDataSource_Read_DefaultsToDownOneLevel(t *testing.T) {
	mock := groupMembershipDSMock(t)
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			assert.Equal(t, groupMembershipDSSubjectA, *args.SubjectDescriptor)
			assert.Equal(t, graph.GraphTraversalDirectionValues.Down, *args.Direction)
			assert.Equal(t, 1, *args.Depth)
			return &[]graph.GraphMembership{
				groupMembershipDSEdge("vssgp.m1", groupMembershipDSSubjectA),
				groupMembershipDSEdge("vssgp.m2", groupMembershipDSSubjectA),
			}, nil
		},
	)

	cfg := groupMembershipDSNullModel()
	cfg.GroupDescriptor = types.StringValue(groupMembershipDSSubjectA)
	resp, got := groupMembershipDSRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, groupMembershipDSSubjectA, got.ID.ValueString())
	assert.Equal(t, "down", got.Direction.ValueString())
	assert.Equal(t, []string{"vssgp.m1", "vssgp.m2"}, groupMembershipDSStrings(t, got.Members))
	assert.Equal(t, []string{groupMembershipDSSubjectA}, groupMembershipDSStrings(t, got.ContainerDescriptor))
	assert.Len(t, got.Memberships.Elements(), 2)
}

func TestGroupMembershipDataSource_Read_UpListsTheContainers(t *testing.T) {
	mock := groupMembershipDSMock(t)
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			assert.Equal(t, graph.GraphTraversalDirectionValues.Up, *args.Direction)
			return &[]graph.GraphMembership{
				groupMembershipDSEdge(groupMembershipDSSubjectA, groupMembershipDSParent),
				groupMembershipDSEdge(groupMembershipDSSubjectA, "vssgp.parent2"),
			}, nil
		},
	)

	cfg := groupMembershipDSNullModel()
	cfg.GroupDescriptor = types.StringValue(groupMembershipDSSubjectA)
	cfg.Direction = types.StringValue("up")
	resp, got := groupMembershipDSRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "up", got.Direction.ValueString())
	assert.Equal(t, []string{groupMembershipDSParent, "vssgp.parent2"}, groupMembershipDSStrings(t, got.ContainerDescriptor))
	assert.Equal(t, []string{groupMembershipDSSubjectA}, groupMembershipDSStrings(t, got.Members), "the repeated member is listed once")
}

func TestGroupMembershipDataSource_Read_SeveralSubjectsAreQueriedAndAttributed(t *testing.T) {
	mock := groupMembershipDSMock(t)
	served := map[string][]graph.GraphMembership{
		groupMembershipDSSubjectA: {groupMembershipDSEdge("vssgp.m1", groupMembershipDSSubjectA)},
		groupMembershipDSSubjectB: {groupMembershipDSEdge("vssgp.m1", groupMembershipDSSubjectB), groupMembershipDSEdge("vssgp.m2", groupMembershipDSSubjectB)},
	}
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			out := served[*args.SubjectDescriptor]
			return &out, nil
		},
	).Times(2)

	cfg := groupMembershipDSNullModel()
	cfg.SubjectDescriptors = types.SetValueMust(types.StringType, []attr.Value{
		types.StringValue(groupMembershipDSSubjectB), types.StringValue(groupMembershipDSSubjectA),
	})
	resp, got := groupMembershipDSRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Len(t, got.ID.ValueString(), 64, "the id of a batch is a hash of the sorted subjects")
	assert.Equal(t, []string{"vssgp.m1", "vssgp.m2"}, groupMembershipDSStrings(t, got.Members), "members across subjects are distinct")
	assert.Equal(t, []string{groupMembershipDSSubjectA, groupMembershipDSSubjectB}, groupMembershipDSStrings(t, got.ContainerDescriptor))
	require.Len(t, got.Memberships.Elements(), 3)
	first := got.Memberships.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(groupMembershipDSSubjectA), first["subject_descriptor"], "subjects are read in sorted order")
}

func TestGroupMembershipDataSource_Read_BatchIDIsIndependentOfOrder(t *testing.T) {
	a := groupMembershipDSNullModel()
	a.SubjectDescriptors = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("x"), types.StringValue("y")})
	b := groupMembershipDSNullModel()
	b.SubjectDescriptors = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("y"), types.StringValue("x")})
	_, idA, _ := groupMembershipSubjects(context.Background(), a)
	_, idB, _ := groupMembershipSubjects(context.Background(), b)
	assert.Equal(t, idA, idB)
}

func TestGroupMembershipDataSource_Read_ErrorNamesTheSubject(t *testing.T) {
	mock := groupMembershipDSMock(t)
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	cfg := groupMembershipDSNullModel()
	cfg.GroupDescriptor = types.StringValue(groupMembershipDSSubjectA)
	resp, _ := groupMembershipDSRead(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), groupMembershipDSSubjectA)
}

func groupMembershipDSValidateString(t *testing.T, name, value string) bool {
	t.Helper()
	a := groupMembershipDSSchema(t).Attributes[name].(dsschema.StringAttribute)
	failed := false
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), ConfigValue: types.StringValue(value)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestGroupMembershipDataSource_GroupDescriptorMustNotBeEmpty(t *testing.T) {
	assert.True(t, groupMembershipDSValidateString(t, "group_descriptor", ""), "empty is rejected")
	assert.False(t, groupMembershipDSValidateString(t, "group_descriptor", "vssgp.abc"), "a descriptor is accepted")
}

func TestGroupMembershipDataSource_DirectionIsDownOrUp(t *testing.T) {
	for _, ok := range []string{"down", "up"} {
		assert.False(t, groupMembershipDSValidateString(t, "direction", ok), ok)
	}
	for _, bad := range []string{"", "sideways", "Down", "unknown"} {
		assert.True(t, groupMembershipDSValidateString(t, "direction", bad), bad)
	}
}

func TestGroupMembershipDataSource_SubjectDescriptorsRejectEmptyValues(t *testing.T) {
	a := groupMembershipDSSchema(t).Attributes["subject_descriptors"].(dsschema.SetAttribute)
	check := func(vals ...string) bool {
		elems := make([]attr.Value, 0, len(vals))
		for _, v := range vals {
			elems = append(elems, types.StringValue(v))
		}
		failed := false
		for _, v := range a.Validators {
			resp := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("subject_descriptors"), ConfigValue: types.SetValueMust(types.StringType, elems)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, check("vssgp.a", "vssgp.b"))
	assert.True(t, check(), "an empty set is rejected")
	assert.True(t, check("vssgp.a", ""), "an empty element is rejected")
}

func TestGroupMembershipDataSource_ExactlyOneOfGroupAndSubjects(t *testing.T) {
	d := &groupMembershipDataSource{}
	s := groupMembershipDSSchema(t)
	validators := d.ConfigValidators(context.Background())
	require.NotEmpty(t, validators)

	run := func(m groupMembershipDataSourceModel) bool {
		resp := &datasource.ValidateConfigResponse{}
		for _, v := range validators {
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: groupMembershipDSRaw(t, m)}}, resp)
		}
		return resp.Diagnostics.HasError()
	}

	neither := groupMembershipDSNullModel()
	assert.True(t, run(neither), "neither set")

	one := groupMembershipDSNullModel()
	one.GroupDescriptor = types.StringValue("vssgp.a")
	assert.False(t, run(one))

	both := one
	both.SubjectDescriptors = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("vssgp.b")})
	assert.True(t, run(both), "both set")
}
