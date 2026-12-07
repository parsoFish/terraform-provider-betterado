//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func taskboardColumnsTestDataSource(t *testing.T) (*TaskboardColumnsDataSource, *azdosdkmocks.MockWorkClient, datasource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	d := &TaskboardColumnsDataSource{client: &client.AggregatedClient{WorkClient: work, Ctx: context.Background()}}
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return d, work, resp, resp.Schema.Type().TerraformType(context.Background())
}

// taskboardColumnsTestDSConfig is a config with only project_id and team_id set.
func taskboardColumnsTestDSConfig(t *testing.T, resp datasource.SchemaResponse) tfsdk.Config {
	t.Helper()
	m := taskboardColumnsModel{
		ID:                types.StringNull(),
		ProjectID:         types.StringValue(taskboardColumnsTestProject),
		TeamID:            types.StringValue(taskboardColumnsTestTeam),
		Columns:           types.ListNull(types.ObjectType{AttrTypes: taskboardColumnAttrTypes}),
		IsCustomized:      types.BoolNull(),
		IsValid:           types.BoolNull(),
		ValidationMessage: types.StringNull(),
	}
	state := tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: resp.Schema, Raw: state.Raw}
}

func TestTaskboardColumnsDataSource_Read(t *testing.T) {
	ctx := context.Background()
	t.Run("reads the columns", func(t *testing.T) {
		d, work, schemaResp, typ := taskboardColumnsTestDataSource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args azwork.GetColumnsArgs) (*azwork.TaskboardColumns, error) {
				assert.Equal(t, taskboardColumnsTestProject, *args.Project)
				assert.Equal(t, taskboardColumnsTestTeam, *args.Team)
				return taskboardColumnsTestAPI(true, taskboardColumnsTestTwoAPIColumns()...), nil
			},
		)
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: taskboardColumnsTestDSConfig(t, schemaResp)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got taskboardColumnsModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, taskboardColumnsTestProject+"/"+taskboardColumnsTestTeam, got.ID.ValueString())
		assert.Equal(t, types.BoolValue(true), got.IsCustomized)
		assert.Equal(t, types.BoolValue(true), got.IsValid)
		var cols []taskboardColumnModel
		require.False(t, got.Columns.ElementsAs(ctx, &cols, false).HasError())
		require.Len(t, cols, 2)
		assert.Equal(t, "To Do", cols[0].Name.ValueString())
		assert.Equal(t, int64(1), cols[1].Order.ValueInt64())
		assert.Equal(t, taskboardColumnsTestDone, cols[1].ID.ValueString())
		assert.Equal(t, 1, len(cols[1].Mappings.Elements()))
	})
	t.Run("a team on the process defaults has no columns", func(t *testing.T) {
		d, work, schemaResp, typ := taskboardColumnsTestDataSource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(taskboardColumnsTestAPI(false), nil)
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: taskboardColumnsTestDSConfig(t, schemaResp)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got taskboardColumnsModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, types.BoolValue(false), got.IsCustomized)
		assert.False(t, got.Columns.IsNull())
		assert.Empty(t, got.Columns.Elements())
	})
	t.Run("an error is returned", func(t *testing.T) {
		d, work, schemaResp, typ := taskboardColumnsTestDataSource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(nil, errors.New("network down"))
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: taskboardColumnsTestDSConfig(t, schemaResp)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "network down")
	})
	t.Run("an empty answer is an error", func(t *testing.T) {
		d, work, schemaResp, typ := taskboardColumnsTestDataSource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(nil, nil)
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: taskboardColumnsTestDSConfig(t, schemaResp)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
}
