//go:build all || taskagent_library_reads

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	variableGroupProjectShareTestGroupID = 42
	variableGroupProjectShareTestPoll    = time.Millisecond
)

var (
	variableGroupProjectShareTestSource = uuid.NewString()
	variableGroupProjectShareTestTarget = uuid.NewString()
)

func variableGroupProjectShareTestResource(t *testing.T, timeout time.Duration) (*VariableGroupProjectShareResource, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	return &VariableGroupProjectShareResource{
		client:       &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()},
		pollInterval: variableGroupProjectShareTestPoll,
		pollTimeout:  timeout,
	}, mock
}

func variableGroupProjectShareTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewVariableGroupProjectShareResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func variableGroupProjectShareTestGroup(name, description string, refs ...string) *taskagent.VariableGroup {
	id := variableGroupProjectShareTestGroupID
	group := &taskagent.VariableGroup{Id: &id, Name: converter.String(name), Description: converter.String(description)}
	if refs != nil {
		list := []taskagent.VariableGroupProjectReference{}
		for _, ref := range refs {
			projectID := uuid.MustParse(ref)
			list = append(list, taskagent.VariableGroupProjectReference{ProjectReference: &taskagent.ProjectReference{Id: &projectID}})
		}
		group.VariableGroupProjectReferences = &list
	}
	return group
}

func variableGroupProjectSharePlan(t *testing.T, sch resource.SchemaResponse) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: sch.Schema}
	require.False(t, plan.Set(context.Background(), variableGroupProjectShareModel{
		ID:              types.StringUnknown(),
		VariableGroupID: types.StringValue("42"),
		SourceProjectID: types.StringValue(variableGroupProjectShareTestSource),
		ProjectID:       types.StringValue(variableGroupProjectShareTestTarget),
		Name:            types.StringUnknown(),
		Description:     types.StringUnknown(),
	}).HasError())
	return plan
}

func variableGroupProjectShareState(t *testing.T, sch resource.SchemaResponse) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: sch.Schema}
	require.False(t, state.Set(context.Background(), variableGroupProjectShareModel{
		ID:              types.StringValue("42/" + variableGroupProjectShareTestTarget),
		VariableGroupID: types.StringValue("42"),
		SourceProjectID: types.StringValue(variableGroupProjectShareTestSource),
		ProjectID:       types.StringValue(variableGroupProjectShareTestTarget),
		Name:            types.StringValue("old"),
		Description:     types.StringValue("old"),
	}).HasError())
	return state
}

func variableGroupProjectShareGetArgs(project string) gomock.Matcher {
	return gomock.Cond(func(x any) bool {
		args, ok := x.(taskagent.GetVariableGroupArgs)
		return ok && args.GroupId != nil && *args.GroupId == variableGroupProjectShareTestGroupID && args.Project != nil && *args.Project == project
	})
}

func variableGroupProjectShareNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404)}
}

// The share is not visible in the target project for a while after the write: Create must not trust
// the first read-back, and builds the state from the target project's own view of the group.
func TestVariableGroupProjectShare_Create_waitsForTheShareAndTakesTheNameFromTheTargetProject(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)

	gomock.InOrder(
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestSource)).
			Return(variableGroupProjectShareTestGroup("shared-config", "the config"), nil),
		// not yet in the target project: a null body, then a 404
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).Return(nil, nil),
		mock.EXPECT().ShareVariableGroup(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.ShareVariableGroupArgs) error {
				assert.Equal(t, variableGroupProjectShareTestGroupID, *args.VariableGroupId)
				require.Len(t, *args.VariableGroupProjectReferences, 1, "only the new reference is sent")
				ref := (*args.VariableGroupProjectReferences)[0]
				assert.Equal(t, variableGroupProjectShareTestTarget, ref.ProjectReference.Id.String())
				assert.Equal(t, "shared-config", *ref.Name, "the share carries the name read from the source project")
				assert.Equal(t, "the config", *ref.Description)
				return nil
			},
		),
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).Return(nil, variableGroupProjectShareNotFound()),
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).Return(nil, nil),
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).
			Return(variableGroupProjectShareTestGroup("name-in-target", "description-in-target"), nil),
	)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: variableGroupProjectSharePlan(t, sch)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got variableGroupProjectShareModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "42/"+variableGroupProjectShareTestTarget, got.ID.ValueString())
	assert.Equal(t, "name-in-target", got.Name.ValueString(), "state comes from the read-back, not from the source")
	assert.Equal(t, "description-in-target", got.Description.ValueString())
}

func TestVariableGroupProjectShare_Create_timesOutWithAClearError(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, 20*time.Millisecond)
	sch := variableGroupProjectShareTestSchema(t)
	mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestSource)).
		Return(variableGroupProjectShareTestGroup("g", "d"), nil)
	mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).Return(nil, nil).AnyTimes()
	mock.EXPECT().ShareVariableGroup(gomock.Any(), gomock.Any()).Return(nil)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: variableGroupProjectSharePlan(t, sch)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not appear in project")
	assert.True(t, resp.State.Raw.IsNull(), "a share that never shows leaves no state")
}

func TestVariableGroupProjectShare_Create_refusesAnAlreadySharedProject(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)
	mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestSource)).
		Return(variableGroupProjectShareTestGroup("g", "d"), nil)
	mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).
		Return(variableGroupProjectShareTestGroup("g", "d"), nil)
	// ShareVariableGroup is not expected: gomock fails the test when it is called.

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: variableGroupProjectSharePlan(t, sch)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "already in project")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), variableGroupProjectShareTestSource+"/42/"+variableGroupProjectShareTestTarget, "the error names the import id")
}

func TestVariableGroupProjectShare_Create_reportsAMissingSourceGroup(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)
	mock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(nil, nil)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: variableGroupProjectSharePlan(t, sch)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not exist in source_project_id")
}

func TestVariableGroupProjectShare_Create_returnsTheServiceRefusal(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)
	mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestSource)).
		Return(variableGroupProjectShareTestGroup("g", "d"), nil)
	mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).Return(nil, nil)
	mock.EXPECT().ShareVariableGroup(gomock.Any(), gomock.Any()).Return(errors.New("Sharing of variable group is not allowed"))

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: variableGroupProjectSharePlan(t, sch)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not allowed")
	assert.True(t, resp.State.Raw.IsNull())
}

func TestVariableGroupProjectShare_Read(t *testing.T) {
	sch := variableGroupProjectShareTestSchema(t)

	t.Run("refreshes the name and description from the project", func(t *testing.T) {
		r, mock := variableGroupProjectShareTestResource(t, time.Minute)
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).
			Return(variableGroupProjectShareTestGroup("renamed", "redescribed"), nil)
		state := variableGroupProjectShareState(t, sch)
		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got variableGroupProjectShareModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "renamed", got.Name.ValueString())
		assert.Equal(t, "redescribed", got.Description.ValueString())
	})

	for name, answer := range map[string]struct {
		group *taskagent.VariableGroup
		err   error
	}{
		"a 404 removes the resource":       {err: variableGroupProjectShareNotFound()},
		"a null body removes the resource": {},
	} {
		t.Run(name, func(t *testing.T) {
			r, mock := variableGroupProjectShareTestResource(t, time.Minute)
			mock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(answer.group, answer.err)
			state := variableGroupProjectShareState(t, sch)
			resp := resource.ReadResponse{State: state}
			r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}

	t.Run("any other error is returned and the state kept", func(t *testing.T) {
		r, mock := variableGroupProjectShareTestResource(t, time.Minute)
		mock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(503)})
		state := variableGroupProjectShareState(t, sch)
		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull(), "an error that is not a 404 never removes the resource")
	})
}

func TestVariableGroupProjectShare_Delete_removesOnlyTheTargetReference(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)
	gomock.InOrder(
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).
			Return(variableGroupProjectShareTestGroup("g", "d", variableGroupProjectShareTestSource, variableGroupProjectShareTestTarget), nil),
		mock.EXPECT().DeleteVariableGroup(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.DeleteVariableGroupArgs) error {
				assert.Equal(t, []string{variableGroupProjectShareTestTarget}, *args.ProjectIds, "only the shared project is named")
				assert.Equal(t, variableGroupProjectShareTestGroupID, *args.GroupId)
				return nil
			},
		),
		// still served for one read after the delete, then gone
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).
			Return(variableGroupProjectShareTestGroup("g", "d"), nil),
		mock.EXPECT().GetVariableGroup(gomock.Any(), variableGroupProjectShareGetArgs(variableGroupProjectShareTestTarget)).Return(nil, variableGroupProjectShareNotFound()),
	)
	resp := resource.DeleteResponse{State: variableGroupProjectShareState(t, sch)}
	r.Delete(context.Background(), resource.DeleteRequest{State: variableGroupProjectShareState(t, sch)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// Removing the last project reference deletes the variable group: a share that is the only
// reference left is dropped from state without calling the delete.
func TestVariableGroupProjectShare_Delete_neverDeletesTheLastReference(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)
	mock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).
		Return(variableGroupProjectShareTestGroup("g", "d", variableGroupProjectShareTestTarget), nil)
	// DeleteVariableGroup is not expected: gomock fails the test when it is called.

	resp := resource.DeleteResponse{State: variableGroupProjectShareState(t, sch)}
	r.Delete(context.Background(), resource.DeleteRequest{State: variableGroupProjectShareState(t, sch)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, 1, resp.Diagnostics.WarningsCount(), "the operator is told the group was left in place")
}

func TestVariableGroupProjectShare_Delete_alreadyGoneIsFine(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)
	mock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(nil, variableGroupProjectShareNotFound())
	resp := resource.DeleteResponse{State: variableGroupProjectShareState(t, sch)}
	r.Delete(context.Background(), resource.DeleteRequest{State: variableGroupProjectShareState(t, sch)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestVariableGroupProjectShare_Delete_returnsAnApiError(t *testing.T) {
	r, mock := variableGroupProjectShareTestResource(t, time.Minute)
	sch := variableGroupProjectShareTestSchema(t)
	mock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).
		Return(variableGroupProjectShareTestGroup("g", "d", variableGroupProjectShareTestSource, variableGroupProjectShareTestTarget), nil)
	mock.EXPECT().DeleteVariableGroup(gomock.Any(), gomock.Any()).Return(errors.New("denied"))
	resp := resource.DeleteResponse{State: variableGroupProjectShareState(t, sch)}
	r.Delete(context.Background(), resource.DeleteRequest{State: variableGroupProjectShareState(t, sch)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestVariableGroupProjectShare_ValidateConfig_rejectsSharingWithTheSourceProject(t *testing.T) {
	r := &VariableGroupProjectShareResource{}
	sch := variableGroupProjectShareTestSchema(t)
	obj := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	configFor := func(source, target string) tfsdk.Config {
		vals := map[string]tftypes.Value{}
		for name, at := range obj.AttributeTypes {
			vals[name] = tftypes.NewValue(at, nil)
		}
		vals["source_project_id"] = tftypes.NewValue(tftypes.String, source)
		vals["project_id"] = tftypes.NewValue(tftypes.String, target)
		return tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(obj, vals)}
	}
	validate := func(cfg tfsdk.Config) bool {
		var resp resource.ValidateConfigResponse
		r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: cfg}, &resp)
		return resp.Diagnostics.HasError()
	}
	assert.True(t, validate(configFor(variableGroupProjectShareTestSource, variableGroupProjectShareTestSource)))
	assert.False(t, validate(configFor(variableGroupProjectShareTestSource, variableGroupProjectShareTestTarget)))
}

func TestVariableGroupProjectShare_ParseImportID(t *testing.T) {
	source, groupID, target, err := variableGroupProjectShareParseImportID(variableGroupProjectShareTestSource + "/42/" + variableGroupProjectShareTestTarget)
	require.NoError(t, err)
	assert.Equal(t, variableGroupProjectShareTestSource, source)
	assert.Equal(t, 42, groupID)
	assert.Equal(t, variableGroupProjectShareTestTarget, target)

	for name, id := range map[string]string{
		"empty":            "",
		"two parts":        variableGroupProjectShareTestSource + "/42",
		"source not uuid":  "nope/42/" + variableGroupProjectShareTestTarget,
		"group not number": variableGroupProjectShareTestSource + "/abc/" + variableGroupProjectShareTestTarget,
		"group zero":       variableGroupProjectShareTestSource + "/0/" + variableGroupProjectShareTestTarget,
		"target not uuid":  variableGroupProjectShareTestSource + "/42/nope",
		"four parts":       variableGroupProjectShareTestSource + "/42/" + variableGroupProjectShareTestTarget + "/x",
	} {
		_, _, _, err := variableGroupProjectShareParseImportID(id)
		assert.Error(t, err, name)
	}
}

func TestVariableGroupProjectShare_ImportState(t *testing.T) {
	r := &VariableGroupProjectShareResource{}
	sch := variableGroupProjectShareTestSchema(t)
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: variableGroupProjectShareTestSource + "/42/" + variableGroupProjectShareTestTarget}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for attr, want := range map[string]string{
		"source_project_id": variableGroupProjectShareTestSource,
		"variable_group_id": "42",
		"project_id":        variableGroupProjectShareTestTarget,
		"id":                "42/" + variableGroupProjectShareTestTarget,
	} {
		var got types.String
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root(attr), &got).HasError(), attr)
		assert.Equal(t, want, got.ValueString(), attr)
	}

	bad := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "42"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestVariableGroupProjectShare_Schema_everyArgumentForcesANewShare(t *testing.T) {
	sch := variableGroupProjectShareTestSchema(t).Schema
	for _, name := range []string{"variable_group_id", "source_project_id", "project_id"} {
		attr, ok := sch.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, attr.IsRequired(), name)
	}
	assert.True(t, sch.Attributes["name"].IsComputed())
	assert.True(t, sch.Attributes["description"].IsComputed())
}
