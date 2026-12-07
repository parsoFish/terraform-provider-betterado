//go:build all || resource_test_plan

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func TestUnitTestPlanDataFields_SchemaExposesEveryField(t *testing.T) {
	var resp datasource.SchemaResponse
	NewTestPlanDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	for _, name := range []string{
		"description", "state", "owner", "build_id", "build_definition_id", "build_definition_name",
		"release_definition_id", "release_environment_definition_id", "sync_outcome_across_suites",
		"revision", "updated_by", "updated_date", "previous_build_id", "root_suite_id", "root_suite_name",
	} {
		a, ok := resp.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is Computed only", name)
	}
}

func TestUnitTestPlanDataFields_Flatten(t *testing.T) {
	var m testPlanDataModel
	flattenTestPlanData(&m, testPlanFieldsAPIPlan())
	assert.Equal(t, "42", m.PlanID.ValueString())
	assert.Equal(t, "what it covers", m.Description.ValueString())
	assert.Equal(t, "Inactive", m.State.ValueString())
	assert.Equal(t, testPlanFieldsOwnerID, m.Owner.ValueString())
	assert.Equal(t, int64(129), m.BuildID.ValueInt64())
	assert.Equal(t, int64(7), m.BuildDefinitionID.ValueInt64())
	assert.Equal(t, "ci", m.BuildDefinitionName.ValueString())
	assert.Equal(t, int64(11), m.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, int64(12), m.ReleaseEnvironmentDefinitionID.ValueInt64())
	assert.True(t, m.SyncOutcomeAcrossSuites.ValueBool())
	assert.Equal(t, int64(5), m.Revision.ValueInt64())
	assert.Equal(t, int64(100), m.PreviousBuildID.ValueInt64())
	assert.Equal(t, "43", m.RootSuiteID.ValueString())
	assert.Equal(t, "plan", m.RootSuiteName.ValueString())
	assert.Equal(t, testPlanFieldsOwnerID, m.UpdatedBy.ValueString())
	assert.Equal(t, "2026-02-15T10:30:00Z", m.UpdatedDate.ValueString())
}

func testPlanDataFieldsRead(t *testing.T, readErr error) datasource.ReadResponse {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockTestplanClient(ctrl)
	if readErr != nil {
		m.EXPECT().GetTestPlanById(gomock.Any(), gomock.Any()).Return(nil, readErr)
	} else {
		m.EXPECT().GetTestPlanById(gomock.Any(), gomock.Any()).Return(testPlanFieldsAPIPlan(), nil)
	}
	d := &TestPlanDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	cfgModel := testPlanDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(testPlanFieldsProjectID), PlanID: types.StringValue("42"),
	}
	raw := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	// A data-source config has every computed attribute null.
	cfgState := tfsdk.State{Schema: sr.Schema, Raw: raw}
	require.False(t, cfgState.Set(context.Background(), &cfgModel).HasError())
	cfg := tfsdk.Config{Schema: sr.Schema, Raw: cfgState.Raw}
	st := tfsdk.State{Schema: sr.Schema, Raw: raw}

	resp := datasource.ReadResponse{State: st}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	return resp
}

func TestUnitTestPlanDataFields_Read(t *testing.T) {
	resp := testPlanDataFieldsRead(t, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testPlanDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "42", got.ID.ValueString())
	assert.Equal(t, int64(5), got.Revision.ValueInt64())
}

func TestUnitTestPlanDataFields_ReadErrorsAreSurfaced(t *testing.T) {
	resp := testPlanDataFieldsRead(t, errors.New("boom"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	resp = testPlanDataFieldsRead(t, testPlanFieldsStatusError(404))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Test plan not found", resp.Diagnostics.Errors()[0].Summary())
}
