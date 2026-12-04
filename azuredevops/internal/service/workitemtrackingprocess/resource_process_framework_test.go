//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

const testProcessID = "11111111-2222-3333-4444-555555555555"

func newProcessResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewProcessResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	// Polling must not sleep in unit tests.
	prev := processMinPollInterval
	processMinPollInterval = 0
	t.Cleanup(func() { processMinPollInterval = prev })
	return r
}

func projectsList(names ...string) tftypes.Value {
	objType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id": tftypes.String, "name": tftypes.String, "description": tftypes.String, "url": tftypes.String,
	}}
	vals := make([]tftypes.Value, 0, len(names))
	for _, n := range names {
		vals = append(vals, tftypes.NewValue(objType, map[string]tftypes.Value{
			"id":          tftypes.NewValue(tftypes.String, uuid.NewString()),
			"name":        tftypes.NewValue(tftypes.String, n),
			"description": tftypes.NewValue(tftypes.String, nil),
			"url":         tftypes.NewValue(tftypes.String, nil),
		}))
	}
	return tftypes.NewValue(tftypes.List{ElementType: objType}, vals)
}

func processInfo(enabled bool, projects ...string) *workitemtrackingprocess.ProcessInfo {
	id := uuid.MustParse(testProcessID)
	parent := uuid.MustParse("adcc42ab-9882-485e-a3ed-7678f01f66bc")
	custom := workitemtrackingprocess.CustomizationTypeValues.Inherited
	info := &workitemtrackingprocess.ProcessInfo{
		TypeId:              &id,
		Name:                strPtr("proc"),
		Description:         strPtr(""),
		ParentProcessTypeId: &parent,
		ReferenceName:       strPtr("Inherited.proc"),
		IsDefault:           boolPtr(false),
		IsEnabled:           boolPtr(enabled),
		CustomizationType:   &custom,
	}
	if len(projects) > 0 {
		refs := make([]workitemtrackingprocess.ProjectReference, 0, len(projects))
		for _, n := range projects {
			pid := uuid.New()
			refs = append(refs, workitemtrackingprocess.ProjectReference{Id: &pid, Name: strPtr(n)})
		}
		info.Projects = &refs
	}
	return info
}

func processConfigValues(enabled bool) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":                   tftypes.NewValue(tftypes.String, "proc"),
		"description":            tftypes.NewValue(tftypes.String, ""),
		"parent_process_type_id": tftypes.NewValue(tftypes.String, "adcc42ab-9882-485e-a3ed-7678f01f66bc"),
		"reference_name":         tftypes.NewValue(tftypes.String, "Inherited.proc"),
		"is_default":             tftypes.NewValue(tftypes.Bool, false),
		"is_enabled":             tftypes.NewValue(tftypes.Bool, enabled),
	}
}

func merge(a, b map[string]tftypes.Value) map[string]tftypes.Value {
	out := map[string]tftypes.Value{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func processProjectNames(t *testing.T, state tfsdk.State) []string {
	t.Helper()
	var model processResourceModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	require.False(t, model.Projects.IsNull(), "projects must be known after apply")
	require.False(t, model.Projects.IsUnknown(), "projects must be known after apply")
	names := []string{}
	for _, e := range model.Projects.Elements() {
		obj, ok := e.(types.Object)
		require.True(t, ok)
		names = append(names, obj.Attributes()["name"].(types.String).ValueString())
	}
	return names
}

func readProcess(t *testing.T, r resource.Resource, prior tftypes.Value, schemaType tftypes.Object) *resource.ReadResponse {
	t.Helper()
	schemaResp, _ := resourceSchemaType(t, r)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func TestUnitProcessResource_ReadRequestsAndFlattensProjects(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessByItsIdArgs) (*workitemtrackingprocess.ProcessInfo, error) {
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtrackingprocess.GetProcessExpandLevelValues.Projects, *args.Expand)
			return processInfo(true, "alpha", "beta"), nil
		},
	)
	r := newProcessResource(t, mock)
	_, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, merge(processConfigValues(true), map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, testProcessID),
		"customization_type": tftypes.NewValue(tftypes.String, "inherited"),
		"projects":           projectsList(),
	}))

	resp := readProcess(t, r, prior, objType)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"alpha", "beta"}, processProjectNames(t, resp.State))
}

func TestUnitProcessResource_ReadNoProjectsIsKnownEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(processInfo(true), nil)
	r := newProcessResource(t, mock)
	_, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, merge(processConfigValues(true), map[string]tftypes.Value{
		"id":       tftypes.NewValue(tftypes.String, testProcessID),
		"projects": projectsList("stale"),
	}))

	resp := readProcess(t, r, prior, objType)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, processProjectNames(t, resp.State), "a project that left the process must disappear on refresh")
}

func TestUnitProcessResource_ReadNotFoundRemovesResource(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	r := newProcessResource(t, mock)
	_, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, testProcessID)})

	resp := readProcess(t, r, prior, objType)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestUnitProcessResource_ReadOtherErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := newProcessResource(t, mock)
	_, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, testProcessID)})

	resp := readProcess(t, r, prior, objType)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a non-404 error must not drop the resource")
}

func TestUnitProcessResource_CreateWithoutChangesSetsEmptyProjects(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().CreateNewProcess(gomock.Any(), gomock.Any()).Return(processInfo(true), nil)
	r := newProcessResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	plan := rawObject(t, objType, merge(processConfigValues(true), map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"customization_type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"projects":           tftypes.NewValue(projectsList().Type(), tftypes.UnknownValue),
	}))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, processProjectNames(t, resp.State))
}

func updateProcess(t *testing.T, r resource.Resource, enabled bool, priorProjects ...string) *resource.UpdateResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	state := rawObject(t, objType, merge(processConfigValues(true), map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, testProcessID),
		"customization_type": tftypes.NewValue(tftypes.String, "inherited"),
		"projects":           projectsList(priorProjects...),
	}))
	plan := rawObject(t, objType, merge(processConfigValues(enabled), map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, testProcessID),
		"customization_type": tftypes.NewValue(tftypes.String, "inherited"),
		"projects":           tftypes.NewValue(projectsList().Type(), tftypes.UnknownValue),
	}))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)
	return resp
}

// The service can return the pre-write is_enabled for a while after a PATCH.
// Update must keep polling until the read reflects the write, and the projects
// it stores come from that settled read, never from the stale one.
func TestUnitProcessResource_UpdateSurvivesStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().EditProcess(gomock.Any(), gomock.Any()).Return(processInfo(false), nil)
	gomock.InOrder(
		mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(processInfo(true, "stale"), nil),
		mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(processInfo(false, "fresh"), nil).Times(2),
	)
	r := newProcessResource(t, mock)

	resp := updateProcess(t, r, false)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model processResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.IsEnabled.ValueBool(), "state must reflect the write, not the stale read")
	assert.Equal(t, []string{"fresh"}, processProjectNames(t, resp.State))
}

func TestUnitProcessResource_UpdatePollFailureKeepsPriorProjects(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().EditProcess(gomock.Any(), gomock.Any()).Return(processInfo(false), nil)
	mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))
	r := newProcessResource(t, mock)

	resp := updateProcess(t, r, false, "kept")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"kept"}, processProjectNames(t, resp.State), "projects must be known after apply")
}

func TestUnitProcessResource_ImportExpandsProjects(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessByItsIdArgs) (*workitemtrackingprocess.ProcessInfo, error) {
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtrackingprocess.GetProcessExpandLevelValues.Projects, *args.Expand)
			return processInfo(true, "alpha"), nil
		},
	)
	r := newProcessResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: testProcessID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"alpha"}, processProjectNames(t, resp.State))
}
