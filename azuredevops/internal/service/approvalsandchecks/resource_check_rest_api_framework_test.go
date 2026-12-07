//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	restAPITestProject = "11111111-1111-1111-1111-111111111111"
	restAPITestCheckID = 41
)

func restAPITestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewRestAPIResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

// restAPITestValidate runs every validator of one attribute against a string value.
func restAPITestValidate(t *testing.T, attr string, value string) bool {
	t.Helper()
	a, ok := restAPITestSchema(t).Attributes[attr].(schema.StringAttribute)
	require.True(t, ok, "%s must be a string attribute", attr)
	require.NotEmpty(t, a.Validators, "%s must carry validators", attr)
	valid := true
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			valid = false
		}
	}
	return valid
}

func restAPITestValidateInt(t *testing.T, attr string, value int64) bool {
	t.Helper()
	a, ok := restAPITestSchema(t).Attributes[attr].(schema.Int64Attribute)
	require.True(t, ok, "%s must be an int64 attribute", attr)
	require.NotEmpty(t, a.Validators, "%s must carry validators", attr)
	valid := true
	for _, v := range a.Validators {
		resp := &validator.Int64Response{}
		v.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, resp)
		if resp.Diagnostics.HasError() {
			valid = false
		}
	}
	return valid
}

func TestUnitCheckRestAPI_StringValidators(t *testing.T) {
	cases := []struct {
		attr     string
		accepted []string
		rejected []string
	}{
		{"project_id", []string{restAPITestProject, "9C3E8943-130D-4C78-AC63-8AF81DF62DFB"}, []string{"", "Fabrikam", "11111111111111111111111111111111", "not-a-uuid"}},
		{"target_resource_id", []string{"42", "x"}, []string{"", "   ", "\t\n"}},
		{"target_resource_type", []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}, []string{"", "Endpoint", "pool", "agentpool"}},
		{"display_name", []string{"Contoso gate", " "}, []string{""}},
		{"connected_service_name_selector", []string{"connectedServiceName", "connectedServiceNameARM"}, []string{"", "connectedservicename", "other"}},
		{"connected_service_name", []string{"AdventureWorks"}, []string{""}},
		{"method", []string{"OPTIONS", "GET", "HEAD", "POST", "PUT", "DELETE", "TRACE", "PATCH"}, []string{"", "get", "CONNECT", "FETCH"}},
		{"completion_event", []string{"Callback", "ApiResponse"}, []string{"", "callback", "Poll"}},
	}
	for _, tc := range cases {
		for _, v := range tc.accepted {
			assert.True(t, restAPITestValidate(t, tc.attr, v), "%s must accept %q", tc.attr, v)
		}
		for _, v := range tc.rejected {
			assert.False(t, restAPITestValidate(t, tc.attr, v), "%s must reject %q", tc.attr, v)
		}
	}
}

func TestUnitCheckRestAPI_IntValidators(t *testing.T) {
	for _, v := range []int64{0, 1, 4000} {
		assert.True(t, restAPITestValidateInt(t, "retry_interval", v), "retry_interval accepts %d", v)
	}
	assert.False(t, restAPITestValidateInt(t, "retry_interval", -1))
	for _, v := range []int64{1, 1440, 43200} {
		assert.True(t, restAPITestValidateInt(t, "timeout", v), "timeout accepts %d", v)
	}
	for _, v := range []int64{-1, 0, 43201} {
		assert.False(t, restAPITestValidateInt(t, "timeout", v), "timeout rejects %d", v)
	}
}

func restAPITestModel() restAPIModel {
	return restAPIModel{
		ID:                           types.StringUnknown(),
		ProjectID:                    types.StringValue(restAPITestProject),
		TargetResourceID:             types.StringValue("7"),
		TargetResourceType:           types.StringValue("endpoint"),
		DisplayName:                  types.StringValue("Contoso gate"),
		ConnectedServiceNameSelector: types.StringValue("connectedServiceName"),
		ConnectedServiceName:         types.StringValue("AdventureWorks"),
		Method:                       types.StringValue("POST"),
		Body:                         types.StringValue(""),
		Headers:                      types.StringValue(""),
		RetryInterval:                types.Int64Value(0),
		SuccessCriteria:              types.StringValue(""),
		URLSuffix:                    types.StringValue(""),
		VariableGroupName:            types.StringValue(""),
		CompletionEvent:              types.StringValue("Callback"),
		Timeout:                      types.Int64Value(1440),
		Version:                      types.Int64Unknown(),
		TargetResourceName:           types.StringUnknown(),
		CheckTypeName:                types.StringUnknown(),
		CreatedBy:                    types.StringUnknown(),
		CreatedOn:                    types.StringUnknown(),
		ModifiedBy:                   types.StringUnknown(),
		ModifiedOn:                   types.StringUnknown(),
		Issue:                        types.ObjectUnknown(restAPICheckIssueAttrTypes),
	}
}

// restAPITestAPI is the check configuration the service returns for a write.
func restAPITestAPI(version int, name string) *pipelineschecksextras.CheckConfiguration {
	id := restAPITestCheckID
	timeout := 1440
	typeID := uuid.MustParse("fe1de3ee-a436-41b4-bb20-f6eb4cb879a7")
	resID, resType, resName := "7", "endpoint", "Contoso endpoint"
	typeName := "Task Check"
	by := "Ada Lovelace"
	modBy := "Grace Hopper"
	return &pipelineschecksextras.CheckConfiguration{
		Id:         &id,
		Version:    &version,
		Timeout:    &timeout,
		Resource:   &pipelineschecksextras.Resource{Id: &resID, Type: &resType, Name: &resName},
		Type:       &pipelineschecksextras.CheckType{Id: &typeID, Name: &typeName},
		CreatedBy:  &webapi.IdentityRef{DisplayName: &by},
		CreatedOn:  &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		ModifiedBy: &webapi.IdentityRef{DisplayName: &modBy},
		ModifiedOn: &azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("x", 3600))},
		Settings: map[string]interface{}{
			"definitionRef": map[string]interface{}{"id": restAPIInvokeDefinitionID},
			"displayName":   name,
			"inputs": map[string]interface{}{
				"connectedServiceNameSelector": "connectedServiceName",
				"connectedServiceName":         "AdventureWorks",
				"method":                       "POST",
				"waitForCompletion":            "true",
			},
		},
	}
}

type restAPITestHarness struct {
	r      *RestAPIResource
	mock   *azdosdkmocks.MockPipelineschecksextrasClient
	schema schema.Schema
}

func newRestAPITestHarness(t *testing.T) restAPITestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return restAPITestHarness{
		r:      &RestAPIResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: mock, Ctx: context.Background()}},
		mock:   mock,
		schema: restAPITestSchema(t),
	}
}

func (h restAPITestHarness) state(t *testing.T, m restAPIModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func restAPITestNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func TestUnitCheckRestAPI_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newRestAPITestHarness(t)
	h.mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).Return(restAPITestAPI(1, "Contoso gate"), nil)
	// A read straight after the write can answer 404 or the previous revision: Create must not issue one.
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, restAPITestModel())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got restAPIModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Version.ValueInt64())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, "Task Check", got.CheckTypeName.ValueString())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedOn.ValueString())
	assert.Equal(t, "Grace Hopper", got.ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:00:00Z", got.ModifiedOn.ValueString(), "timestamps are rendered in UTC")
	assert.True(t, got.Issue.IsNull(), "a check the service reports no issue for has a null issue")
	assert.Equal(t, "Contoso gate", got.DisplayName.ValueString())
}

func TestUnitCheckRestAPI_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newRestAPITestHarness(t)
	prior := restAPITestModel()
	prior.ID, prior.Version = types.StringValue("41"), types.Int64Value(1)
	var sentVersion *int
	h.mock.EXPECT().UpdateCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			sentVersion = a.Configuration.Version
			return restAPITestAPI(2, "Contoso gate renamed"), nil
		},
	)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Times(0)

	planModel := restAPITestModel()
	planModel.DisplayName = types.StringValue("Contoso gate renamed")
	plan := h.state(t, planModel)
	state := h.state(t, prior)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}, State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sentVersion)
	assert.Equal(t, 1, *sentVersion, "the write carries the version read from state")
	var got restAPIModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Version.ValueInt64())
	assert.Equal(t, "Contoso gate renamed", got.DisplayName.ValueString(), "the planned name stays, whatever a read would say")
	assert.Equal(t, "Grace Hopper", got.ModifiedBy.ValueString())
}

func TestUnitCheckRestAPI_Create_WithoutIDInResponseFails(t *testing.T) {
	h := newRestAPITestHarness(t)
	h.mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).Return(&pipelineschecksextras.CheckConfiguration{}, nil)

	plan := h.state(t, restAPITestModel())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func restAPITestDelete(h restAPITestHarness, t *testing.T) *resource.DeleteResponse {
	t.Helper()
	m := restAPITestModel()
	m.ID = types.StringValue("41")
	resp := &resource.DeleteResponse{}
	h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, m)}, resp)
	return resp
}

func TestUnitCheckRestAPI_Delete_ToleratesAnAlreadyDeletedCheck(t *testing.T) {
	h := newRestAPITestHarness(t)
	h.mock.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(restAPITestNotFound())
	resp := restAPITestDelete(h, t)
	assert.False(t, resp.Diagnostics.HasError(), "a 404 on delete means it is already gone: %v", resp.Diagnostics)
}

func TestUnitCheckRestAPI_Delete_SurfacesOtherErrors(t *testing.T) {
	h := newRestAPITestHarness(t)
	h.mock.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
	resp := restAPITestDelete(h, t)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckRestAPI_Read_PopulatesComputedFields(t *testing.T) {
	h := newRestAPITestHarness(t)
	api := restAPITestAPI(3, "Contoso gate")
	warn := pipelineschecksextras.CheckIssueTypeValues.Warning
	msg, detail := "Service connection is missing", "The connection AdventureWorks was deleted"
	api.Issue = &pipelineschecksextras.CheckIssue{Type: &warn, Message: &msg, DetailedMessage: &detail}
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(api, nil)

	m := restAPITestModel()
	m.ID = types.StringValue("41")
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got restAPIModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, "Task Check", got.CheckTypeName.ValueString())
	assert.EqualValues(t, 3, got.Version.ValueInt64())
	issue := got.Issue.Attributes()
	assert.Equal(t, types.StringValue("warning"), issue["type"])
	assert.Equal(t, types.StringValue(msg), issue["message"])
	assert.Equal(t, types.StringValue(detail), issue["detailed_message"])
}

func TestUnitCheckRestAPI_Read_NotFoundRemovesTheResource(t *testing.T) {
	h := newRestAPITestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, restAPITestNotFound())
	m := restAPITestModel()
	m.ID = types.StringValue("41")
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestUnitCheckRestAPI_Read_OtherErrorIsReturned(t *testing.T) {
	h := newRestAPITestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	m := restAPITestModel()
	m.ID = types.StringValue("41")
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a failed read must not drop the resource")
}

func restAPITestValidateConfig(t *testing.T, completionEvent types.String, criteria types.String) bool {
	t.Helper()
	h := newRestAPITestHarness(t)
	m := restAPITestModel()
	m.CompletionEvent = completionEvent
	m.SuccessCriteria = criteria
	st := h.state(t, m)
	resp := &resource.ValidateConfigResponse{}
	h.r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: h.schema, Raw: st.Raw}}, resp)
	return resp.Diagnostics.HasError()
}

func TestUnitCheckRestAPI_ValidateConfig_SuccessCriteriaNeedsApiResponse(t *testing.T) {
	// the rejected pairs: the service drops the criteria, so the apply would read back empty
	assert.True(t, restAPITestValidateConfig(t, types.StringValue("Callback"), types.StringValue("eq(root['status'], '200')")))
	assert.True(t, restAPITestValidateConfig(t, types.StringNull(), types.StringValue("eq(root['status'], '200')")), "unset completion_event defaults to Callback")
	// the accepted pairs
	assert.False(t, restAPITestValidateConfig(t, types.StringValue("ApiResponse"), types.StringValue("eq(root['status'], '200')")))
	assert.False(t, restAPITestValidateConfig(t, types.StringValue("Callback"), types.StringValue("")))
	assert.False(t, restAPITestValidateConfig(t, types.StringValue("Callback"), types.StringNull()))
	assert.False(t, restAPITestValidateConfig(t, types.StringUnknown(), types.StringValue("x")), "an unknown event cannot be judged at plan time")
	assert.False(t, restAPITestValidateConfig(t, types.StringValue("Callback"), types.StringUnknown()))
}

func TestUnitCheckRestAPI_Expand_RejectsSuccessCriteriaWithCallback(t *testing.T) {
	m := restAPITestModel()
	m.ID = types.StringNull()
	m.Version = types.Int64Value(0)
	m.SuccessCriteria = types.StringValue("eq(root['status'], '200')")
	check, diags := expandRestAPIFW(&m)
	assert.Nil(t, check)
	assert.True(t, diags.HasError())

	m.CompletionEvent = types.StringValue("ApiResponse")
	check, diags = expandRestAPIFW(&m)
	require.False(t, diags.HasError())
	settings, ok := check.Settings.(map[string]interface{})
	require.True(t, ok)
	inputs, ok := settings["inputs"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "eq(root['status'], '200')", inputs["successCriteria"])
}
