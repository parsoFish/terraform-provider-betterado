//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const inheritedStateTestID = "99999999-8888-7777-6666-555555555555"

func inheritedStateTestRead(t *testing.T, state *workitemtrackingprocess.WorkItemStateResultModel) inheritedStateResourceModel {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	mock.EXPECT().GetStateDefinition(gomock.Any(), gomock.Any()).Return(state, nil)

	r := NewInheritedStateResource()
	var cfg resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &cfg)
	require.False(t, cfg.Diagnostics.HasError())

	schemaResp, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, inheritedStateTestID),
		"process_id":        tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, "Custom.Bug"),
		"name":              tftypes.NewValue(tftypes.String, "New"),
	})
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model inheritedStateResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return model
}

func TestUnitInheritedStateResource_ReadExposesColorCategoryOrderAndCustomizationType(t *testing.T) {
	id := uuid.MustParse(inheritedStateTestID)
	customization := workitemtrackingprocess.CustomizationTypeValues.Inherited
	model := inheritedStateTestRead(t, &workitemtrackingprocess.WorkItemStateResultModel{
		Id: &id, Name: strPtr("New"), Color: strPtr("b2b2b2"), StateCategory: strPtr("Proposed"),
		Order: intPtr(1), CustomizationType: &customization, Hidden: boolPtr(true),
	})
	assert.Equal(t, "b2b2b2", model.Color.ValueString())
	assert.Equal(t, "Proposed", model.StateCategory.ValueString())
	assert.EqualValues(t, 1, model.Order.ValueInt64())
	assert.Equal(t, "inherited", model.CustomizationType.ValueString())
	assert.False(t, model.Visible.ValueBool())
}

func TestUnitInheritedStateResource_ReadKeepsComputedKnownWhenServiceOmitsThem(t *testing.T) {
	id := uuid.MustParse(inheritedStateTestID)
	model := inheritedStateTestRead(t, &workitemtrackingprocess.WorkItemStateResultModel{Id: &id, Name: strPtr("New")})
	for name, v := range map[string]interface{ IsNull() bool }{
		"color": model.Color, "state_category": model.StateCategory, "order": model.Order, "customization_type": model.CustomizationType,
	} {
		assert.False(t, v.IsNull(), "%s must not be null", name)
	}
}
