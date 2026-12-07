//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

func businessHoursDataSourceSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewBusinessHoursDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp.Schema
}

// businessHoursDataSourceConfig is a configuration naming only what the practitioner sets.
func businessHoursDataSourceConfig(t *testing.T, id, targetID, targetType string) tfsdk.Config {
	t.Helper()
	s := businessHoursDataSourceSchema(t)
	opt := func(v string) types.String {
		if v == "" {
			return types.StringNull()
		}
		return types.StringValue(v)
	}
	m := businessHoursModel{
		ID: opt(id), ProjectID: types.StringValue(businessHoursTestProjectID),
		TargetResourceID: opt(targetID), TargetResourceType: opt(targetType),
		TargetResourceName: types.StringNull(), CheckTypeName: types.StringNull(), DisplayName: types.StringNull(),
		TimeZone: types.StringNull(), StartTime: types.StringNull(), EndTime: types.StringNull(),
		Monday: types.BoolNull(), Tuesday: types.BoolNull(), Wednesday: types.BoolNull(), Thursday: types.BoolNull(),
		Friday: types.BoolNull(), Saturday: types.BoolNull(), Sunday: types.BoolNull(),
		LinkedVariableGroup: types.StringNull(), RetryInterval: types.Int64Null(), Timeout: types.Int64Null(), Version: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedOn: types.StringNull(), ModifiedBy: types.StringNull(), ModifiedOn: types.StringNull(),
		Issue: types.ObjectNull(businessHoursIssueAttrTypes),
	}
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func businessHoursDataSourceRead(t *testing.T, m *azdosdkmocks.MockPipelineschecksextrasClient, cfg tfsdk.Config) *datasource.ReadResponse {
	t.Helper()
	d := &BusinessHoursDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: m, Ctx: context.Background()}}
	s := businessHoursDataSourceSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func businessHoursDataSourceMock(t *testing.T) *azdosdkmocks.MockPipelineschecksextrasClient {
	t.Helper()
	return azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
}

func TestBusinessHoursDataSource_Schema(t *testing.T) {
	s := businessHoursDataSourceSchema(t)
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, n := range []string{"id", "target_resource_id", "target_resource_type"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{
		"target_resource_name", "check_type_name", "display_name", "time_zone", "start_time", "end_time",
		"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday", "linked_variable_group", "retry_interval", "timeout", "version",
		"created_by", "created_on", "modified_by", "modified_on", "issue",
	} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}

func TestBusinessHoursDataSource_ValidateConfig(t *testing.T) {
	d := &BusinessHoursDataSource{}
	invalid := func(id, targetID, targetType string) bool {
		resp := &datasource.ValidateConfigResponse{}
		d.ValidateConfig(context.Background(), datasource.ValidateConfigRequest{Config: businessHoursDataSourceConfig(t, id, targetID, targetType)}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, invalid("9", "", ""))
	assert.False(t, invalid("", "42", "endpoint"))
	assert.True(t, invalid("", "", ""), "nothing to find the check by")
	assert.True(t, invalid("", "42", ""), "the type is missing")
	assert.True(t, invalid("", "", "endpoint"), "the resource id is missing")
	assert.True(t, invalid("9", "42", "endpoint"), "both ways at once")
}

func TestBusinessHoursDataSource_ReadByID(t *testing.T) {
	m := businessHoursDataSourceMock(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			assert.Equal(t, 9, *a.Id)
			assert.Equal(t, businessHoursTestProjectID, *a.Project)
			assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *a.Expand)
			return businessHoursAPICheck(t, 3, "office hours"), nil
		})
	resp := businessHoursDataSourceRead(t, m, businessHoursDataSourceConfig(t, "9", "", ""))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got businessHoursModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, "office hours", got.DisplayName.ValueString())
	assert.Equal(t, "42", got.TargetResourceID.ValueString())
	assert.Equal(t, "endpoint", got.TargetResourceType.ValueString())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, int64(3), got.Version.ValueInt64())
	assert.Equal(t, "09:00", got.StartTime.ValueString())
	assert.Equal(t, "17:00", got.EndTime.ValueString())
	assert.Equal(t, "UTC", got.TimeZone.ValueString())
	assert.True(t, got.Monday.ValueBool())
	assert.True(t, got.Tuesday.ValueBool())
	assert.False(t, got.Sunday.ValueBool())
	assert.Equal(t, "Ada", got.CreatedBy.ValueString())
}

func TestBusinessHoursDataSource_ReadByIDErrors(t *testing.T) {
	m := businessHoursDataSourceMock(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, businessHoursStatusError(http.StatusNotFound))
	resp := businessHoursDataSourceRead(t, m, businessHoursDataSourceConfig(t, "9", "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not found")

	other := businessHoursAPICheck(t, 1, "x")
	other.Settings.(map[string]interface{})["definitionRef"] = map[string]interface{}{"id": evaluateBranchProtectionDefId}
	m = businessHoursDataSourceMock(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(other, nil)
	resp = businessHoursDataSourceRead(t, m, businessHoursDataSourceConfig(t, "9", "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a business hours check")

	m = businessHoursDataSourceMock(t)
	resp = businessHoursDataSourceRead(t, m, businessHoursDataSourceConfig(t, "nine", "", ""))
	assert.True(t, resp.Diagnostics.HasError(), "a non-numeric id is rejected before any call")
}

func businessHoursOnResource(t *testing.T, checks ...pipelineschecksextras.CheckConfiguration) *azdosdkmocks.MockPipelineschecksextrasClient {
	t.Helper()
	m := businessHoursDataSourceMock(t)
	m.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
			assert.Equal(t, "42", *a.ResourceId)
			assert.Equal(t, "endpoint", *a.ResourceType)
			assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *a.Expand)
			return &checks, nil
		})
	return m
}

func TestBusinessHoursDataSource_ReadByTargetPicksTheBusinessHoursCheck(t *testing.T) {
	approval := pipelineschecksextras.CheckConfiguration{Id: converter.Int(5), Settings: map[string]interface{}{}}
	branchControl := *businessHoursAPICheck(t, 1, "branches")
	branchControl.Id = converter.Int(6)
	branchControl.Settings.(map[string]interface{})["definitionRef"] = map[string]interface{}{"id": evaluateBranchProtectionDefId}
	m := businessHoursOnResource(t, approval, branchControl, *businessHoursAPICheck(t, 2, "office hours"))

	resp := businessHoursDataSourceRead(t, m, businessHoursDataSourceConfig(t, "", "42", "endpoint"))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got businessHoursModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, "office hours", got.DisplayName.ValueString())
}

func TestBusinessHoursDataSource_ReadByTargetNoneOrSeveral(t *testing.T) {
	resp := businessHoursDataSourceRead(t, businessHoursOnResource(t), businessHoursDataSourceConfig(t, "", "42", "endpoint"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no business hours check found")

	second := *businessHoursAPICheck(t, 1, "other")
	second.Id = converter.Int(10)
	resp = businessHoursDataSourceRead(t, businessHoursOnResource(t, *businessHoursAPICheck(t, 1, "office hours"), second), businessHoursDataSourceConfig(t, "", "42", "endpoint"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "2 business hours checks found")
}
