//go:build all || core

package core

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// teamDataSourceStaleClient is a client whose GET of the team by id serves the
// team's previous name and description while the project's team list already
// holds the new ones: what the service does for over a minute after a rename.
func teamDataSourceStaleClient(t *testing.T, projectID, teamID uuid.UUID) *client.AggregatedClient {
	t.Helper()
	ctrl := gomock.NewController(t)
	coreMock := azdosdkmocks.NewMockCoreClient(ctrl)
	identityMock := azdosdkmocks.NewMockIdentityClient(ctrl)
	securityMock := azdosdkmocks.NewMockSecurityClient(ctrl)
	graphMock := azdosdkmocks.NewMockGraphClient(ctrl)

	coreMock.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(&adocore.WebApiTeam{
		Id:          &teamID,
		ProjectId:   &projectID,
		Name:        converter.String("old name"),
		Description: converter.String("old description"),
	}, nil).AnyTimes()
	coreMock.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(&[]adocore.WebApiTeam{
		listedTeam(uuid.New(), "another team", "x"),
		listedTeam(teamID, "new name", "new description"),
	}, nil).AnyTimes()

	identityMock.EXPECT().ReadMembers(gomock.Any(), gomock.Any()).Return(&[]string{}, nil).AnyTimes()
	actionName, actionBit := "Read", 1
	securityMock.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]security.SecurityNamespaceDescription{
		{Actions: &[]security.ActionDefinition{{Name: &actionName, Bit: &actionBit}}},
	}, nil).AnyTimes()
	securityMock.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()
	descriptor := "vssgp.team"
	graphMock.EXPECT().GetDescriptor(gomock.Any(), gomock.Any()).Return(&graph.GraphDescriptorResult{Value: &descriptor}, nil).AnyTimes()

	return &client.AggregatedClient{
		CoreClient:     coreMock,
		IdentityClient: identityMock,
		SecurityClient: securityMock,
		GraphClient:    graphMock,
		Ctx:            context.Background(),
	}
}

// readTeamDataSource runs the data source's Read with the given config values
// and returns the state it wrote.
func readTeamDataSource(t *testing.T, agg *client.AggregatedClient, projectID uuid.UUID, byTeamID *uuid.UUID, byName string) (teamDataSourceModel, datasource.ReadResponse) {
	t.Helper()
	ds := &TeamDataSource{client: agg}
	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)

	cfg := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		cfg[name] = tftypes.NewValue(typ, nil)
	}
	cfg["project_id"] = tftypes.NewValue(tftypes.String, projectID.String())
	if byTeamID != nil {
		cfg["team_id"] = tftypes.NewValue(tftypes.String, byTeamID.String())
	}
	if byName != "" {
		cfg["name"] = tftypes.NewValue(tftypes.String, byName)
	}

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, cfg)}}, &resp)

	var got teamDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return got, resp
}

func TestTeamDataSourceRead_ByIDTakesNameAndDescriptionFromTheTeamList(t *testing.T) {
	t.Parallel()
	projectID, teamID := uuid.New(), uuid.New()
	agg := teamDataSourceStaleClient(t, projectID, teamID)

	got, resp := readTeamDataSource(t, agg, projectID, &teamID, "")

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new name", got.Name.ValueString(), "the GET by id still serves the old name")
	assert.Equal(t, "new description", got.Description.ValueString())
	assert.Equal(t, teamID.String(), got.TeamID.ValueString())
	assert.Equal(t, teamID.String(), got.ID.ValueString())
	assert.Equal(t, "vssgp.team", got.Descriptor.ValueString())
}

func TestTeamDataSourceRead_ByNameTakesNameAndDescriptionFromTheTeamList(t *testing.T) {
	t.Parallel()
	projectID, teamID := uuid.New(), uuid.New()
	agg := teamDataSourceStaleClient(t, projectID, teamID)

	got, resp := readTeamDataSource(t, agg, projectID, nil, "new name")

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new name", got.Name.ValueString())
	assert.Equal(t, "new description", got.Description.ValueString())
	assert.Equal(t, teamID.String(), got.TeamID.ValueString())
}

func TestTeamDataSourceRead_ATeamTheListDoesNotHoldIsADiagnostic(t *testing.T) {
	t.Parallel()
	projectID, teamID := uuid.New(), uuid.New()
	ctrl := gomock.NewController(t)
	coreMock := azdosdkmocks.NewMockCoreClient(ctrl)
	coreMock.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(&adocore.WebApiTeam{
		Id: &teamID, ProjectId: &projectID, Name: converter.String("deleted but still served"),
	}, nil)
	coreMock.EXPECT().GetTeams(gomock.Any(), gomock.Any()).Return(&[]adocore.WebApiTeam{listedTeam(uuid.New(), "other", "")}, nil)
	agg := &client.AggregatedClient{CoreClient: coreMock, Ctx: context.Background()}

	_, resp := readTeamDataSource(t, agg, projectID, &teamID, "")

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), errTeamNotListed.Error())
}
