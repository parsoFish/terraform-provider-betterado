//go:build all || pipelinesapproval

package pipelinesapproval

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func pipelineApprovalDataRead(t *testing.T, mock *azdosdkmocks.MockPipelinesapprovalClient, approvalID string) (*datasource.ReadResponse, pipelineApprovalDataModel) {
	t.Helper()
	d := &PipelineApprovalDataSource{client: &client.AggregatedClient{PipelinesApprovalClient: mock, Ctx: context.Background()}}

	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	objType := schemaResp.Schema.Type().TerraformType(context.Background())

	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}
	cfgModel := pipelineApprovalDataModel{
		ProjectID: types.StringValue(pipelineApprovalTestProject), ApprovalID: types.StringValue(approvalID),
		ID: types.StringNull(), Status: types.StringNull(), Comment: types.StringNull(), CreatedOn: types.StringNull(),
		LastModifiedOn: types.StringNull(), ExecutionOrder: types.StringNull(), MinRequiredApprovers: types.Int64Null(),
		Instructions: types.StringNull(), Permissions: types.StringNull(),
		BlockedApprovers: types.ListNull(types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes}),
		Pipeline:         types.ObjectNull(pipelineApprovalPipelineAttrTypes),
		Steps:            types.ListNull(types.ObjectType{AttrTypes: pipelineApprovalStepAttrTypes}),
	}
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: config.Raw}
	require.False(t, plan.Set(context.Background(), &cfgModel).HasError())
	config.Raw = plan.Raw

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got pipelineApprovalDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// pipelinesapproval-037: one approval is readable by its ID, with steps and permissions.
func TestPipelineApprovalDataSource_Read(t *testing.T) {
	mock := azdosdkmocks.NewMockPipelinesapprovalClient(gomock.NewController(t))
	mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoApproval.GetApprovalArgs) (*adoApproval.Approval, error) {
			assert.Equal(t, pipelineApprovalTestProject, *args.Project)
			assert.Equal(t, pipelineApprovalTestApproval, args.ApprovalId.String())
			assert.Equal(t, adoApproval.ApprovalDetailsExpandParameter("steps,permissions"), *args.Expand)
			return pipelineApprovalServed(adoApproval.ApprovalStatusValues.Approved, adoApproval.ApprovalStatusValues.Approved, "ship it"), nil
		},
	)

	resp, got := pipelineApprovalDataRead(t, mock, pipelineApprovalTestApproval)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, pipelineApprovalTestApproval, got.ID.ValueString())
	assert.Equal(t, "approved", got.Status.ValueString())
	assert.Equal(t, "ship it", got.Comment.ValueString())
	assert.Equal(t, "anyOrder", got.ExecutionOrder.ValueString())
	assert.EqualValues(t, 1, got.MinRequiredApprovers.ValueInt64())
	assert.Equal(t, "check the plan", got.Instructions.ValueString())
	assert.Equal(t, "view", got.Permissions.ValueString())
	assert.Len(t, got.BlockedApprovers.Elements(), 1)
	assert.Len(t, got.Steps.Elements(), 1)
	assert.Equal(t, types.Int64Value(42), got.Pipeline.Attributes()["run_id"])
}

func TestPipelineApprovalDataSource_ReadErrors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		mock := azdosdkmocks.NewMockPipelinesapprovalClient(gomock.NewController(t))
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(nil, pipelineApprovalNotFoundError())
		resp, _ := pipelineApprovalDataRead(t, mock, pipelineApprovalTestApproval)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("service error", func(t *testing.T) {
		mock := azdosdkmocks.NewMockPipelinesapprovalClient(gomock.NewController(t))
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp, _ := pipelineApprovalDataRead(t, mock, pipelineApprovalTestApproval)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
	t.Run("malformed id", func(t *testing.T) {
		mock := azdosdkmocks.NewMockPipelinesapprovalClient(gomock.NewController(t))
		resp, _ := pipelineApprovalDataRead(t, mock, "nope")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Invalid approval_id")
	})
}

func TestPipelineApprovalDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewPipelineApprovalDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_pipeline_approval", resp.TypeName)
}
