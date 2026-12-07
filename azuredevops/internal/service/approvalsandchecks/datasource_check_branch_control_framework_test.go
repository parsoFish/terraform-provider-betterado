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

func branchControlDataSourceSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewBranchControlDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp.Schema
}

// branchControlDataSourceConfig is a configuration naming only what the practitioner sets.
func branchControlDataSourceConfig(t *testing.T, id, targetID, targetType string) tfsdk.Config {
	t.Helper()
	s := branchControlDataSourceSchema(t)
	opt := func(v string) types.String {
		if v == "" {
			return types.StringNull()
		}
		return types.StringValue(v)
	}
	m := branchControlModel{
		ID: opt(id), ProjectID: types.StringValue(branchControlTestProjectID),
		TargetResourceID: opt(targetID), TargetResourceType: opt(targetType),
		TargetResourceName: types.StringNull(), CheckTypeName: types.StringNull(), DisplayName: types.StringNull(),
		AllowedBranches: types.StringNull(), VerifyBranchProtection: types.BoolNull(), IgnoreUnknownProtectionStatus: types.BoolNull(),
		LinkedVariableGroup: types.StringNull(), RetryInterval: types.Int64Null(), Timeout: types.Int64Null(), Version: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedOn: types.StringNull(), ModifiedBy: types.StringNull(), ModifiedOn: types.StringNull(),
		Issue: types.ObjectNull(branchControlIssueAttrTypes),
	}
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func branchControlDataSourceRead(t *testing.T, m *azdosdkmocks.MockPipelineschecksextrasClient, cfg tfsdk.Config) *datasource.ReadResponse {
	t.Helper()
	d := &BranchControlDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: m, Ctx: context.Background()}}
	s := branchControlDataSourceSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func branchControlDataSourceMock(t *testing.T) *azdosdkmocks.MockPipelineschecksextrasClient {
	t.Helper()
	return azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
}

func TestBranchControlDataSource_Schema(t *testing.T) {
	s := branchControlDataSourceSchema(t)
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, n := range []string{"id", "target_resource_id", "target_resource_type"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{
		"target_resource_name", "check_type_name", "display_name", "allowed_branches", "verify_branch_protection",
		"ignore_unknown_protection_status", "linked_variable_group", "retry_interval", "timeout", "version",
		"created_by", "created_on", "modified_by", "modified_on", "issue",
	} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}

func TestBranchControlDataSource_ValidateConfig(t *testing.T) {
	d := &BranchControlDataSource{}
	invalid := func(id, targetID, targetType string) bool {
		resp := &datasource.ValidateConfigResponse{}
		d.ValidateConfig(context.Background(), datasource.ValidateConfigRequest{Config: branchControlDataSourceConfig(t, id, targetID, targetType)}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, invalid("9", "", ""))
	assert.False(t, invalid("", "42", "endpoint"))
	assert.True(t, invalid("", "", ""), "nothing to find the check by")
	assert.True(t, invalid("", "42", ""), "the type is missing")
	assert.True(t, invalid("", "", "endpoint"), "the resource id is missing")
	assert.True(t, invalid("9", "42", "endpoint"), "both ways at once")
}

func TestBranchControlDataSource_ReadByID(t *testing.T) {
	m := branchControlDataSourceMock(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			assert.Equal(t, 9, *a.Id)
			assert.Equal(t, branchControlTestProjectID, *a.Project)
			assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *a.Expand)
			return branchControlAPICheck(t, 3, "guard"), nil
		})
	resp := branchControlDataSourceRead(t, m, branchControlDataSourceConfig(t, "9", "", ""))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got branchControlModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, "guard", got.DisplayName.ValueString())
	assert.Equal(t, "42", got.TargetResourceID.ValueString())
	assert.Equal(t, "endpoint", got.TargetResourceType.ValueString())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, int64(3), got.Version.ValueInt64())
	assert.True(t, got.VerifyBranchProtection.ValueBool())
	assert.Equal(t, "Ada", got.CreatedBy.ValueString())
}

func TestBranchControlDataSource_ReadByIDErrors(t *testing.T) {
	m := branchControlDataSourceMock(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, branchControlStatusError(http.StatusNotFound))
	resp := branchControlDataSourceRead(t, m, branchControlDataSourceConfig(t, "9", "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not found")

	other := branchControlAPICheck(t, 1, "x")
	other.Settings.(map[string]interface{})["definitionRef"] = map[string]interface{}{"id": evaluateBusinessHoursDefId}
	m = branchControlDataSourceMock(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(other, nil)
	resp = branchControlDataSourceRead(t, m, branchControlDataSourceConfig(t, "9", "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a branch control check")

	m = branchControlDataSourceMock(t)
	resp = branchControlDataSourceRead(t, m, branchControlDataSourceConfig(t, "nine", "", ""))
	assert.True(t, resp.Diagnostics.HasError(), "a non-numeric id is rejected before any call")
}

func branchControlOnResource(t *testing.T, checks ...pipelineschecksextras.CheckConfiguration) *azdosdkmocks.MockPipelineschecksextrasClient {
	t.Helper()
	m := branchControlDataSourceMock(t)
	m.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
			assert.Equal(t, "42", *a.ResourceId)
			assert.Equal(t, "endpoint", *a.ResourceType)
			assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *a.Expand)
			return &checks, nil
		})
	return m
}

func TestBranchControlDataSource_ReadByTargetPicksTheBranchControlCheck(t *testing.T) {
	approval := pipelineschecksextras.CheckConfiguration{Id: converter.Int(5), Settings: map[string]interface{}{}}
	hours := *branchControlAPICheck(t, 1, "hours")
	hours.Id = converter.Int(6)
	hours.Settings.(map[string]interface{})["definitionRef"] = map[string]interface{}{"id": evaluateBusinessHoursDefId}
	m := branchControlOnResource(t, approval, hours, *branchControlAPICheck(t, 2, "guard"))

	resp := branchControlDataSourceRead(t, m, branchControlDataSourceConfig(t, "", "42", "endpoint"))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got branchControlModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, "guard", got.DisplayName.ValueString())
}

func TestBranchControlDataSource_ReadByTargetNoneOrSeveral(t *testing.T) {
	resp := branchControlDataSourceRead(t, branchControlOnResource(t), branchControlDataSourceConfig(t, "", "42", "endpoint"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no branch control check found")

	second := *branchControlAPICheck(t, 1, "other")
	second.Id = converter.Int(10)
	resp = branchControlDataSourceRead(t, branchControlOnResource(t, *branchControlAPICheck(t, 1, "guard"), second), branchControlDataSourceConfig(t, "", "42", "endpoint"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "2 branch control checks found")
}
