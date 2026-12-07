//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func deliveryPlanTestReadDataSource(t *testing.T, work *azdosdkmocks.MockWorkClient, project, id string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := &DeliveryPlanDataSource{client: &client.AggregatedClient{WorkClient: work, Ctx: ctx}}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)

	typ := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, project)
	vals["id"] = tftypes.NewValue(tftypes.String, id)
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func TestDeliveryPlanDataSource_Read(t *testing.T) {
	work := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.GetPlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, deliveryPlanTestProjectID.String(), *args.Project)
			assert.Equal(t, deliveryPlanTestPlanID.String(), *args.Id)
			return deliveryPlanTestAPIPlan(t, "plan-a", 4, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), nil), nil
		},
	)

	resp := deliveryPlanTestReadDataSource(t, work, deliveryPlanTestProjectID.String(), deliveryPlanTestPlanID.String())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var m deliveryPlanModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, "plan-a", m.Name.ValueString())
	assert.Equal(t, deliveryPlanTestPlanID.String(), m.ID.ValueString())
	assert.Len(t, m.TeamBacklogMappings.Elements(), 1)
	var cs deliveryPlanCardSettingsModel
	require.False(t, m.CardSettings.As(context.Background(), &cs, deliveryPlanObjectAsOptions()).HasError())
	assert.True(t, cs.ShowID.ValueBool())
	assert.Equal(t, "fullName", cs.AssignedToDisplayFormat.ValueString())
}

func TestDeliveryPlanDataSource_Read_Errors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		work := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(nil, deliveryPlanTestNotFound())
		resp := deliveryPlanTestReadDataSource(t, work, deliveryPlanTestProjectID.String(), deliveryPlanTestPlanID.String())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("empty body", func(t *testing.T) {
		work := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(&azwork.Plan{}, nil)
		resp := deliveryPlanTestReadDataSource(t, work, deliveryPlanTestProjectID.String(), deliveryPlanTestPlanID.String())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("other error", func(t *testing.T) {
		work := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := deliveryPlanTestReadDataSource(t, work, deliveryPlanTestProjectID.String(), deliveryPlanTestPlanID.String())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
}
