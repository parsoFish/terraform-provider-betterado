//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type exclusiveLockDataTestHarness struct {
	d      *ExclusiveLockDataSource
	mock   *azdosdkmocks.MockPipelineschecksextrasClient
	schema dsschema.Schema
}

func newExclusiveLockDataTestHarness(t *testing.T) exclusiveLockDataTestHarness {
	t.Helper()
	var sch datasource.SchemaResponse
	NewExclusiveLockDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	mock := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return exclusiveLockDataTestHarness{
		d:      &ExclusiveLockDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: mock, Ctx: context.Background()}},
		mock:   mock,
		schema: sch.Schema,
	}
}

// config builds the data source configuration: the unset lookup attributes are null.
func (h exclusiveLockDataTestHarness) config(t *testing.T, id, targetID, targetType types.String) tfsdk.Config {
	t.Helper()
	m := exclusiveLockModel{
		ID: id, ProjectID: types.StringValue(exclusiveLockTestProject),
		TargetResourceID: targetID, TargetResourceType: targetType,
		Timeout: types.Int64Null(), LockBehavior: types.StringNull(), Version: types.Int64Null(),
		TargetResourceName: types.StringNull(), CheckTypeName: types.StringNull(),
		CreatedBy: types.StringNull(), CreatedOn: types.StringNull(), ModifiedBy: types.StringNull(),
		ModifiedOn: types.StringNull(), Issue: types.ObjectNull(exclusiveLockIssueAttrTypes),
	}
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Config{Schema: h.schema, Raw: st.Raw}
}

func (h exclusiveLockDataTestHarness) read(t *testing.T, cfg tfsdk.Config) (*datasource.ReadResponse, exclusiveLockModel) {
	t.Helper()
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var got exclusiveLockModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func exclusiveLockDataOtherCheck() *pipelineschecksextras.CheckConfiguration {
	other := exclusiveLockTestAPI(1, "")
	otherType := uuid.MustParse(evaluateBranchProtectionDefId)
	other.Type = &pipelineschecksextras.CheckType{Id: &otherType}
	return other
}

func TestUnitCheckExclusiveLockData_ReadByID(t *testing.T) {
	h := newExclusiveLockDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(exclusiveLockTestAPI(3, "runLatest"), nil)

	resp, got := h.read(t, h.config(t, types.StringValue("52"), types.StringNull(), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "52", got.ID.ValueString())
	assert.Equal(t, "7", got.TargetResourceID.ValueString())
	assert.Equal(t, "endpoint", got.TargetResourceType.ValueString())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, "runLatest", got.LockBehavior.ValueString())
	assert.EqualValues(t, 43200, got.Timeout.ValueInt64())
	assert.EqualValues(t, 3, got.Version.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
}

func TestUnitCheckExclusiveLockData_ReadByIDRejectsAnotherKindOfCheck(t *testing.T) {
	h := newExclusiveLockDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(exclusiveLockDataOtherCheck(), nil)
	resp, _ := h.read(t, h.config(t, types.StringValue("52"), types.StringNull(), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckExclusiveLockData_ReadByIDNotFound(t *testing.T) {
	h := newExclusiveLockDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, exclusiveLockTestNotFound())
	resp, _ := h.read(t, h.config(t, types.StringValue("52"), types.StringNull(), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError(), "a data source never reports a missing check as empty")
}

func TestUnitCheckExclusiveLockData_ReadByIDRejectsANonNumericID(t *testing.T) {
	h := newExclusiveLockDataTestHarness(t)
	resp, _ := h.read(t, h.config(t, types.StringValue("abc"), types.StringNull(), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckExclusiveLockData_ReadByTarget(t *testing.T) {
	h := newExclusiveLockDataTestHarness(t)
	list := []pipelineschecksextras.CheckConfiguration{*exclusiveLockDataOtherCheck(), *exclusiveLockTestAPI(2, "sequential")}
	list[1] = *exclusiveLockTestAPI(2, "")
	h.mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&list, nil)

	resp, got := h.read(t, h.config(t, types.StringNull(), types.StringValue("7"), types.StringValue("endpoint")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "52", got.ID.ValueString())
	assert.Equal(t, "sequential", got.LockBehavior.ValueString(), "a check with no stored behaviour reads as the service default")
}

func TestUnitCheckExclusiveLockData_ReadByTargetNeedsOneMatch(t *testing.T) {
	h := newExclusiveLockDataTestHarness(t)
	none := []pipelineschecksextras.CheckConfiguration{*exclusiveLockDataOtherCheck()}
	h.mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&none, nil)
	resp, _ := h.read(t, h.config(t, types.StringNull(), types.StringValue("7"), types.StringValue("endpoint")))
	assert.True(t, resp.Diagnostics.HasError(), "no exclusive lock on the resource is an error")

	two := []pipelineschecksextras.CheckConfiguration{*exclusiveLockTestAPI(1, "sequential"), *exclusiveLockTestAPI(1, "runLatest")}
	h.mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&two, nil)
	resp, _ = h.read(t, h.config(t, types.StringNull(), types.StringValue("7"), types.StringValue("endpoint")))
	assert.True(t, resp.Diagnostics.HasError(), "two matches are ambiguous")
}

func TestUnitCheckExclusiveLockData_LookupConflict(t *testing.T) {
	null, set := types.StringNull(), types.StringValue("x")
	assert.NotEmpty(t, exclusiveLockLookupConflict(set, set, set), "id and target together")
	assert.NotEmpty(t, exclusiveLockLookupConflict(null, null, null), "no key at all")
	assert.NotEmpty(t, exclusiveLockLookupConflict(null, set, null), "target id without type")
	assert.NotEmpty(t, exclusiveLockLookupConflict(null, null, set), "target type without id")
	assert.Empty(t, exclusiveLockLookupConflict(set, null, null))
	assert.Empty(t, exclusiveLockLookupConflict(null, set, set))
	assert.Empty(t, exclusiveLockLookupConflict(types.StringUnknown(), set, null), "unknown values cannot be judged")
}

func TestUnitCheckExclusiveLockData_ValidateConfigReportsTheConflict(t *testing.T) {
	h := newExclusiveLockDataTestHarness(t)
	resp := &datasource.ValidateConfigResponse{}
	h.d.ValidateConfig(context.Background(), datasource.ValidateConfigRequest{Config: h.config(t, types.StringNull(), types.StringNull(), types.StringNull())}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
