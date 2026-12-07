//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const businessHoursTestProjectID = "11111111-2222-3333-4444-555555555555"

func businessHoursResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&BusinessHoursResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp
}

func businessHoursTestResource(t *testing.T) (*BusinessHoursResource, *azdosdkmocks.MockPipelineschecksextrasClient) {
	t.Helper()
	m := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return &BusinessHoursResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: m, Ctx: context.Background()}}, m
}

func businessHoursNullRaw(t *testing.T) tftypes.Value {
	t.Helper()
	s := businessHoursResourceSchema(t).Schema
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func businessHoursRawOf(t *testing.T, m businessHoursModel) tftypes.Value {
	t.Helper()
	s := businessHoursResourceSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: businessHoursNullRaw(t)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

// businessHoursPlanModel is a model as Terraform plans a create: what the service fills in is
// unknown.
func businessHoursPlanModel() businessHoursModel {
	return businessHoursModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(businessHoursTestProjectID),
		TargetResourceID:    types.StringValue("42"),
		TargetResourceType:  types.StringValue("endpoint"),
		TargetResourceName:  types.StringUnknown(),
		CheckTypeName:       types.StringUnknown(),
		DisplayName:         types.StringValue("office hours"),
		TimeZone:            types.StringValue("UTC"),
		StartTime:           types.StringValue("09:00"),
		EndTime:             types.StringValue("17:00"),
		Monday:              types.BoolValue(true),
		Tuesday:             types.BoolValue(true),
		Wednesday:           types.BoolValue(false),
		Thursday:            types.BoolValue(false),
		Friday:              types.BoolValue(false),
		Saturday:            types.BoolValue(false),
		Sunday:              types.BoolValue(false),
		LinkedVariableGroup: types.StringValue("shared-vars"),
		RetryInterval:       types.Int64Value(7),
		Timeout:             types.Int64Unknown(),
		Version:             types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedOn:           types.StringUnknown(),
		ModifiedBy:          types.StringUnknown(),
		ModifiedOn:          types.StringUnknown(),
		Issue:               types.ObjectUnknown(businessHoursIssueAttrTypes),
	}
}

func businessHoursTestTime(t *testing.T, s string) *azuredevops.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	require.NoError(t, err)
	return &azuredevops.Time{Time: ts}
}

// businessHoursAPICheck is a check configuration as the service returns it.
func businessHoursAPICheck(t *testing.T, version int, displayName string) *pipelineschecksextras.CheckConfiguration {
	t.Helper()
	return &pipelineschecksextras.CheckConfiguration{
		Id:        converter.Int(9),
		Version:   converter.Int(version),
		Timeout:   converter.Int(1440),
		Resource:  &pipelineschecksextras.Resource{Id: converter.String("42"), Type: converter.String("endpoint"), Name: converter.String("Contoso endpoint")},
		Type:      &pipelineschecksextras.CheckType{Name: converter.String("Task Check")},
		CreatedBy: &webapi.IdentityRef{DisplayName: converter.String("Ada")}, CreatedOn: businessHoursTestTime(t, "2026-01-02T03:04:05Z"),
		ModifiedBy: &webapi.IdentityRef{DisplayName: converter.String("Grace")}, ModifiedOn: businessHoursTestTime(t, "2026-02-03T04:05:06Z"),
		Settings: map[string]interface{}{
			"displayName":         displayName,
			"definitionRef":       map[string]interface{}{"id": evaluateBusinessHoursDefId},
			"linkedVariableGroup": "shared-vars",
			"retryInterval":       float64(7),
			"inputs": map[string]interface{}{
				"businessDays": "Monday, Tuesday",
				"startTime":    "09:00",
				"endTime":      "17:00",
				"timeZone":     "UTC",
			},
		},
	}
}

func TestBusinessHoursSchema_NewAttributes(t *testing.T) {
	s := businessHoursResourceSchema(t).Schema
	for _, n := range []string{"target_resource_name", "check_type_name", "created_by", "created_on", "modified_by", "modified_on", "issue"} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
	for _, n := range []string{"linked_variable_group", "retry_interval"} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsOptional(), n)
	}
}

func businessHoursStringErrors(t *testing.T, attribute string, value string) bool {
	t.Helper()
	s := businessHoursResourceSchema(t).Schema
	a, ok := s.Attributes[attribute].(interface{ StringValidators() []validator.String })
	require.True(t, ok, attribute)
	failed := false
	for _, v := range a.StringValidators() {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestBusinessHoursSchema_Validators(t *testing.T) {
	cases := []struct {
		attribute string
		accepted  []string
		rejected  []string
	}{
		{"project_id", []string{businessHoursTestProjectID}, []string{"", "not-a-uuid", "Contoso Web"}},
		{"target_resource_id", []string{"42", "a-b"}, []string{"", "   "}},
		{"target_resource_type", []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}, []string{"", "pipeline", "Endpoint"}},
		{"display_name", []string{"x", "Managed by Terraform"}, []string{""}},
	}
	for _, c := range cases {
		for _, v := range c.accepted {
			assert.False(t, businessHoursStringErrors(t, c.attribute, v), "%s accepts %q", c.attribute, v)
		}
		for _, v := range c.rejected {
			assert.True(t, businessHoursStringErrors(t, c.attribute, v), "%s rejects %q", c.attribute, v)
		}
	}
}

func TestBusinessHoursSchema_TimeoutRange(t *testing.T) {
	s := businessHoursResourceSchema(t).Schema
	a, ok := s.Attributes["timeout"].(interface{ Int64Validators() []validator.Int64 })
	require.True(t, ok)
	rejects := func(v int64) bool {
		failed := false
		for _, val := range a.Int64Validators() {
			resp := &validator.Int64Response{}
			val.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(v)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	for _, v := range []int64{1, 1440, 2147483647} {
		assert.False(t, rejects(v), "timeout accepts %d", v)
	}
	for _, v := range []int64{0, -1, 2147483648} {
		assert.True(t, rejects(v), "timeout rejects %d", v)
	}
}

func TestBusinessHoursFlatten_Computed(t *testing.T) {
	m := businessHoursPlanModel()
	require.NoError(t, flattenBusinessHoursFW(&m, businessHoursAPICheck(t, 1, "office hours")))
	assert.Equal(t, "9", m.ID.ValueString())
	assert.Equal(t, "Contoso endpoint", m.TargetResourceName.ValueString())
	assert.Equal(t, "Task Check", m.CheckTypeName.ValueString())
	assert.Equal(t, "Ada", m.CreatedBy.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", m.CreatedOn.ValueString())
	assert.Equal(t, "Grace", m.ModifiedBy.ValueString())
	assert.Equal(t, "2026-02-03T04:05:06Z", m.ModifiedOn.ValueString())
	assert.Equal(t, "shared-vars", m.LinkedVariableGroup.ValueString())
	assert.Equal(t, int64(7), m.RetryInterval.ValueInt64())
	assert.Equal(t, int64(1440), m.Timeout.ValueInt64())
	assert.Equal(t, "UTC", m.TimeZone.ValueString())
	assert.True(t, m.Monday.ValueBool())
	assert.True(t, m.Tuesday.ValueBool())
	assert.False(t, m.Wednesday.ValueBool())
	assert.True(t, m.Issue.IsNull(), "no issue from the service means a null issue")
}

func TestBusinessHoursFlatten_Issue(t *testing.T) {
	check := businessHoursAPICheck(t, 1, "office hours")
	issueType := pipelineschecksextras.CheckIssueTypeValues.Warning
	check.Issue = &pipelineschecksextras.CheckIssue{Type: &issueType, Message: converter.String("m"), DetailedMessage: converter.String("d")}
	m := businessHoursPlanModel()
	require.NoError(t, flattenBusinessHoursFW(&m, check))
	attrs := m.Issue.Attributes()
	assert.Equal(t, types.StringValue("warning"), attrs["type"])
	assert.Equal(t, types.StringValue("m"), attrs["message"])
	assert.Equal(t, types.StringValue("d"), attrs["detailed_message"])
}

func TestBusinessHoursFlatten_OptionalSettingsAbsent(t *testing.T) {
	check := businessHoursAPICheck(t, 1, "office hours")
	settings := check.Settings.(map[string]interface{})
	delete(settings, "linkedVariableGroup")
	delete(settings, "retryInterval")
	m := businessHoursPlanModel()
	require.NoError(t, flattenBusinessHoursFW(&m, check))
	assert.True(t, m.LinkedVariableGroup.IsNull())
	assert.True(t, m.RetryInterval.IsNull())
}

func TestBusinessHoursExpand_OptionalSettings(t *testing.T) {
	m := businessHoursPlanModel()
	m.ID = types.StringValue("9")
	m.Version = types.Int64Value(3)
	m.Timeout = types.Int64Value(50)
	check := expandBusinessHoursFW(&m)
	settings := check.Settings.(map[string]interface{})
	assert.Equal(t, 7, settings["retryInterval"])
	assert.Equal(t, "shared-vars", settings["linkedVariableGroup"])
	assert.Equal(t, "Monday, Tuesday", settings["inputs"].(map[string]interface{})["businessDays"])
	assert.Equal(t, 9, *check.Id)
	assert.Equal(t, 3, *check.Version)
	assert.Equal(t, 50, *check.Timeout)

	m.RetryInterval, m.LinkedVariableGroup = types.Int64Null(), types.StringNull()
	settings = expandBusinessHoursFW(&m).Settings.(map[string]interface{})
	assert.NotContains(t, settings, "retryInterval")
	assert.NotContains(t, settings, "linkedVariableGroup")
}

// Create builds state from the configuration the write returned. No read is issued (the mock has
// no GetCheckConfiguration expectation, so one would fail the test).
func TestBusinessHoursCreate_StateComesFromTheWriteResponse(t *testing.T) {
	r, m := businessHoursTestResource(t)
	s := businessHoursResourceSchema(t).Schema
	var sent *pipelineschecksextras.CheckConfiguration
	m.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			sent = a.Configuration
			return businessHoursAPICheck(t, 1, "office hours"), nil
		})

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: businessHoursNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: businessHoursRawOf(t, businessHoursPlanModel())}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	assert.Equal(t, "shared-vars", sent.Settings.(map[string]interface{})["linkedVariableGroup"])
	var got businessHoursModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Version.ValueInt64())
	assert.Equal(t, "Ada", got.CreatedBy.ValueString())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
}

// A write response without settings or version is incomplete: the read is repeated until it
// serves the written revision, and a stale answer in between does not become state.
func TestBusinessHoursUpdate_StaleReadIsRetriedUntilTheWriteShows(t *testing.T) {
	businessHoursSettleInterval, businessHoursSettleTimeout = time.Millisecond, time.Second
	t.Cleanup(func() { businessHoursSettleInterval, businessHoursSettleTimeout = 2*time.Second, 30*time.Second })

	r, m := businessHoursTestResource(t)
	s := businessHoursResourceSchema(t).Schema

	m.EXPECT().UpdateCheckConfiguration(gomock.Any(), gomock.Any()).
		Return(&pipelineschecksextras.CheckConfiguration{Id: converter.Int(9)}, nil)
	gomock.InOrder(
		m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(businessHoursAPICheck(t, 1, "old name"), nil),
		m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(businessHoursAPICheck(t, 2, "new name"), nil),
	)

	state := businessHoursPlanModel()
	state.ID, state.Version, state.Timeout = types.StringValue("9"), types.Int64Value(1), types.Int64Value(1440)
	plan := state
	plan.DisplayName = types.StringValue("new name")
	plan.Version = types.Int64Unknown()

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: businessHoursRawOf(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: businessHoursRawOf(t, plan)},
		State: tfsdk.State{Schema: s, Raw: businessHoursRawOf(t, state)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got businessHoursModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new name", got.DisplayName.ValueString())
	assert.Equal(t, int64(2), got.Version.ValueInt64())
}

func TestBusinessHoursAfterWrite_TimesOutWithAClearError(t *testing.T) {
	businessHoursSettleInterval, businessHoursSettleTimeout = time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { businessHoursSettleInterval, businessHoursSettleTimeout = 2*time.Second, 30*time.Second })

	r, m := businessHoursTestResource(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(businessHoursAPICheck(t, 1, "old name"), nil).AnyTimes()
	_, err := businessHoursAfterWrite(context.Background(), r.client, businessHoursTestProjectID, &pipelineschecksextras.CheckConfiguration{Id: converter.Int(9)}, 2)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not reach version 2")
}

func TestBusinessHoursAfterWrite_StopsWhenTheContextIsCancelled(t *testing.T) {
	r, m := businessHoursTestResource(t)
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(businessHoursAPICheck(t, 1, "old name"), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := businessHoursAfterWrite(ctx, r.client, businessHoursTestProjectID, &pipelineschecksextras.CheckConfiguration{Id: converter.Int(9)}, 2)
	assert.ErrorIs(t, err, context.Canceled)
}

func businessHoursStatusError(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func businessHoursDeleteRequest(t *testing.T) resource.DeleteRequest {
	t.Helper()
	s := businessHoursResourceSchema(t).Schema
	state := businessHoursPlanModel()
	state.ID = types.StringValue("9")
	return resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: businessHoursRawOf(t, state)}}
}

func TestBusinessHoursDelete_AlreadyGoneIsNotAnError(t *testing.T) {
	r, m := businessHoursTestResource(t)
	m.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(businessHoursStatusError(http.StatusNotFound))
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), businessHoursDeleteRequest(t), resp)
	assert.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
}

func TestBusinessHoursDelete_OtherErrorsAreReported(t *testing.T) {
	r, m := businessHoursTestResource(t)
	m.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(businessHoursStatusError(http.StatusForbidden))
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), businessHoursDeleteRequest(t), resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestBusinessHoursRead_NotFoundRemovesTheResource(t *testing.T) {
	r, m := businessHoursTestResource(t)
	s := businessHoursResourceSchema(t).Schema
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, businessHoursStatusError(http.StatusNotFound))
	state := businessHoursPlanModel()
	state.ID = types.StringValue("9")
	raw := businessHoursRawOf(t, state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestBusinessHoursRead_OtherErrorIsReported(t *testing.T) {
	r, m := businessHoursTestResource(t)
	s := businessHoursResourceSchema(t).Schema
	m.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, businessHoursStatusError(http.StatusInternalServerError))
	state := businessHoursPlanModel()
	state.ID = types.StringValue("9")
	raw := businessHoursRawOf(t, state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
