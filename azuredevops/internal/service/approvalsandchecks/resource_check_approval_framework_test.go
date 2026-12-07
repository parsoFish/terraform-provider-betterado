//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	approvalTestProject  = "6ddb680c-093d-4953-9561-2266eb7af800"
	approvalTestApprover = "94386172-08ea-4dbc-94fc-e6101fa4637f"
	approvalTestBlocked  = "11111111-2222-3333-4444-555555555555"
)

// approvalFakeClient is a pipelineschecksextras.Client whose calls are scripted by the test.
type approvalFakeClient struct {
	pipelineschecksextras.Client
	add     func(pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error)
	update  func(pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error)
	get     func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error)
	onRes   func(pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error)
	getCall int
}

func (f *approvalFakeClient) AddCheckConfiguration(_ context.Context, a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
	return f.add(a)
}

func (f *approvalFakeClient) UpdateCheckConfiguration(_ context.Context, a pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
	return f.update(a)
}

func (f *approvalFakeClient) GetCheckConfiguration(_ context.Context, a pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
	f.getCall++
	return f.get(a)
}

func (f *approvalFakeClient) GetCheckConfigurationsOnResource(_ context.Context, a pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
	return f.onRes(a)
}

func approvalTestAggregated(f *approvalFakeClient) *client.AggregatedClient {
	return &client.AggregatedClient{PipelinesChecksClientExtras: f, Ctx: context.Background()}
}

func approvalNotFoundErr() error {
	status := 404
	return azuredevops.WrappedError{StatusCode: &status}
}

// approvalTestCheck builds the check configuration the service answers with.
func approvalTestCheck(version int, order string, blocked ...string) *pipelineschecksextras.CheckConfiguration {
	approvers := []interface{}{map[string]interface{}{"id": approvalTestApprover, "displayName": nil}}
	blockedRefs := []interface{}{}
	for _, id := range blocked {
		blockedRefs = append(blockedRefs, map[string]interface{}{"id": id})
	}
	settings := map[string]interface{}{
		"approvers":                 approvers,
		"blockedApprovers":          blockedRefs,
		"instructions":              "look twice",
		"minRequiredApprovers":      0,
		"requesterCannotBeApprover": true,
	}
	if order != "" {
		settings["executionOrder"] = order
	}
	created := time.Date(2026, 12, 4, 13, 2, 31, 320942600, time.UTC)
	modified := created.Add(time.Duration(version) * time.Minute)
	name := "Approver One"
	id := 220
	timeout := 43200
	return &pipelineschecksextras.CheckConfiguration{
		Id: &id,
		Resource: &pipelineschecksextras.Resource{
			Id: converter.String("env-1"), Type: converter.String("environment"), Name: converter.String("staging"),
		},
		Type:       approvalAndCheckType.Approval,
		CreatedBy:  &webapi.IdentityRef{DisplayName: &name},
		CreatedOn:  &azuredevops.Time{Time: created},
		ModifiedBy: &webapi.IdentityRef{DisplayName: &name},
		ModifiedOn: &azuredevops.Time{Time: modified},
		Settings:   settings,
		Timeout:    &timeout,
		Version:    &version,
	}
}

func approvalTestStringList(values ...string) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

func approvalTestPlanModel() approvalModel {
	return approvalModel{
		ID:                       types.StringUnknown(),
		ProjectID:                types.StringValue(approvalTestProject),
		TargetResourceID:         types.StringValue("env-1"),
		TargetResourceType:       types.StringValue("environment"),
		Approvers:                approvalTestStringList(approvalTestApprover),
		BlockedApprovers:         approvalTestStringList(approvalTestBlocked),
		ExecutionOrder:           types.StringValue("inSequence"),
		Instructions:             types.StringValue("look twice"),
		RequesterCanApprove:      types.BoolValue(false),
		MinimumRequiredApprovers: types.Int64Value(0),
		Timeout:                  types.Int64Unknown(),
		Version:                  types.Int64Unknown(),
		TargetResourceName:       types.StringUnknown(),
		CheckTypeName:            types.StringUnknown(),
		CreatedBy:                types.StringUnknown(),
		CreatedOn:                types.StringUnknown(),
		ModifiedBy:               types.StringUnknown(),
		ModifiedOn:               types.StringUnknown(),
		Issue:                    types.ObjectUnknown(approvalIssueAttrTypes),
	}
}

func approvalTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&ApprovalResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func approvalTestPlan(t *testing.T, model approvalModel) tfsdk.Plan {
	t.Helper()
	sch := approvalTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func approvalTestState(t *testing.T, model approvalModel) tfsdk.State {
	t.Helper()
	sch := approvalTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func approvalTestSettle(t *testing.T) {
	t.Helper()
	previous := approvalConverge
	approvalConverge = approvalConvergeConfig{timeout: time.Second, interval: time.Millisecond}
	t.Cleanup(func() { approvalConverge = previous })
}

func TestApprovalSchema_ValidatorParity(t *testing.T) {
	t.Parallel()
	attrs := approvalTestSchema(t).Schema.Attributes
	validateString := func(name, value string) bool {
		var all []validator.String
		for _, v := range attrs[name].(interface{ StringValidators() []validator.String }).StringValidators() {
			all = append(all, v)
		}
		for _, v := range all {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	for _, name := range []string{"project_id"} {
		assert.True(t, validateString(name, approvalTestProject), name)
		assert.False(t, validateString(name, "not-a-uuid"), name)
		assert.False(t, validateString(name, ""), name)
	}
	assert.True(t, validateString("target_resource_id", "env-1"))
	assert.False(t, validateString("target_resource_id", "   "))
	assert.False(t, validateString("target_resource_id", ""))
	for _, ok := range approvalTargetResourceTypes {
		assert.True(t, validateString("target_resource_type", ok), ok)
	}
	assert.ElementsMatch(t, []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}, approvalTargetResourceTypes)
	assert.False(t, validateString("target_resource_type", "pipeline"))
	assert.False(t, validateString("target_resource_type", ""))
	assert.True(t, validateString("execution_order", "anyOrder"))
	assert.True(t, validateString("execution_order", "inSequence"))
	assert.False(t, validateString("execution_order", "random"))
}

func TestApprovalSchema_TimeoutRange(t *testing.T) {
	t.Parallel()
	timeoutAttr := approvalTestSchema(t).Schema.Attributes["timeout"].(interface {
		Int64Validators() []validator.Int64
	})
	check := func(v int64) bool {
		for _, val := range timeoutAttr.Int64Validators() {
			resp := &validator.Int64Response{}
			val.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(v)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, check(1))
	assert.True(t, check(43200))
	assert.False(t, check(0))
	assert.False(t, check(-5))
	assert.False(t, check(43201))
}

func TestApprovalSchema_ApproverListsRequireUUIDs(t *testing.T) {
	t.Parallel()
	attrs := approvalTestSchema(t).Schema.Attributes
	for _, name := range []string{"approvers", "blocked_approvers"} {
		validators := attrs[name].(interface{ ListValidators() []validator.List }).ListValidators()
		run := func(values ...string) bool {
			for _, v := range validators {
				resp := &validator.ListResponse{}
				v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: approvalTestStringList(values...)}, resp)
				if resp.Diagnostics.HasError() {
					return false
				}
			}
			return true
		}
		assert.True(t, run(approvalTestApprover), name)
		assert.False(t, run("someone"), name)
	}
}

func TestExpandApprovalFW_SendsTheNewSettings(t *testing.T) {
	t.Parallel()
	model := approvalTestPlanModel()
	model.Timeout = types.Int64Value(60)
	check, diags := expandApprovalFW(context.Background(), &model)
	require.False(t, diags.HasError(), "%v", diags)
	settings := check.Settings.(map[string]interface{})
	assert.Equal(t, "inSequence", settings["executionOrder"])
	assert.Equal(t, []interface{}{map[string]interface{}{"id": approvalTestBlocked}}, settings["blockedApprovers"])
	assert.Equal(t, []interface{}{map[string]interface{}{"id": approvalTestApprover}}, settings["approvers"])
	assert.Equal(t, 60, *check.Timeout)

	model.ExecutionOrder = types.StringNull()
	model.BlockedApprovers = types.ListNull(types.StringType)
	check, diags = expandApprovalFW(context.Background(), &model)
	require.False(t, diags.HasError(), "%v", diags)
	settings = check.Settings.(map[string]interface{})
	assert.Equal(t, "anyOrder", settings["executionOrder"], "no order set: the service default")
	assert.Equal(t, []interface{}{}, settings["blockedApprovers"], "no blocked approvers: an empty list, not null")
}

func TestFlattenApprovalFW_ReadsTheEnvelope(t *testing.T) {
	t.Parallel()
	model := approvalTestPlanModel()
	diags := flattenApprovalFW(context.Background(), &model, approvalTestCheck(3, "inSequence", approvalTestBlocked))
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "staging", model.TargetResourceName.ValueString())
	assert.Equal(t, "Approval", model.CheckTypeName.ValueString())
	assert.Equal(t, "Approver One", model.CreatedBy.ValueString())
	assert.Equal(t, "Approver One", model.ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-04T13:02:31.3209426Z", model.CreatedOn.ValueString())
	assert.Equal(t, "2026-12-04T13:05:31.3209426Z", model.ModifiedOn.ValueString())
	assert.Equal(t, "inSequence", model.ExecutionOrder.ValueString())
	assert.Equal(t, approvalTestStringList(approvalTestBlocked), model.BlockedApprovers)
	assert.Equal(t, approvalTestStringList(approvalTestApprover), model.Approvers)
	assert.True(t, model.Issue.IsNull(), "no issue reported: a null object")
	assert.EqualValues(t, 3, model.Version.ValueInt64())
}

func TestFlattenApprovalFW_ServiceDefaults(t *testing.T) {
	t.Parallel()
	model := approvalTestPlanModel()
	check := approvalTestCheck(1, "")
	check.Resource.Name = nil
	diags := flattenApprovalFW(context.Background(), &model, check)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "anyOrder", model.ExecutionOrder.ValueString(), "the service omits executionOrder while it is the default")
	assert.Equal(t, "", model.TargetResourceName.ValueString())
	assert.Equal(t, approvalTestStringList(), model.BlockedApprovers)
	assert.False(t, model.BlockedApprovers.IsNull())
}

// TestFlattenApprovalFW_AbsentSettingsReadAsZeroValues covers an import: the service
// leaves requesterCannotBeApprover out while it is false, and there is no prior state.
func TestFlattenApprovalFW_AbsentSettingsReadAsZeroValues(t *testing.T) {
	t.Parallel()
	check := approvalTestCheck(1, "")
	settings := check.Settings.(map[string]interface{})
	delete(settings, "requesterCannotBeApprover")
	delete(settings, "instructions")
	delete(settings, "minRequiredApprovers")
	model := approvalModel{}
	diags := flattenApprovalFW(context.Background(), &model, check)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, model.RequesterCanApprove.ValueBool(), "requesterCannotBeApprover absent means false")
	assert.False(t, model.RequesterCanApprove.IsNull())
	assert.Equal(t, types.StringValue(""), model.Instructions)
	assert.Equal(t, types.Int64Value(0), model.MinimumRequiredApprovers)
}

func TestFlattenApprovalFW_Issue(t *testing.T) {
	t.Parallel()
	model := approvalTestPlanModel()
	check := approvalTestCheck(1, "")
	issueType := pipelineschecksextras.CheckIssueType("warning")
	check.Issue = &pipelineschecksextras.CheckIssue{
		Type: &issueType, Message: converter.String("msg"), DetailedMessage: converter.String("more"),
	}
	diags := flattenApprovalFW(context.Background(), &model, check)
	require.False(t, diags.HasError(), "%v", diags)
	require.False(t, model.Issue.IsNull())
	attrs := model.Issue.Attributes()
	assert.Equal(t, types.StringValue("warning"), attrs["type"])
	assert.Equal(t, types.StringValue("msg"), attrs["message"])
	assert.Equal(t, types.StringValue("more"), attrs["detailed_message"])
}

// TestApprovalResource_CreateBuildsStateFromTheWriteResponse covers the service
// answering reads with a stale (not yet existing) object straight after the write.
func TestApprovalResource_CreateBuildsStateFromTheWriteResponse(t *testing.T) {
	fake := &approvalFakeClient{
		add: func(a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			settings := a.Configuration.Settings.(map[string]interface{})
			assert.Equal(t, "inSequence", settings["executionOrder"])
			return approvalTestCheck(1, "inSequence", approvalTestBlocked), nil
		},
		get: func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			return nil, approvalNotFoundErr()
		},
	}
	r := &ApprovalResource{client: approvalTestAggregated(fake)}
	plan := approvalTestPlan(t, approvalTestPlanModel())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Zero(t, fake.getCall, "state comes from the write's response, not from a read")
	var got approvalModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "220", got.ID.ValueString())
	assert.Equal(t, "inSequence", got.ExecutionOrder.ValueString())
	assert.Equal(t, "staging", got.TargetResourceName.ValueString())
}

// TestApprovalResource_UpdateWaitsOutStaleReads covers a write whose response does
// not carry the object: the read answers with the old version until it catches up.
func TestApprovalResource_UpdateWaitsOutStaleReads(t *testing.T) {
	approvalTestSettle(t)
	fake := &approvalFakeClient{
		update: func(a pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			id := 220
			return &pipelineschecksextras.CheckConfiguration{Id: &id}, nil
		},
	}
	fake.get = func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
		if fake.getCall <= 2 {
			return approvalTestCheck(1, ""), nil // still the old version
		}
		return approvalTestCheck(2, "inSequence", approvalTestBlocked), nil
	}
	r := &ApprovalResource{client: approvalTestAggregated(fake)}

	prior := approvalTestPlanModel()
	prior.ID = types.StringValue("220")
	prior.Version = types.Int64Value(1)
	prior.ExecutionOrder = types.StringValue("anyOrder")
	prior.BlockedApprovers = approvalTestStringList()
	prior.Timeout = types.Int64Value(43200)
	plan := approvalTestPlanModel()
	plan.ID = types.StringValue("220")

	state := approvalTestState(t, prior)
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: approvalTestPlan(t, plan), State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.GreaterOrEqual(t, fake.getCall, 3, "the read was polled past the stale answers")
	var got approvalModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Version.ValueInt64())
	assert.Equal(t, "inSequence", got.ExecutionOrder.ValueString())
	assert.Equal(t, approvalTestStringList(approvalTestBlocked), got.BlockedApprovers)
}

func TestApprovalResource_UpdateTimesOutOnAReadThatNeverCatchesUp(t *testing.T) {
	previous := approvalConverge
	approvalConverge = approvalConvergeConfig{timeout: 30 * time.Millisecond, interval: time.Millisecond}
	t.Cleanup(func() { approvalConverge = previous })
	fake := &approvalFakeClient{
		update: func(pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			id := 220
			return &pipelineschecksextras.CheckConfiguration{Id: &id}, nil
		},
		get: func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			return approvalTestCheck(1, ""), nil
		},
	}
	r := &ApprovalResource{client: approvalTestAggregated(fake)}
	prior := approvalTestPlanModel()
	prior.ID = types.StringValue("220")
	prior.Version = types.Int64Value(1)
	plan := approvalTestPlanModel()
	plan.ID = types.StringValue("220")
	state := approvalTestState(t, prior)
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: approvalTestPlan(t, plan), State: state}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not reflect the write")
}

func TestApprovalResource_SettleStopsOnContextCancel(t *testing.T) {
	approvalTestSettle(t)
	fake := &approvalFakeClient{get: func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
		return nil, approvalNotFoundErr()
	}}
	r := &ApprovalResource{client: approvalTestAggregated(fake)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	id := 220
	_, err := r.settleAfterWrite(ctx, approvalTestProject, &pipelineschecksextras.CheckConfiguration{Id: &id}, nil)
	require.ErrorIs(t, err, context.Canceled)
}

func TestApprovalResource_ReadRemovesADeletedCheck(t *testing.T) {
	t.Parallel()
	fake := &approvalFakeClient{get: func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
		return nil, approvalNotFoundErr()
	}}
	r := &ApprovalResource{client: approvalTestAggregated(fake)}
	prior := approvalTestPlanModel()
	prior.ID = types.StringValue("220")
	state := approvalTestState(t, prior)
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestApprovalResource_ReadKeepsTheResourceOnOtherErrors(t *testing.T) {
	t.Parallel()
	fake := &approvalFakeClient{get: func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
		return nil, errors.New("boom")
	}}
	r := &ApprovalResource{client: approvalTestAggregated(fake)}
	prior := approvalTestPlanModel()
	prior.ID = types.StringValue("220")
	state := approvalTestState(t, prior)
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

// ---- data source -----------------------------------------------------------

func approvalTestDataConfig(t *testing.T, model approvalModel) (datasource.ReadRequest, *datasource.ReadResponse) {
	t.Helper()
	schResp := datasource.SchemaResponse{}
	(&ApprovalDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	require.False(t, schResp.Diagnostics.HasError(), "%v", schResp.Diagnostics)
	var sch dsschema.Schema = schResp.Schema
	cfg := tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	setter := tfsdk.State{Schema: sch, Raw: cfg.Raw}
	require.False(t, setter.Set(context.Background(), &model).HasError())
	cfg.Raw = setter.Raw
	return datasource.ReadRequest{Config: cfg}, &datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: cfg.Raw}}
}

func approvalTestDataModel() approvalModel {
	return approvalModel{
		ID:                       types.StringNull(),
		ProjectID:                types.StringValue(approvalTestProject),
		TargetResourceID:         types.StringNull(),
		TargetResourceType:       types.StringNull(),
		Approvers:                types.ListNull(types.StringType),
		BlockedApprovers:         types.ListNull(types.StringType),
		ExecutionOrder:           types.StringNull(),
		Instructions:             types.StringNull(),
		RequesterCanApprove:      types.BoolNull(),
		MinimumRequiredApprovers: types.Int64Null(),
		Timeout:                  types.Int64Null(),
		Version:                  types.Int64Null(),
		TargetResourceName:       types.StringNull(),
		CheckTypeName:            types.StringNull(),
		CreatedBy:                types.StringNull(),
		CreatedOn:                types.StringNull(),
		ModifiedBy:               types.StringNull(),
		ModifiedOn:               types.StringNull(),
		Issue:                    types.ObjectNull(approvalIssueAttrTypes),
	}
}

func TestApprovalDataSource_ReadByID(t *testing.T) {
	t.Parallel()
	fake := &approvalFakeClient{get: func(a pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
		assert.Equal(t, 220, *a.Id)
		return approvalTestCheck(2, "inSequence", approvalTestBlocked), nil
	}}
	d := &ApprovalDataSource{client: approvalTestAggregated(fake)}
	model := approvalTestDataModel()
	model.ID = types.StringValue("220")
	req, resp := approvalTestDataConfig(t, model)
	d.Read(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got approvalModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "staging", got.TargetResourceName.ValueString())
	assert.Equal(t, "inSequence", got.ExecutionOrder.ValueString())
	assert.Equal(t, "env-1", got.TargetResourceID.ValueString())
}

func TestApprovalDataSource_ReadByTargetResource(t *testing.T) {
	t.Parallel()
	other := approvalTestCheck(1, "")
	otherID := 7
	other.Id = &otherID
	other.Type = &pipelineschecksextras.CheckType{Id: converter.UUID(uuid.NewString())}
	fake := &approvalFakeClient{
		onRes: func(a pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
			assert.Equal(t, "environment", *a.ResourceType)
			assert.Equal(t, "env-1", *a.ResourceId)
			return &[]pipelineschecksextras.CheckConfiguration{*other, *approvalTestCheck(1, "")}, nil
		},
		get: func(a pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			assert.Equal(t, 220, *a.Id, "the approval, not the other check type, is read")
			return approvalTestCheck(1, ""), nil
		},
	}
	d := &ApprovalDataSource{client: approvalTestAggregated(fake)}
	model := approvalTestDataModel()
	model.TargetResourceType = types.StringValue("environment")
	model.TargetResourceID = types.StringValue("env-1")
	req, resp := approvalTestDataConfig(t, model)
	d.Read(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got approvalModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "220", got.ID.ValueString())
}

func TestApprovalDataSource_ReadErrors(t *testing.T) {
	t.Parallel()
	notApproval := approvalTestCheck(1, "")
	notApproval.Type = &pipelineschecksextras.CheckType{Id: converter.UUID(uuid.NewString())}
	second := approvalTestCheck(1, "")
	secondID := 221
	second.Id = &secondID

	cases := map[string]struct {
		model  func(m *approvalModel)
		onRes  []pipelineschecksextras.CheckConfiguration
		get    error
		getRes *pipelineschecksextras.CheckConfiguration
		want   string
	}{
		"nothing to look up by": {model: func(m *approvalModel) {}, want: "Missing arguments"},
		"id and target":         {model: func(m *approvalModel) { m.ID = types.StringValue("1"); m.TargetResourceID = types.StringValue("x") }, want: "Conflicting"},
		"target type alone":     {model: func(m *approvalModel) { m.TargetResourceType = types.StringValue("queue") }, want: "Missing arguments"},
		"no approval on resource": {
			model: func(m *approvalModel) {
				m.TargetResourceType, m.TargetResourceID = types.StringValue("queue"), types.StringValue("q")
			},
			onRes: []pipelineschecksextras.CheckConfiguration{*notApproval},
			want:  "Approval check not found",
		},
		"two approvals on resource": {
			model: func(m *approvalModel) {
				m.TargetResourceType, m.TargetResourceID = types.StringValue("queue"), types.StringValue("q")
			},
			onRes: []pipelineschecksextras.CheckConfiguration{*approvalTestCheck(1, ""), *second},
			want:  "More than one approval check",
		},
		"id that is gone": {
			model: func(m *approvalModel) { m.ID = types.StringValue("9") },
			get:   approvalNotFoundErr(),
			want:  "Approval check not found",
		},
		"id of another check type": {
			model:  func(m *approvalModel) { m.ID = types.StringValue("9") },
			getRes: notApproval,
			want:   "Approval check not found",
		},
		"api error": {
			model: func(m *approvalModel) { m.ID = types.StringValue("9") },
			get:   errors.New("boom"),
			want:  "Error reading approval check",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &approvalFakeClient{
				onRes: func(pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
					return &tc.onRes, nil
				},
				get: func(pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
					return tc.getRes, tc.get
				},
			}
			d := &ApprovalDataSource{client: approvalTestAggregated(fake)}
			model := approvalTestDataModel()
			tc.model(&model)
			req, resp := approvalTestDataConfig(t, model)
			d.Read(context.Background(), req, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, fmt.Sprint(resp.Diagnostics), tc.want)
		})
	}
}
