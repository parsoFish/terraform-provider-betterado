//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	behaviorTestRefName  = "Custom.AbcBacklogBehavior"
	behaviorTestParent   = "System.PortfolioBacklogBehavior"
	behaviorTestResource = testProcessID + "/" + behaviorTestRefName
)

func behaviorTestStr(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func behaviorTestUnknown() tftypes.Value {
	return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
}

func behaviorTestFieldsType() tftypes.Type {
	return tftypes.List{ElementType: tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name": tftypes.String, "reference_name": tftypes.String,
	}}}
}

// behaviorAPI is a behavior as the service returns it: bare upper-case colour.
func behaviorAPI(name, color string, fields ...workitemtrackingprocess.ProcessBehaviorField) *workitemtrackingprocess.ProcessBehavior {
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	b := &workitemtrackingprocess.ProcessBehavior{
		Name:          strPtr(name),
		Color:         strPtr(color),
		Customization: &custom,
		Description:   strPtr(""),
		Rank:          intPtr(50),
		ReferenceName: strPtr(behaviorTestRefName),
		Inherits:      &workitemtrackingprocess.ProcessBehaviorReference{BehaviorRefName: strPtr(behaviorTestParent)},
	}
	if len(fields) > 0 {
		b.Fields = &fields
	}
	return b
}

func newBehaviorTestResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewBehaviorResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func behaviorTestMock(t *testing.T) *azdosdkmocks.MockWorkitemtrackingprocessClient {
	t.Helper()
	return azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
}

func behaviorTestModel(t *testing.T, state tfsdk.State) behaviorResourceModel {
	t.Helper()
	var model behaviorResourceModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	return model
}

func behaviorTestPlanValues(name, color string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":                 behaviorTestStr(testProcessID),
		"name":                       behaviorTestStr(name),
		"color":                      behaviorTestStr(color),
		"id":                         behaviorTestUnknown(),
		"reference_name":             behaviorTestUnknown(),
		"inherits_behavior_ref_name": behaviorTestStr(behaviorTestParent),
		"customization":              behaviorTestUnknown(),
		"description":                behaviorTestUnknown(),
		"rank":                       tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
		"fields":                     tftypes.NewValue(behaviorTestFieldsType(), tftypes.UnknownValue),
	}
}

func behaviorTestPriorValues(name, color string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":                 behaviorTestStr(testProcessID),
		"name":                       behaviorTestStr(name),
		"color":                      behaviorTestStr(color),
		"id":                         behaviorTestStr(behaviorTestResource),
		"reference_name":             behaviorTestStr(behaviorTestRefName),
		"inherits_behavior_ref_name": behaviorTestStr(behaviorTestParent),
		"customization":              behaviorTestStr("custom"),
		"description":                behaviorTestStr(""),
		"rank":                       tftypes.NewValue(tftypes.Number, 50),
		"fields":                     tftypes.NewValue(behaviorTestFieldsType(), []tftypes.Value{}),
	}
}

func TestUnitBehaviorFlatten_KeepsWrittenColourForSameColour(t *testing.T) {
	values, err := behaviorFlatten(behaviorAPI("Abc", "FF8800"), types.StringValue("#ff8800"))
	require.NoError(t, err)
	assert.Equal(t, "#ff8800", values.Color.ValueString(), "the form the user wrote is kept when it is the same colour")

	values, err = behaviorFlatten(behaviorAPI("Abc", "00FF00"), types.StringValue("#ff8800"))
	require.NoError(t, err)
	assert.Equal(t, "00FF00", values.Color.ValueString(), "a colour changed outside Terraform is reported as the service has it")

	values, err = behaviorFlatten(behaviorAPI("Abc", "00FF00"), types.StringNull())
	require.NoError(t, err)
	assert.Equal(t, "00FF00", values.Color.ValueString(), "an import takes the service's form")
}

func TestUnitBehaviorFlatten_MapsComputedAttributes(t *testing.T) {
	values, err := behaviorFlatten(behaviorAPI("Abc", "FF8800", workitemtrackingprocess.ProcessBehaviorField{
		Name: strPtr("Stack Rank"), ReferenceName: strPtr("Microsoft.VSTS.Common.StackRank"),
	}), types.StringNull())
	require.NoError(t, err)
	assert.Equal(t, behaviorTestParent, values.Inherits.ValueString())
	assert.Equal(t, "custom", values.Customization.ValueString())
	assert.Equal(t, int64(50), values.Rank.ValueInt64())
	require.Len(t, values.Fields.Elements(), 1)
	field, ok := values.Fields.Elements()[0].(types.Object)
	require.True(t, ok)
	assert.Equal(t, "Stack Rank", field.Attributes()["name"].(types.String).ValueString())
	assert.Equal(t, "Microsoft.VSTS.Common.StackRank", field.Attributes()["reference_name"].(types.String).ValueString())
}

func TestUnitBehaviorFlatten_NoFieldsIsKnownEmptyList(t *testing.T) {
	values, err := behaviorFlatten(behaviorAPI("Abc", "FF8800"), types.StringNull())
	require.NoError(t, err)
	assert.False(t, values.Fields.IsNull())
	assert.Empty(t, values.Fields.Elements())
}

func TestUnitBehaviorFlatten_RejectsResponseWithoutReferenceName(t *testing.T) {
	_, err := behaviorFlatten(&workitemtrackingprocess.ProcessBehavior{Name: strPtr("x")}, types.StringNull())
	require.Error(t, err)
	_, err = behaviorFlatten(nil, types.StringNull())
	require.Error(t, err)
}

func TestUnitBehaviorColourPattern(t *testing.T) {
	for _, ok := range []string{"FF8800", "#ff8800", "0098C7"} {
		assert.True(t, behaviorColorPattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "#", "FF88", "#FF88000", "GG8800", "red", "##FF8800"} {
		assert.False(t, behaviorColorPattern.MatchString(bad), bad)
	}
}

func TestUnitBehaviorResource_CreateBuildsStateFromWriteResponse(t *testing.T) {
	mock := behaviorTestMock(t)
	// No GetProcessBehavior expectation: a read straight after the write can be
	// stale, so Create must not issue one.
	mock.EXPECT().CreateProcessBehavior(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.CreateProcessBehaviorArgs) (*workitemtrackingprocess.ProcessBehavior, error) {
			require.NotNil(t, args.ProcessId)
			assert.Equal(t, testProcessID, args.ProcessId.String())
			assert.Equal(t, "Abc", *args.Behavior.Name)
			assert.Equal(t, "ff8800", *args.Behavior.Color, "the leading # is not sent")
			assert.Equal(t, behaviorTestParent, *args.Behavior.Inherits)
			assert.Nil(t, args.Behavior.ReferenceName, "an unset reference name is left to the service")
			return behaviorAPI("Abc", "FF8800"), nil
		},
	)
	r := newBehaviorTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{
		Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: rawObject(t, objType, behaviorTestPlanValues("Abc", "#ff8800"))},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := behaviorTestModel(t, resp.State)
	assert.Equal(t, behaviorTestResource, model.ID.ValueString())
	assert.Equal(t, behaviorTestRefName, model.ReferenceName.ValueString())
	assert.Equal(t, "#ff8800", model.Color.ValueString())
	assert.Equal(t, "custom", model.Customization.ValueString())
	assert.Equal(t, int64(50), model.Rank.ValueInt64())
	assert.False(t, model.Fields.IsUnknown(), "fields must be known after apply")
}

func TestUnitBehaviorResource_CreateSendsConfiguredReferenceName(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().CreateProcessBehavior(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.CreateProcessBehaviorArgs) (*workitemtrackingprocess.ProcessBehavior, error) {
			assert.Equal(t, behaviorTestRefName, *args.Behavior.ReferenceName)
			return behaviorAPI("Abc", "FF8800"), nil
		},
	)
	r := newBehaviorTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)
	values := behaviorTestPlanValues("Abc", "FF8800")
	values["reference_name"] = behaviorTestStr(behaviorTestRefName)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{
		Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: rawObject(t, objType, values)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitBehaviorResource_CreateErrorIsReported(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().CreateProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := newBehaviorTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{
		Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: rawObject(t, objType, behaviorTestPlanValues("Abc", "FF8800"))},
	}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a failed create must leave no state")
}

func behaviorTestRun(t *testing.T, r resource.Resource, plan map[string]tftypes.Value) *resource.UpdateResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	state := rawObject(t, objType, behaviorTestPriorValues("Abc", "FF8800"))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: rawObject(t, objType, plan)},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)
	return resp
}

// The service can answer a read issued right after a PUT with the old name.
// Update takes the state from the PUT's own response and never reads.
func TestUnitBehaviorResource_UpdateBuildsStateFromWriteResponse(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().UpdateProcessBehavior(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateProcessBehaviorArgs) (*workitemtrackingprocess.ProcessBehavior, error) {
			assert.Equal(t, behaviorTestRefName, *args.BehaviorRefName)
			assert.Equal(t, "Renamed", *args.BehaviorData.Name)
			assert.Equal(t, "112233", *args.BehaviorData.Color)
			return behaviorAPI("Renamed", "112233"), nil
		},
	)
	r := newBehaviorTestResource(t, mock)
	plan := behaviorTestPlanValues("Renamed", "112233")
	plan["id"] = behaviorTestStr(behaviorTestResource)
	plan["reference_name"] = behaviorTestStr(behaviorTestRefName)

	resp := behaviorTestRun(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	model := behaviorTestModel(t, resp.State)
	assert.Equal(t, "Renamed", model.Name.ValueString())
	assert.Equal(t, "112233", model.Color.ValueString())
	assert.Equal(t, behaviorTestResource, model.ID.ValueString())
}

func TestUnitBehaviorResource_UpdateErrorIsReported(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().UpdateProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := newBehaviorTestResource(t, mock)
	plan := behaviorTestPlanValues("Renamed", "112233")
	plan["reference_name"] = behaviorTestStr(behaviorTestRefName)

	resp := behaviorTestRun(t, r, plan)
	assert.True(t, resp.Diagnostics.HasError())
}

func behaviorTestRead(t *testing.T, r resource.Resource) *resource.ReadResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, behaviorTestPriorValues("Abc", "FF8800"))
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func TestUnitBehaviorResource_ReadRequestsFieldsAndRefreshesState(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessBehaviorArgs) (*workitemtrackingprocess.ProcessBehavior, error) {
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtrackingprocess.GetBehaviorsExpandValues.CombinedFields, *args.Expand)
			assert.Equal(t, behaviorTestRefName, *args.BehaviorRefName)
			return behaviorAPI("Renamed outside", "ABCDEF"), nil
		},
	)
	resp := behaviorTestRead(t, newBehaviorTestResource(t, mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	model := behaviorTestModel(t, resp.State)
	assert.Equal(t, "Renamed outside", model.Name.ValueString())
	assert.Equal(t, "ABCDEF", model.Color.ValueString())
}

func TestUnitBehaviorResource_ReadNotFoundRemovesResource(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	resp := behaviorTestRead(t, newBehaviorTestResource(t, mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestUnitBehaviorResource_ReadOtherErrorIsReportedNotTreatedAsGone(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))
	resp := behaviorTestRead(t, newBehaviorTestResource(t, mock))
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a non-404 error must not drop the resource")
}

func behaviorTestDelete(t *testing.T, r resource.Resource) *resource.DeleteResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	state := rawObject(t, objType, behaviorTestPriorValues("Abc", "FF8800"))
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}, resp)
	return resp
}

func TestUnitBehaviorResource_DeleteAddressesTheBehavior(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().DeleteProcessBehavior(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.DeleteProcessBehaviorArgs) error {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			assert.Equal(t, behaviorTestRefName, *args.BehaviorRefName)
			return nil
		},
	)
	resp := behaviorTestDelete(t, newBehaviorTestResource(t, mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitBehaviorResource_DeleteToleratesNotFoundButNotOtherErrors(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().DeleteProcessBehavior(gomock.Any(), gomock.Any()).Return(notFoundErr())
	resp := behaviorTestDelete(t, newBehaviorTestResource(t, mock))
	assert.False(t, resp.Diagnostics.HasError(), "already gone is a successful delete")

	mock = behaviorTestMock(t)
	mock.EXPECT().DeleteProcessBehavior(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
	resp = behaviorTestDelete(t, newBehaviorTestResource(t, mock))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitBehaviorResource_ImportStateParsesProcessAndReferenceName(t *testing.T) {
	r := newBehaviorTestResource(t, behaviorTestMock(t))
	schemaResp, objType := resourceSchemaType(t, r)

	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: behaviorTestResource}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	model := behaviorTestModel(t, resp.State)
	assert.Equal(t, testProcessID, model.ProcessID.ValueString())
	assert.Equal(t, behaviorTestRefName, model.ReferenceName.ValueString())
	assert.Equal(t, behaviorTestResource, model.ID.ValueString())

	for _, bad := range []string{"", behaviorTestRefName, "not-a-uuid/" + behaviorTestRefName, testProcessID + "/"} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestUnitBehaviorDataSource_ReadsBehaviorWithFields(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessBehaviorArgs) (*workitemtrackingprocess.ProcessBehavior, error) {
			assert.Equal(t, behaviorTestParent, *args.BehaviorRefName)
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtrackingprocess.GetBehaviorsExpandValues.Fields, *args.Expand)
			return behaviorAPI("Portfolio", "FF8800", workitemtrackingprocess.ProcessBehaviorField{
				Name: strPtr("Stack Rank"), ReferenceName: strPtr("Microsoft.VSTS.Common.StackRank"),
			}), nil
		},
	)
	ds := configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: mock})

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id":     strCfg(testProcessID),
		"reference_name": strCfg(behaviorTestParent),
		"expand":         strCfg("fields"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model behaviorDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, testProcessID+"/"+behaviorTestRefName, model.ID.ValueString())
	assert.Equal(t, "Portfolio", model.Name.ValueString())
	assert.Equal(t, "FF8800", model.Color.ValueString())
	assert.Equal(t, "custom", model.Customization.ValueString())
	assert.Equal(t, int64(50), model.Rank.ValueInt64())
	assert.Equal(t, behaviorTestParent, model.InheritsBehaviorRefName.ValueString())
	assert.Len(t, model.Fields.Elements(), 1)
}

func TestUnitBehaviorDataSource_ExpandDefaultsToCombinedFields(t *testing.T) {
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessBehaviorArgs) (*workitemtrackingprocess.ProcessBehavior, error) {
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtrackingprocess.GetBehaviorsExpandValues.CombinedFields, *args.Expand)
			return behaviorAPI("Abc", "FF8800"), nil
		},
	)
	ds := configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: mock})
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id": strCfg(testProcessID), "reference_name": strCfg(behaviorTestRefName),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model behaviorDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "combinedFields", model.Expand.ValueString())
}

func behaviorTestShortGrace(t *testing.T, grace time.Duration) {
	t.Helper()
	prevGrace, prevInterval := behaviorNotFoundGrace, behaviorNotFoundInterval
	behaviorNotFoundGrace, behaviorNotFoundInterval = grace, time.Millisecond
	t.Cleanup(func() { behaviorNotFoundGrace, behaviorNotFoundInterval = prevGrace, prevInterval })
}

// A behavior created in the same configuration can answer 404 for a moment.
func TestUnitBehaviorDataSource_WaitsForAFreshBehavior(t *testing.T) {
	behaviorTestShortGrace(t, 5*time.Second)
	mock := behaviorTestMock(t)
	gomock.InOrder(
		mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()).Times(2),
		mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(behaviorAPI("Abc", "FF8800"), nil),
	)
	ds := configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: mock})
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id": strCfg(testProcessID), "reference_name": strCfg(behaviorTestRefName),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model behaviorDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Abc", model.Name.ValueString())
}

func TestUnitBehaviorDataSource_GivesUpOnAMissingBehaviorAfterTheGrace(t *testing.T) {
	behaviorTestShortGrace(t, 20*time.Millisecond)
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()).MinTimes(2)
	ds := configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: mock})
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id": strCfg(testProcessID), "reference_name": strCfg(behaviorTestRefName),
	})
	assert.Equal(t, []string{"Not found"}, errorSummaries(resp))
}

func TestUnitBehaviorDataSource_DoesNotRetryOtherErrors(t *testing.T) {
	behaviorTestShortGrace(t, 5*time.Second)
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)
	ds := configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: mock})
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id": strCfg(testProcessID), "reference_name": strCfg(behaviorTestRefName),
	})
	assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
}

func TestUnitBehaviorDataSource_ErrorsAreReported(t *testing.T) {
	behaviorTestShortGrace(t, 0)
	mock := behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	ds := configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: mock})
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id": strCfg(testProcessID), "reference_name": strCfg(behaviorTestRefName),
	})
	assert.Equal(t, []string{"Not found"}, errorSummaries(resp))

	mock = behaviorTestMock(t)
	mock.EXPECT().GetProcessBehavior(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds = configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: mock})
	resp = runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id": strCfg(testProcessID), "reference_name": strCfg(behaviorTestRefName),
	})
	assert.Equal(t, []string{"Read error"}, errorSummaries(resp))

	ds = configureDS(t, NewBehaviorDataSource(), &client.AggregatedClient{WorkItemTrackingProcessClient: behaviorTestMock(t)})
	resp = runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id": strCfg("nope"), "reference_name": strCfg(behaviorTestRefName),
	})
	assert.Equal(t, []string{"Invalid process id"}, errorSummaries(resp))
}

func TestUnitBehaviorNameValidator(t *testing.T) {
	for _, ok := range []string{"Abc", "Team Backlog", "Backlog2", "ÄÖÜ", strings.Repeat("a", 128)} {
		assert.Empty(t, behaviorNameProblem(ok), "%q is accepted", ok)
	}
	for _, bad := range []string{"", "   ", "123", "a-b", "a.b", "a,b", "a;b", "a~b", "a:b", "a/b", `a\b`, "a*b", "a|b", "a?b", `a"b`, "a&b", "a%b", "a$b", "a!b", "a+b", "a=b", "a(b", "a]b", "a{b", "a>b", strings.Repeat("a", 129)} {
		assert.NotEmpty(t, behaviorNameProblem(bad), "%q is rejected", bad)
	}

	var resp validator.StringResponse
	behaviorNameValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue("a-b")}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
	resp = validator.StringResponse{}
	behaviorNameValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "an unknown name is validated once known")
}
