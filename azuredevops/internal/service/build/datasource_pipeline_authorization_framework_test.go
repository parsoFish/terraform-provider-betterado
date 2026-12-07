//go:build all || datasource_pipeline_authorization_framework

package build

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func paDataTestSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	resp := datasource.SchemaResponse{}
	(&PipelineAuthorizationDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp
}

func paDataTestConfig(typ string) pipelineAuthorizationDataSourceModel {
	return pipelineAuthorizationDataSourceModel{
		ID:                types.StringNull(),
		ProjectID:         types.StringValue("proj-guid"),
		PipelineProjectID: types.StringNull(),
		ResourceID:        types.StringValue(paTestQueueID),
		Type:              types.StringValue(typ),
		Authorized:        types.BoolNull(),
		AuthorizedBy:      types.StringNull(),
		AuthorizedOn:      types.StringNull(),
		Pipelines:         types.ListNull(types.ObjectType{AttrTypes: pipelineAuthorizationPipelineAttrTypes}),
	}
}

func paDataTestRead(t *testing.T, m *azdosdkmocks.MockPipelinepermissionsClient, cfg pipelineAuthorizationDataSourceModel) *datasource.ReadResponse {
	t.Helper()
	s := paDataTestSchema(t).Schema
	raw := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	state := tfsdk.State{Schema: s, Raw: raw.Raw}
	require.False(t, state.Set(context.Background(), &cfg).HasError())
	d := &PipelineAuthorizationDataSource{client: &client.AggregatedClient{PipelinePermissionsClient: m, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: state.Raw}}, resp)
	return resp
}

func TestPipelineAuthorizationDataSource_ReadsAllPipelinesAndEachPipeline(t *testing.T) {
	m := azdosdkmocks.NewMockPipelinepermissionsClient(gomock.NewController(t))
	result := paTestAllAuthorized(true)
	result.Pipelines = paTestPipelineAuthorized(5, 9).Pipelines
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(result, nil)

	resp := paDataTestRead(t, m, paDataTestConfig("queue"))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got pipelineAuthorizationDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "proj-guid/queue/"+paTestQueueID, got.ID.ValueString())
	assert.True(t, got.Authorized.ValueBool())
	assert.Equal(t, paTestAuthorizerID, got.AuthorizedBy.ValueString())
	assert.Equal(t, "2026-12-04T10:30:00Z", got.AuthorizedOn.ValueString())
	require.Len(t, got.Pipelines.Elements(), 2)
	first := got.Pipelines.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.Int64Value(5), first["id"])
	assert.Equal(t, types.BoolValue(true), first["authorized"])
	assert.Equal(t, types.StringValue(paTestAuthorizerID), first["authorized_by"])
}

func TestPipelineAuthorizationDataSource_NothingAuthorized(t *testing.T) {
	m := azdosdkmocks.NewMockPipelinepermissionsClient(gomock.NewController(t))
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(paTestPipelineAuthorized(), nil)

	resp := paDataTestRead(t, m, paDataTestConfig("agentpool"))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got pipelineAuthorizationDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Authorized.ValueBool())
	assert.True(t, got.AuthorizedBy.IsNull())
	assert.Empty(t, got.Pipelines.Elements())
	assert.False(t, got.Pipelines.IsNull(), "an empty list, never an unknown or null one")
}

func TestPipelineAuthorizationDataSource_RepositoryIsAddressedWithTheProjectPrefix(t *testing.T) {
	m := azdosdkmocks.NewMockPipelinepermissionsClient(gomock.NewController(t))
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a pipelinepermissions.GetPipelinePermissionsForResourceArgs) (*pipelinepermissions.ResourcePipelinePermissions, error) {
			assert.Equal(t, "proj-guid."+paTestQueueID, *a.ResourceId)
			return paTestAllAuthorized(true), nil
		})

	resp := paDataTestRead(t, m, paDataTestConfig("repository"))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
}

func TestPipelineAuthorizationDataSource_ErrorIsReturned(t *testing.T) {
	m := azdosdkmocks.NewMockPipelinepermissionsClient(gomock.NewController(t))
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := paDataTestRead(t, m, paDataTestConfig("queue"))
	require.True(t, resp.Diagnostics.HasError())
}

func TestPipelineAuthorizationDataSource_SchemaIsReadOnlyBesideTheKey(t *testing.T) {
	attrs := paDataTestSchema(t).Schema.Attributes
	for _, name := range []string{"project_id", "resource_id", "type"} {
		assert.True(t, attrs[name].IsRequired(), "%q is required", name)
	}
	for _, name := range []string{"id", "authorized", "authorized_by", "authorized_on", "pipelines"} {
		assert.True(t, attrs[name].IsComputed(), "%q is computed", name)
	}
}
