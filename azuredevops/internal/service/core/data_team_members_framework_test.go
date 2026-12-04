//go:build all || core

package core

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func teamMembersDSMember(id, name, unique, descriptor string, admin *bool) webapi.TeamMember {
	return webapi.TeamMember{
		IsTeamAdmin: admin,
		Identity: &webapi.IdentityRef{
			Id:          converter.String(id),
			DisplayName: converter.String(name),
			UniqueName:  converter.String(unique),
			Descriptor:  converter.String(descriptor),
		},
	}
}

func newTeamMembersDSClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	m := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &client.AggregatedClient{CoreClient: m, Ctx: context.Background()}, m
}

func TestTeamMembersDataSource_Schema(t *testing.T) {
	t.Parallel()
	resp := &datasource.SchemaResponse{}
	NewTeamMembersDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"project_id", "team_id"} {
		attr := resp.Schema.Attributes[name]
		assert.Truef(t, attr.IsRequired(), "%s is required", name)
	}
	assert.True(t, resp.Schema.Attributes["members"].IsComputed())
}

func TestTeamMembersDataSource_UUIDValidation(t *testing.T) {
	t.Parallel()
	assert.True(t, teamMembersDataSourceUUID.MatchString(uuid.NewString()))
	assert.False(t, teamMembersDataSourceUUID.MatchString("MyTeam"))
}

func TestFlattenTeamMembersWithIdentities_MapsEveryFieldAndSorts(t *testing.T) {
	t.Parallel()
	yes := true
	got := flattenTeamMembersWithIdentities([]webapi.TeamMember{
		teamMembersDSMember("2", "Zed", "zed@example.test", "aad.zed", nil),
		teamMembersDSMember("1", "Amy", "amy@example.test", "aad.amy", &yes),
		{Identity: nil},
	})
	require.Len(t, got, 3)
	assert.Equal(t, "", got[0].DisplayName.ValueString(), "a member with no identity sorts first, empty")
	assert.False(t, got[0].IsTeamAdmin.ValueBool())
	assert.Equal(t, "Amy", got[1].DisplayName.ValueString())
	assert.Equal(t, "1", got[1].ID.ValueString())
	assert.Equal(t, "amy@example.test", got[1].UniqueName.ValueString())
	assert.Equal(t, "aad.amy", got[1].Descriptor.ValueString())
	assert.True(t, got[1].IsTeamAdmin.ValueBool())
	assert.Equal(t, "Zed", got[2].DisplayName.ValueString())
	assert.False(t, got[2].IsTeamAdmin.ValueBool(), "an omitted isTeamAdmin is false")
}

func TestListTeamMembersWithIdentities_PagesUntilAShortPage(t *testing.T) {
	t.Parallel()
	agg, m := newTeamMembersDSClient(t)
	full := make([]webapi.TeamMember, teamMembersDataSourcePageSize)
	for i := range full {
		full[i] = teamMembersDSMember(fmt.Sprintf("a-%d", i), "n", "u", "d", nil)
	}
	rest := []webapi.TeamMember{teamMembersDSMember("b-0", "n", "u", "d", nil)}
	gomock.InOrder(
		m.EXPECT().GetTeamMembersWithExtendedProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamMembersWithExtendedPropertiesArgs) (*[]webapi.TeamMember, error) {
			assert.Equal(t, 0, *a.Skip)
			assert.Equal(t, teamMembersDataSourcePageSize, *a.Top)
			assert.Equal(t, "proj", *a.ProjectId)
			assert.Equal(t, "team", *a.TeamId)
			return &full, nil
		}),
		m.EXPECT().GetTeamMembersWithExtendedProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetTeamMembersWithExtendedPropertiesArgs) (*[]webapi.TeamMember, error) {
			assert.Equal(t, teamMembersDataSourcePageSize, *a.Skip)
			return &rest, nil
		}),
	)

	got, err := listTeamMembersWithIdentities(context.Background(), agg, "proj", "team")
	require.NoError(t, err)
	assert.Len(t, got, teamMembersDataSourcePageSize+1)
}

func TestListTeamMembersWithIdentities_ServiceIgnoringSkipDoesNotSpin(t *testing.T) {
	t.Parallel()
	agg, m := newTeamMembersDSClient(t)
	full := make([]webapi.TeamMember, teamMembersDataSourcePageSize)
	for i := range full {
		full[i] = teamMembersDSMember(fmt.Sprintf("a-%d", i), "n", "u", "d", nil)
	}
	m.EXPECT().GetTeamMembersWithExtendedProperties(gomock.Any(), gomock.Any()).Return(&full, nil).Times(2)

	got, err := listTeamMembersWithIdentities(context.Background(), agg, "proj", "team")
	require.NoError(t, err)
	assert.Len(t, got, teamMembersDataSourcePageSize, "the repeated page adds nobody and ends the loop")
}

func TestListTeamMembersWithIdentities_EmptyAndError(t *testing.T) {
	t.Parallel()
	agg, m := newTeamMembersDSClient(t)
	m.EXPECT().GetTeamMembersWithExtendedProperties(gomock.Any(), gomock.Any()).Return(&[]webapi.TeamMember{}, nil)
	got, err := listTeamMembersWithIdentities(context.Background(), agg, "proj", "team")
	require.NoError(t, err)
	assert.Empty(t, got)

	m.EXPECT().GetTeamMembersWithExtendedProperties(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	_, err = listTeamMembersWithIdentities(context.Background(), agg, "proj", "team")
	require.Error(t, err)
}

func TestTeamMembersDataSourceRead_SetsState(t *testing.T) {
	t.Parallel()
	agg, m := newTeamMembersDSClient(t)
	yes := true
	m.EXPECT().GetTeamMembersWithExtendedProperties(gomock.Any(), gomock.Any()).Return(&[]webapi.TeamMember{
		teamMembersDSMember("1", "Amy", "amy@example.test", "aad.amy", &yes),
	}, nil)
	ds := &TeamMembersDataSource{client: agg}
	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	projectID, teamID := uuid.NewString(), uuid.NewString()
	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	cfgValues := map[string]tftypes.Value{
		"id":         tftypes.NewValue(tftypes.String, nil),
		"project_id": tftypes.NewValue(tftypes.String, projectID),
		"team_id":    tftypes.NewValue(tftypes.String, teamID),
		"members":    tftypes.NewValue(objType.AttributeTypes["members"], nil),
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}

	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, cfgValues)}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamMembersDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, projectID+"/"+teamID, got.ID.ValueString())
	var members []teamMembersDataSourceMember
	require.False(t, got.Members.ElementsAs(context.Background(), &members, false).HasError())
	require.Len(t, members, 1)
	assert.Equal(t, types.StringValue("aad.amy"), members[0].Descriptor)
	assert.True(t, members[0].IsTeamAdmin.ValueBool())
}

func TestTeamMembersDataSourceRead_ErrorIsADiagnostic(t *testing.T) {
	t.Parallel()
	agg, m := newTeamMembersDSClient(t)
	m.EXPECT().GetTeamMembersWithExtendedProperties(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := &TeamMembersDataSource{client: agg}
	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	cfgValues := map[string]tftypes.Value{
		"id":         tftypes.NewValue(tftypes.String, nil),
		"project_id": tftypes.NewValue(tftypes.String, uuid.NewString()),
		"team_id":    tftypes.NewValue(tftypes.String, uuid.NewString()),
		"members":    tftypes.NewValue(objType.AttributeTypes["members"], nil),
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}

	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, cfgValues)}}, resp)

	assert.True(t, resp.Diagnostics.HasError())
}
