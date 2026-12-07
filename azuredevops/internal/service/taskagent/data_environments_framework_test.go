//go:build all || data_environments

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func environmentsDataSourceFixture(t *testing.T) (*EnvironmentsDataSource, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	m := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	return &EnvironmentsDataSource{client: &client.AggregatedClient{TaskAgentClient: m, Ctx: context.Background()}}, m
}

func environmentsConfig(projectID string, name types.String) environmentsDataModel {
	return environmentsDataModel{ID: types.StringNull(), ProjectID: types.StringValue(projectID), Name: name}
}

func TestUnitEnvironmentsDataSource_Read_FlattensTheEnvironmentsOrderedByID(t *testing.T) {
	d, m := environmentsDataSourceFixture(t)
	project := uuid.New().String()
	created := time.Date(2026, 12, 4, 6, 24, 4, 0, time.UTC)
	m.EXPECT().GetEnvironments(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetEnvironmentsArgs) (*taskagent.GetEnvironmentsResponseValue, error) {
			assert.Equal(t, project, *args.Project)
			assert.Nil(t, args.Name)
			assert.Nil(t, args.ContinuationToken)
			return &taskagent.GetEnvironmentsResponseValue{Value: []taskagent.EnvironmentInstance{
				{Id: converter.Int(7), Name: converter.String("later")},
				{
					Id: converter.Int(3), Name: converter.String("first"), Description: converter.String("about"),
					CreatedBy: &webapi.IdentityRef{DisplayName: converter.String("Creator One")}, CreatedOn: &azuredevops.Time{Time: created},
					LastModifiedBy: &webapi.IdentityRef{DisplayName: converter.String("Editor Two")}, LastModifiedOn: &azuredevops.Time{Time: created},
				},
			}}, nil
		},
	)

	resp := taskagent23ReadDataSource(t, d, environmentsConfig(project, types.StringNull()))
	var got environmentsDataModel
	taskagent23State(t, resp, &got)

	assert.Equal(t, project, got.ID.ValueString())
	require.Len(t, got.Environments, 2)
	first, second := got.Environments[0], got.Environments[1]
	assert.Equal(t, int64(3), first.ID.ValueInt64())
	assert.Equal(t, "first", first.Name.ValueString())
	assert.Equal(t, "about", first.Description.ValueString())
	assert.Equal(t, "Creator One", first.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T06:24:04Z", first.CreatedOn.ValueString())
	assert.Equal(t, "Editor Two", first.LastModifiedBy.ValueString())
	assert.Equal(t, int64(7), second.ID.ValueInt64())
	assert.Equal(t, "", second.Description.ValueString())
}

func TestUnitEnvironmentsDataSource_Read_FollowsTheContinuationToken(t *testing.T) {
	d, m := environmentsDataSourceFixture(t)
	project := uuid.New().String()
	gomock.InOrder(
		m.EXPECT().GetEnvironments(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.GetEnvironmentsArgs) (*taskagent.GetEnvironmentsResponseValue, error) {
				assert.Nil(t, args.ContinuationToken)
				return &taskagent.GetEnvironmentsResponseValue{
					Value:             []taskagent.EnvironmentInstance{{Id: converter.Int(1), Name: converter.String("one")}},
					ContinuationToken: "page-2",
				}, nil
			},
		),
		m.EXPECT().GetEnvironments(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.GetEnvironmentsArgs) (*taskagent.GetEnvironmentsResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "page-2", *args.ContinuationToken)
				return &taskagent.GetEnvironmentsResponseValue{Value: []taskagent.EnvironmentInstance{{Id: converter.Int(2), Name: converter.String("two")}}}, nil
			},
		),
	)

	resp := taskagent23ReadDataSource(t, d, environmentsConfig(project, types.StringNull()))
	var got environmentsDataModel
	taskagent23State(t, resp, &got)
	require.Len(t, got.Environments, 2)
	assert.Equal(t, "two", got.Environments[1].Name.ValueString())
}

func TestUnitEnvironmentsDataSource_Read_StopsWhenTheTokenRepeats(t *testing.T) {
	d, m := environmentsDataSourceFixture(t)
	m.EXPECT().GetEnvironments(gomock.Any(), gomock.Any()).Return(&taskagent.GetEnvironmentsResponseValue{
		Value:             []taskagent.EnvironmentInstance{{Id: converter.Int(1), Name: converter.String("one")}},
		ContinuationToken: "same",
	}, nil).Times(2)

	resp := taskagent23ReadDataSource(t, d, environmentsConfig(uuid.New().String(), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "twice")
}

func TestUnitEnvironmentsDataSource_Read_PassesTheNameFilter(t *testing.T) {
	d, m := environmentsDataSourceFixture(t)
	project := uuid.New().String()
	m.EXPECT().GetEnvironments(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetEnvironmentsArgs) (*taskagent.GetEnvironmentsResponseValue, error) {
			require.NotNil(t, args.Name)
			assert.Equal(t, "prod", *args.Name)
			return &taskagent.GetEnvironmentsResponseValue{}, nil
		},
	)

	resp := taskagent23ReadDataSource(t, d, environmentsConfig(project, types.StringValue("prod")))
	var got environmentsDataModel
	taskagent23State(t, resp, &got)
	assert.Equal(t, project+"/prod", got.ID.ValueString())
	assert.NotNil(t, got.Environments)
	assert.Empty(t, got.Environments)
}

func TestUnitEnvironmentsDataSource_Read_ReturnsTheApiError(t *testing.T) {
	d, m := environmentsDataSourceFixture(t)
	m.EXPECT().GetEnvironments(gomock.Any(), gomock.Any()).Return(nil, errors.New("project not found"))

	resp := taskagent23ReadDataSource(t, d, environmentsConfig(uuid.New().String(), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "project not found")
}

func TestUnitEnvironmentsDataSource_SchemaRejectsABadProjectOrName(t *testing.T) {
	schemaResp := datasource.SchemaResponse{}
	(&EnvironmentsDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)

	assert.True(t, taskagent23StringValid(t, schemaResp.Schema, "project_id", uuid.New().String()))
	assert.False(t, taskagent23StringValid(t, schemaResp.Schema, "project_id", "Contoso Web"))
	assert.True(t, taskagent23StringValid(t, schemaResp.Schema, "name", "prod"))
	assert.False(t, taskagent23StringValid(t, schemaResp.Schema, "name", "   "))
}
