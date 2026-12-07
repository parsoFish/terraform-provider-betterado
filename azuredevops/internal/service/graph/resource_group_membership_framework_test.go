//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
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
	groupMembershipTestGroup = "vssgp.container"
	groupMembershipTestMemA  = "vssgp.member-a"
	groupMembershipTestMemB  = "vssgp.member-b"
)

func groupMembershipTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewGroupMembershipResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func groupMembershipTestRaw(t *testing.T, m groupMembershipResourceModel) tftypes.Value {
	t.Helper()
	s := groupMembershipTestSchema(t)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state.Raw
}

func groupMembershipTestResource(t *testing.T) (*GroupMembershipResource, *azdosdkmocks.MockGraphClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	return &GroupMembershipResource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}, mock
}

func groupMembershipTestState(mode string, members types.Set) groupMembershipResourceModel {
	return groupMembershipResourceModel{
		ID:      types.StringValue(groupMembershipTestGroup),
		Group:   types.StringValue(groupMembershipTestGroup),
		Mode:    types.StringValue(mode),
		Members: members,
	}
}

func groupMembershipTestRead(t *testing.T, r *GroupMembershipResource, state groupMembershipResourceModel) *resource.ReadResponse {
	t.Helper()
	s := groupMembershipTestSchema(t)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: groupMembershipTestRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: groupMembershipTestRaw(t, state)}}, resp)
	return resp
}

func groupMembershipTestServe(mock *azdosdkmocks.MockGraphClient, members ...string) {
	out := make([]graph.GraphMembership, 0, len(members))
	for _, m := range members {
		out = append(out, graph.GraphMembership{ContainerDescriptor: converter.String(groupMembershipTestGroup), MemberDescriptor: converter.String(m)})
	}
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(&out, nil)
}

func TestGroupMembershipResource_Read_GroupGoneRemovesResource(t *testing.T) {
	r, mock := groupMembershipTestResource(t)
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

	resp := groupMembershipTestRead(t, r, groupMembershipTestState("add", strSet(groupMembershipTestMemA)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 on the group removes the membership resource from state")
}

func TestGroupMembershipResource_Read_OtherErrorIsADiagnostic(t *testing.T) {
	r, mock := groupMembershipTestResource(t)
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := groupMembershipTestRead(t, r, groupMembershipTestState("add", strSet(groupMembershipTestMemA)))
	require.True(t, resp.Diagnostics.HasError(), "an error that is not a 404 is reported, never read as gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestGroupMembershipResource_Read_AddModeTracksOnlyStateMembers(t *testing.T) {
	r, mock := groupMembershipTestResource(t)
	groupMembershipTestServe(mock, groupMembershipTestMemA, groupMembershipTestMemB)

	resp := groupMembershipTestRead(t, r, groupMembershipTestState("add", strSet(groupMembershipTestMemA)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupMembershipResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Members.Equal(strSet(groupMembershipTestMemA)), "got %v", got.Members)
}

func TestGroupMembershipResource_Read_OverwriteModeTracksEveryMember(t *testing.T) {
	r, mock := groupMembershipTestResource(t)
	groupMembershipTestServe(mock, groupMembershipTestMemA, groupMembershipTestMemB)

	resp := groupMembershipTestRead(t, r, groupMembershipTestState("overwrite", strSet(groupMembershipTestMemA)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupMembershipResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Members.Equal(strSet(groupMembershipTestMemA, groupMembershipTestMemB)), "got %v", got.Members)
}

func TestGroupMembershipResource_ImportState_SetsIdentityAndDefaultMode(t *testing.T) {
	r, _ := groupMembershipTestResource(t)
	s := groupMembershipTestSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: groupMembershipTestGroup}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupMembershipResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, groupMembershipTestGroup, got.ID.ValueString())
	assert.Equal(t, groupMembershipTestGroup, got.Group.ValueString())
	assert.Equal(t, "add", got.Mode.ValueString())
	assert.True(t, got.Members.IsNull(), "members stay null until Read adopts the current ones")
}

func TestGroupMembershipResource_ImportState_EmptyIDIsRejected(t *testing.T) {
	r, _ := groupMembershipTestResource(t)
	s := groupMembershipTestSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "  "}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestGroupMembershipResource_ImportThenRead_AdoptsEveryCurrentMember(t *testing.T) {
	r, mock := groupMembershipTestResource(t)
	groupMembershipTestServe(mock, groupMembershipTestMemA, groupMembershipTestMemB)

	imported := groupMembershipTestState("add", types.SetNull(types.StringType))
	resp := groupMembershipTestRead(t, r, imported)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupMembershipResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Members.Equal(strSet(groupMembershipTestMemA, groupMembershipTestMemB)), "got %v", got.Members)
	assert.Equal(t, "add", got.Mode.ValueString())
}
