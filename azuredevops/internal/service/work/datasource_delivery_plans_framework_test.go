//go:build all || work

package work

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	deliveryPlansTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	deliveryPlansTestPlanID    = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	deliveryPlansTestTeamID    = "11111111-2222-3333-4444-555555555555"
)

func deliveryPlansTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewDeliveryPlansDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func deliveryPlansTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
	t.Helper()
	s := deliveryPlansTestSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.SetAttribute(context.Background(), path.Root("project_id"), deliveryPlansTestProjectID).HasError())

	d := &DeliveryPlansDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

// deliveryPlansTestPlans returns a plan with every field the data source reads
// and one with only a name, the least the service sends.
func deliveryPlansTestPlans(t *testing.T) *[]adowork.Plan {
	t.Helper()
	planID := uuid.MustParse(deliveryPlansTestPlanID)
	planType := adowork.PlanTypeValues.DeliveryTimelineView
	permissions := adowork.PlanUserPermissions("view, edit")
	var properties interface{}
	require.NoError(t, json.Unmarshal([]byte(`{"teamBacklogMappings":[{"teamId":"`+deliveryPlansTestTeamID+`","categoryReferenceName":"Microsoft.FeatureCategory"}],"cardSettings":{}}`), &properties))
	return &[]adowork.Plan{
		{
			Id:                 &planID,
			Name:               converter.String("Roadmap"),
			Type:               &planType,
			Description:        converter.String("Quarterly roadmap"),
			Revision:           converter.Int(4),
			CreatedDate:        &azuredevops.Time{Time: time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)},
			ModifiedDate:       &azuredevops.Time{Time: time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC)},
			CreatedByIdentity:  &webapi.IdentityRef{Id: converter.String("user-1"), DisplayName: converter.String("Fabrikam Planner")},
			ModifiedByIdentity: &webapi.IdentityRef{Id: converter.String("user-2"), DisplayName: converter.String("Contoso Editor")},
			UserPermissions:    &permissions,
			Properties:         properties,
		},
		{Name: converter.String("Bare")},
	}
}

func TestDeliveryPlansDataSource_Schema(t *testing.T) {
	s := deliveryPlansTestSchema(t)
	require.Contains(t, s.Attributes, "project_id")
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, n := range []string{"id", "plans"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestDeliveryPlansDataSource_Read_FlattensEveryPlan(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetPlans(gomock.Any(), adowork.GetPlansArgs{
		Project: converter.String(deliveryPlansTestProjectID),
	}).Return(deliveryPlansTestPlans(t), nil)

	resp := deliveryPlansTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got deliveryPlansModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, deliveryPlansTestProjectID, got.ID.ValueString())

	var plans []deliveryPlansPlanModel
	require.False(t, got.Plans.ElementsAs(context.Background(), &plans, false).HasError())
	require.Len(t, plans, 2)

	roadmap := plans[0]
	assert.Equal(t, deliveryPlansTestPlanID, roadmap.ID.ValueString())
	assert.Equal(t, "Roadmap", roadmap.Name.ValueString())
	assert.Equal(t, "deliveryTimelineView", roadmap.Type.ValueString())
	assert.Equal(t, "Quarterly roadmap", roadmap.Description.ValueString())
	assert.Equal(t, int64(4), roadmap.Revision.ValueInt64())
	assert.Equal(t, "2026-12-01T10:30:00Z", roadmap.CreatedDate.ValueString())
	assert.Equal(t, "2026-12-02T11:00:00Z", roadmap.ModifiedDate.ValueString())
	assert.True(t, roadmap.LastAccessed.IsNull())
	assert.Equal(t, "view, edit", roadmap.UserPermissions.ValueString())

	var by deliveryPlansIdentityModel
	require.False(t, roadmap.CreatedBy.As(context.Background(), &by, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Fabrikam Planner", by.DisplayName.ValueString())
	assert.Equal(t, "user-1", by.ID.ValueString())
	require.False(t, roadmap.ModifiedBy.As(context.Background(), &by, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Contoso Editor", by.DisplayName.ValueString())

	var mappings []deliveryPlansMappingModel
	require.False(t, roadmap.TeamBacklogMappings.ElementsAs(context.Background(), &mappings, false).HasError())
	require.Len(t, mappings, 1)
	assert.Equal(t, deliveryPlansTestTeamID, mappings[0].TeamID.ValueString())
	assert.Equal(t, "Microsoft.FeatureCategory", mappings[0].CategoryReferenceName.ValueString())

	bare := plans[1]
	assert.Equal(t, "Bare", bare.Name.ValueString())
	assert.True(t, bare.ID.IsNull())
	assert.True(t, bare.Type.IsNull())
	assert.True(t, bare.Revision.IsNull())
	assert.True(t, bare.CreatedDate.IsNull())
	assert.True(t, bare.CreatedBy.IsNull())
	assert.True(t, bare.UserPermissions.IsNull())
	assert.False(t, bare.TeamBacklogMappings.IsNull())
	assert.Empty(t, bare.TeamBacklogMappings.Elements())
}

func TestDeliveryPlansDataSource_Read_NoPlansIsAnEmptyList(t *testing.T) {
	for name, answer := range map[string]*[]adowork.Plan{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockWorkClient(ctrl)
			mock.EXPECT().GetPlans(gomock.Any(), gomock.Any()).Return(answer, nil)

			resp := deliveryPlansTestRead(t, mock)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var got deliveryPlansModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.False(t, got.Plans.IsNull())
			assert.Empty(t, got.Plans.Elements())
		})
	}
}

func TestDeliveryPlansDataSource_Read_APIErrorIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetPlans(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF401019: the project does not exist"))

	resp := deliveryPlansTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF401019")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), deliveryPlansTestProjectID)
}

func TestDeliveryPlansDataSource_Read_MalformedPropertiesIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetPlans(gomock.Any(), gomock.Any()).Return(&[]adowork.Plan{
		{Name: converter.String("Broken"), Properties: "not an object"},
	}, nil)

	resp := deliveryPlansTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Broken")
}
