//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"testing"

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

type restAPIDataTestHarness struct {
	d      *RestAPIDataSource
	mock   *azdosdkmocks.MockPipelineschecksextrasClient
	schema dsschema.Schema
}

func newRestAPIDataTestHarness(t *testing.T) restAPIDataTestHarness {
	t.Helper()
	var sch datasource.SchemaResponse
	NewRestAPIDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	mock := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return restAPIDataTestHarness{
		d:      &RestAPIDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: mock, Ctx: context.Background()}},
		mock:   mock,
		schema: sch.Schema,
	}
}

// config builds the data source configuration: the unset lookup attributes are null.
func (h restAPIDataTestHarness) config(t *testing.T, id, targetID, targetType, displayName types.String) tfsdk.Config {
	t.Helper()
	m := restAPIModel{
		ID: id, ProjectID: types.StringValue(restAPITestProject),
		TargetResourceID: targetID, TargetResourceType: targetType, DisplayName: displayName,
		ConnectedServiceNameSelector: types.StringNull(), ConnectedServiceName: types.StringNull(),
		Method: types.StringNull(), Body: types.StringNull(), Headers: types.StringNull(),
		RetryInterval: types.Int64Null(), SuccessCriteria: types.StringNull(), URLSuffix: types.StringNull(),
		VariableGroupName: types.StringNull(), CompletionEvent: types.StringNull(), Timeout: types.Int64Null(),
		Version: types.Int64Null(), TargetResourceName: types.StringNull(), CheckTypeName: types.StringNull(),
		CreatedBy: types.StringNull(), CreatedOn: types.StringNull(), ModifiedBy: types.StringNull(),
		ModifiedOn: types.StringNull(), Issue: types.ObjectNull(restAPICheckIssueAttrTypes),
	}
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Config{Schema: h.schema, Raw: st.Raw}
}

func (h restAPIDataTestHarness) read(t *testing.T, cfg tfsdk.Config) (*datasource.ReadResponse, restAPIModel) {
	t.Helper()
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var got restAPIModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func restAPIDataOtherTaskCheck() *pipelineschecksextras.CheckConfiguration {
	other := restAPITestAPI(1, "Contoso branch gate")
	other.Settings = map[string]interface{}{"definitionRef": map[string]interface{}{"id": evaluateBranchProtectionDefId}, "displayName": "Contoso branch gate"}
	return other
}

func TestUnitCheckRestAPIData_ReadByID(t *testing.T) {
	h := newRestAPIDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(restAPITestAPI(3, "Contoso gate"), nil)

	resp, got := h.read(t, h.config(t, types.StringValue("41"), types.StringNull(), types.StringNull(), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "41", got.ID.ValueString())
	assert.Equal(t, "Contoso gate", got.DisplayName.ValueString())
	assert.Equal(t, "7", got.TargetResourceID.ValueString())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, "POST", got.Method.ValueString())
	assert.Equal(t, "Callback", got.CompletionEvent.ValueString())
	assert.EqualValues(t, 0, got.RetryInterval.ValueInt64(), "an unset retry interval reads as its default, not null")
	assert.EqualValues(t, 3, got.Version.ValueInt64())
}

func TestUnitCheckRestAPIData_ReadByIDRejectsAnotherKindOfCheck(t *testing.T) {
	h := newRestAPIDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(restAPIDataOtherTaskCheck(), nil)
	resp, _ := h.read(t, h.config(t, types.StringValue("41"), types.StringNull(), types.StringNull(), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckRestAPIData_ReadByIDNotFound(t *testing.T) {
	h := newRestAPIDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, restAPITestNotFound())
	resp, _ := h.read(t, h.config(t, types.StringValue("41"), types.StringNull(), types.StringNull(), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError(), "a data source must fail on a missing check")
}

func TestUnitCheckRestAPIData_ReadByIDDisplayNameMismatch(t *testing.T) {
	h := newRestAPIDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(restAPITestAPI(3, "Contoso gate"), nil)
	resp, _ := h.read(t, h.config(t, types.StringValue("41"), types.StringNull(), types.StringNull(), types.StringValue("Another gate")))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckRestAPIData_ReadByTarget(t *testing.T) {
	h := newRestAPIDataTestHarness(t)
	var asked pipelineschecksextras.GetCheckConfigurationsOnResourceArgs
	h.mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
			asked = a
			list := []pipelineschecksextras.CheckConfiguration{*restAPIDataOtherTaskCheck(), *restAPITestAPI(1, "Contoso gate")}
			return &list, nil
		},
	)
	resp, got := h.read(t, h.config(t, types.StringNull(), types.StringValue("7"), types.StringValue("endpoint"), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "endpoint", *asked.ResourceType)
	assert.Equal(t, "7", *asked.ResourceId)
	assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *asked.Expand)
	assert.Equal(t, "Contoso gate", got.DisplayName.ValueString(), "the other kind of task check is skipped")
}

func TestUnitCheckRestAPIData_ReadByTargetNeedsOneMatch(t *testing.T) {
	two := []pipelineschecksextras.CheckConfiguration{*restAPITestAPI(1, "Contoso gate"), *restAPITestAPI(1, "Fabrikam gate")}
	none := []pipelineschecksextras.CheckConfiguration{*restAPIDataOtherTaskCheck()}

	h := newRestAPIDataTestHarness(t)
	h.mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&two, nil).Times(2)
	resp, _ := h.read(t, h.config(t, types.StringNull(), types.StringValue("7"), types.StringValue("endpoint"), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError(), "two matches are ambiguous")

	resp, got := h.read(t, h.config(t, types.StringNull(), types.StringValue("7"), types.StringValue("endpoint"), types.StringValue("Fabrikam gate")))
	require.False(t, resp.Diagnostics.HasError(), "display_name picks one: %v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam gate", got.DisplayName.ValueString())

	h.mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&none, nil)
	resp, _ = h.read(t, h.config(t, types.StringNull(), types.StringValue("7"), types.StringValue("endpoint"), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError(), "no REST API check on the resource")
}

func TestUnitCheckRestAPIData_LookupConflict(t *testing.T) {
	s, null, unknown := types.StringValue, types.StringNull(), types.StringUnknown()
	assert.Empty(t, restAPILookupConflict(s("41"), null, null))
	assert.Empty(t, restAPILookupConflict(null, s("7"), s("endpoint")))
	assert.Empty(t, restAPILookupConflict(unknown, null, null), "an unknown id cannot be judged yet")
	assert.NotEmpty(t, restAPILookupConflict(null, null, null), "no lookup key")
	assert.NotEmpty(t, restAPILookupConflict(null, s("7"), null), "a target needs its type")
	assert.NotEmpty(t, restAPILookupConflict(null, null, s("endpoint")), "a target needs its id")
	assert.NotEmpty(t, restAPILookupConflict(s("41"), s("7"), s("endpoint")), "id and target together")
}

func TestUnitCheckRestAPIData_ValidateConfigReportsTheConflict(t *testing.T) {
	h := newRestAPIDataTestHarness(t)
	resp := &datasource.ValidateConfigResponse{}
	h.d.ValidateConfig(context.Background(), datasource.ValidateConfigRequest{Config: h.config(t, types.StringNull(), types.StringNull(), types.StringNull(), types.StringNull())}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
