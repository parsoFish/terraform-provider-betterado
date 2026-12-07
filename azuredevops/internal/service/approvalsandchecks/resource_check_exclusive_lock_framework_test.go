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
	exclusiveLockTestProject = "11111111-1111-1111-1111-111111111111"
	exclusiveLockTestCheckID = 52
)

func exclusiveLockTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewExclusiveLockResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func exclusiveLockTestValidate(t *testing.T, attr string, value string) bool {
	t.Helper()
	a, ok := exclusiveLockTestSchema(t).Attributes[attr].(schema.StringAttribute)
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

func exclusiveLockTestValidateInt(t *testing.T, attr string, value int64) bool {
	t.Helper()
	a, ok := exclusiveLockTestSchema(t).Attributes[attr].(schema.Int64Attribute)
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

func TestUnitCheckExclusiveLock_StringValidators(t *testing.T) {
	cases := []struct {
		attr     string
		accepted []string
		rejected []string
	}{
		{"project_id", []string{exclusiveLockTestProject, "9C3E8943-130D-4C78-AC63-8AF81DF62DFB"}, []string{"", "Fabrikam", "11111111111111111111111111111111", "not-a-uuid"}},
		{"target_resource_id", []string{"42", "x"}, []string{"", "   ", "\t\n"}},
		{"target_resource_type", []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}, []string{"", "Endpoint", "pool", "agentpool"}},
		{"lock_behavior", []string{"sequential", "runLatest"}, []string{"", "Sequential", "runlatest", "parallel"}},
	}
	for _, tc := range cases {
		for _, v := range tc.accepted {
			assert.True(t, exclusiveLockTestValidate(t, tc.attr, v), "%s must accept %q", tc.attr, v)
		}
		for _, v := range tc.rejected {
			assert.False(t, exclusiveLockTestValidate(t, tc.attr, v), "%s must reject %q", tc.attr, v)
		}
	}
}

func TestUnitCheckExclusiveLock_TimeoutValidator(t *testing.T) {
	for _, v := range []int64{1, 1440, 43200} {
		assert.True(t, exclusiveLockTestValidateInt(t, "timeout", v), "timeout accepts %d", v)
	}
	for _, v := range []int64{-1, 0, 43201} {
		assert.False(t, exclusiveLockTestValidateInt(t, "timeout", v), "timeout rejects %d", v)
	}
}

func exclusiveLockTestModel() exclusiveLockModel {
	return exclusiveLockModel{
		ID:                 types.StringUnknown(),
		ProjectID:          types.StringValue(exclusiveLockTestProject),
		TargetResourceID:   types.StringValue("7"),
		TargetResourceType: types.StringValue("endpoint"),
		Timeout:            types.Int64Unknown(),
		LockBehavior:       types.StringValue("sequential"),
		Version:            types.Int64Unknown(),
		TargetResourceName: types.StringUnknown(),
		CheckTypeName:      types.StringUnknown(),
		CreatedBy:          types.StringUnknown(),
		CreatedOn:          types.StringUnknown(),
		ModifiedBy:         types.StringUnknown(),
		ModifiedOn:         types.StringUnknown(),
		Issue:              types.ObjectUnknown(exclusiveLockIssueAttrTypes),
	}
}

// exclusiveLockTestAPI is the check configuration the service returns for a write.
func exclusiveLockTestAPI(version int, behavior string) *pipelineschecksextras.CheckConfiguration {
	id := exclusiveLockTestCheckID
	timeout := 43200
	typeID := uuid.MustParse("2ef31ad6-baa0-403a-8b45-2cbc9b4e5563")
	resID, resType, resName := "7", "endpoint", "Contoso endpoint"
	typeName := "ExclusiveLock"
	by := "Ada Lovelace"
	modBy := "Grace Hopper"
	var settings interface{} = map[string]interface{}{}
	if behavior != "" {
		settings = map[string]interface{}{"lockBehavior": behavior}
	}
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
		Settings:   settings,
	}
}

type exclusiveLockTestHarness struct {
	r      *ExclusiveLockResource
	mock   *azdosdkmocks.MockPipelineschecksextrasClient
	schema schema.Schema
}

func newExclusiveLockTestHarness(t *testing.T) exclusiveLockTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return exclusiveLockTestHarness{
		r:      &ExclusiveLockResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: mock, Ctx: context.Background()}},
		mock:   mock,
		schema: exclusiveLockTestSchema(t),
	}
}

func (h exclusiveLockTestHarness) state(t *testing.T, m exclusiveLockModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func exclusiveLockTestNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func TestUnitCheckExclusiveLock_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	var sentSettings interface{}
	h.mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			sentSettings = a.Configuration.Settings
			return exclusiveLockTestAPI(1, "runLatest"), nil
		},
	)
	// A read straight after the write can answer 404 or the previous revision: Create must not issue one.
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Times(0)

	planModel := exclusiveLockTestModel()
	planModel.LockBehavior = types.StringValue("runLatest")
	plan := h.state(t, planModel)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, map[string]interface{}{"lockBehavior": "runLatest"}, sentSettings, "the chosen behaviour is written")
	var got exclusiveLockModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "52", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Version.ValueInt64())
	assert.EqualValues(t, 43200, got.Timeout.ValueInt64(), "an unset timeout takes the value the service reports")
	assert.Equal(t, "runLatest", got.LockBehavior.ValueString())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, "ExclusiveLock", got.CheckTypeName.ValueString())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedOn.ValueString())
	assert.Equal(t, "Grace Hopper", got.ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:00:00Z", got.ModifiedOn.ValueString(), "timestamps are rendered in UTC")
	assert.True(t, got.Issue.IsNull(), "a check the service reports no issue for has a null issue")
}

func TestUnitCheckExclusiveLock_Create_DefaultBehaviorIsSequential(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	var sentSettings interface{}
	h.mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			sentSettings = a.Configuration.Settings
			return exclusiveLockTestAPI(1, ""), nil
		},
	)
	plan := h.state(t, exclusiveLockTestModel())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, map[string]interface{}{"lockBehavior": "sequential"}, sentSettings)
	var got exclusiveLockModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "sequential", got.LockBehavior.ValueString(), "a response with no stored behaviour reads as the service default")
}

func TestUnitCheckExclusiveLock_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	prior := exclusiveLockTestModel()
	prior.ID, prior.Version = types.StringValue("52"), types.Int64Value(1)
	prior.Timeout, prior.LockBehavior = types.Int64Value(43200), types.StringValue("sequential")
	var sentVersion *int
	var sentSettings interface{}
	h.mock.EXPECT().UpdateCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			sentVersion = a.Configuration.Version
			sentSettings = a.Configuration.Settings
			return exclusiveLockTestAPI(2, "runLatest"), nil
		},
	)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Times(0)

	planModel := prior
	planModel.LockBehavior = types.StringValue("runLatest")
	planModel.Version = types.Int64Unknown()
	plan := h.state(t, planModel)
	state := h.state(t, prior)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}, State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sentVersion)
	assert.Equal(t, 1, *sentVersion, "the write carries the version read from state")
	assert.Equal(t, map[string]interface{}{"lockBehavior": "runLatest"}, sentSettings)
	var got exclusiveLockModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Version.ValueInt64())
	assert.Equal(t, "runLatest", got.LockBehavior.ValueString(), "the planned behaviour stays, whatever a read would say")
	assert.Equal(t, "Grace Hopper", got.ModifiedBy.ValueString())
}

func TestUnitCheckExclusiveLock_Create_WithoutIDInResponseFails(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	h.mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).Return(&pipelineschecksextras.CheckConfiguration{}, nil)
	plan := h.state(t, exclusiveLockTestModel())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckExclusiveLock_Read_UnstoredBehaviorReadsAsSequential(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(exclusiveLockTestAPI(1, ""), nil)
	m := exclusiveLockTestModel()
	m.ID, m.LockBehavior = types.StringValue("52"), types.StringNull()
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got exclusiveLockModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "sequential", got.LockBehavior.ValueString(), "an imported check written before lock_behavior existed gets a known value")
}

func exclusiveLockTestDelete(h exclusiveLockTestHarness, t *testing.T) *resource.DeleteResponse {
	t.Helper()
	m := exclusiveLockTestModel()
	m.ID = types.StringValue("52")
	resp := &resource.DeleteResponse{}
	h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, m)}, resp)
	return resp
}

func TestUnitCheckExclusiveLock_Delete_ToleratesAnAlreadyDeletedCheck(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	h.mock.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(exclusiveLockTestNotFound())
	resp := exclusiveLockTestDelete(h, t)
	assert.False(t, resp.Diagnostics.HasError(), "a 404 on delete means it is already gone: %v", resp.Diagnostics)
}

func TestUnitCheckExclusiveLock_Delete_SurfacesOtherErrors(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	h.mock.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
	resp := exclusiveLockTestDelete(h, t)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckExclusiveLock_Read_PopulatesComputedFields(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	api := exclusiveLockTestAPI(3, "runLatest")
	warn := pipelineschecksextras.CheckIssueTypeValues.Warning
	msg, detail := "The environment was deleted", "The environment Contoso was deleted"
	api.Issue = &pipelineschecksextras.CheckIssue{Type: &warn, Message: &msg, DetailedMessage: &detail}
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(api, nil)

	m := exclusiveLockTestModel()
	m.ID = types.StringValue("52")
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got exclusiveLockModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "runLatest", got.LockBehavior.ValueString())
	assert.Equal(t, "Contoso endpoint", got.TargetResourceName.ValueString())
	assert.Equal(t, "ExclusiveLock", got.CheckTypeName.ValueString())
	assert.EqualValues(t, 3, got.Version.ValueInt64())
	issue := got.Issue.Attributes()
	assert.Equal(t, types.StringValue("warning"), issue["type"])
	assert.Equal(t, types.StringValue(msg), issue["message"])
	assert.Equal(t, types.StringValue(detail), issue["detailed_message"])
}

func TestUnitCheckExclusiveLock_Read_NotFoundRemovesTheResource(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, exclusiveLockTestNotFound())
	m := exclusiveLockTestModel()
	m.ID = types.StringValue("52")
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestUnitCheckExclusiveLock_Read_OtherErrorIsReturned(t *testing.T) {
	h := newExclusiveLockTestHarness(t)
	h.mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	m := exclusiveLockTestModel()
	m.ID = types.StringValue("52")
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a failed read must not drop the resource")
}
