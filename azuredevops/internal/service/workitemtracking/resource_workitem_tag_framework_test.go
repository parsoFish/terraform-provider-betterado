//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var witTagTestID = uuid.MustParse(witMiscTestObjectID)

func witTagTestDef(name string) workitemtracking.WorkItemTagDefinition {
	when := azuredevops.Time{Time: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	return workitemtracking.WorkItemTagDefinition{Id: &witTagTestID, Name: converter.String(name), LastUpdated: &when}
}

func witTagTestDefPtr(name string) *workitemtracking.WorkItemTagDefinition {
	def := witTagTestDef(name)
	return &def
}

func witTagTestResource(t *testing.T) (*WorkItemTagResource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	c, mock := witMiscTestClient(t)
	return &WorkItemTagResource{client: c}, mock
}

func witTagTestPlan(name string) workItemTagModel {
	return workItemTagModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(witMiscTestProjectID),
		Name: types.StringValue(name), LastUpdated: types.StringUnknown(),
	}
}

func witTagTestState(name string) workItemTagModel {
	return workItemTagModel{
		ID: types.StringValue(witTagTestID.String()), ProjectID: types.StringValue(witMiscTestProjectID),
		Name: types.StringValue(name), LastUpdated: types.StringValue("2026-03-04T05:06:07Z"),
	}
}

func witTagTestStateOf(t *testing.T, st tfsdk.State) workItemTagModel {
	t.Helper()
	var m workItemTagModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func TestWorkItemTag_Schema(t *testing.T) {
	s := witMiscTestResourceSchema(t, NewWorkItemTagResource())
	for _, name := range []string{"project_id", "name"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"id", "last_updated"} {
		assert.True(t, s.Attributes[name].IsComputed(), name)
		assert.False(t, s.Attributes[name].IsOptional(), name)
	}

	validate := func(attr, value string) bool {
		a := s.Attributes[attr].(schema.StringAttribute)
		resp := &validator.StringResponse{}
		for _, v := range a.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: types.StringValue(value)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, validate("name", "release-blocker"))
	assert.False(t, validate("name", "with space"))
	assert.True(t, validate("name", "  "))
	assert.True(t, validate("name", "a,b"))
	assert.True(t, validate("name", "a;b"))
	long := make([]byte, witTagMaxNameLength+1)
	for i := range long {
		long[i] = 'a'
	}
	assert.True(t, validate("name", string(long)))
	assert.False(t, validate("project_id", witMiscTestProjectID))
	assert.True(t, validate("project_id", "my-project"))
}

// Create adopts the tag the work item tagging produced; the state comes from the
// listing that showed it, and a tag that appears a moment late is waited for.
func TestWorkItemTag_Create_AdoptsTagThatAppearsLate(t *testing.T) {
	witMiscTestShortPoll(t)
	r, mock := witTagTestResource(t)
	gomock.InOrder(
		mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{witTagTestDef("other")}, nil),
		mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args workitemtracking.GetTagsArgs) (*[]workitemtracking.WorkItemTagDefinition, error) {
				assert.Equal(t, witMiscTestProjectID, *args.Project)
				return &[]workitemtracking.WorkItemTagDefinition{witTagTestDef("wanted")}, nil
			},
		),
	)

	resp := witMiscTestResourceCreate(t, r, witTagTestPlan("wanted"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTagTestStateOf(t, resp.State)
	assert.Equal(t, witTagTestID.String(), got.ID.ValueString())
	assert.Equal(t, "wanted", got.Name.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", got.LastUpdated.ValueString())
}

func TestWorkItemTag_Create_RenamesWhenCasingDiffers(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{witTagTestDef("wanted")}, nil)
	mock.EXPECT().UpdateTag(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateTagArgs) (*workitemtracking.WorkItemTagDefinition, error) {
			assert.Equal(t, witTagTestID.String(), *args.TagIdOrName)
			assert.Equal(t, "Wanted", *args.TagData.Name)
			def := witTagTestDef("Wanted")
			return &def, nil
		},
	)

	resp := witMiscTestResourceCreate(t, r, witTagTestPlan("Wanted"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Wanted", witTagTestStateOf(t, resp.State).Name.ValueString())
}

func TestWorkItemTag_Create_TimesOutWithGuidance(t *testing.T) {
	witMiscTestShortPoll(t)
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{}, nil).MinTimes(1)

	resp := witMiscTestResourceCreate(t, r, witTagTestPlan("missing"))
	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "timed out")
	assert.Contains(t, detail, "tag a work item")
}

func TestWorkItemTag_Create_ListErrorIsReturned(t *testing.T) {
	witMiscTestShortPoll(t)
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())

	resp := witMiscTestResourceCreate(t, r, witTagTestPlan("x"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "server error")
}

func TestWorkItemTag_Read(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetTagArgs) (*workitemtracking.WorkItemTagDefinition, error) {
			assert.Equal(t, witTagTestID.String(), *args.TagIdOrName)
			def := witTagTestDef("renamed-outside")
			return &def, nil
		},
	)
	resp := witMiscTestResourceRead(t, r, witTagTestState("old"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed-outside", witTagTestStateOf(t, resp.State).Name.ValueString())
}

func TestWorkItemTag_Read_NotFoundRemovesResource(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	resp := witMiscTestResourceRead(t, r, witTagTestState("x"))
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestWorkItemTag_Read_OtherErrorIsNotTreatedAsGone(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	resp := witMiscTestResourceRead(t, r, witTagTestState("x"))
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

// State comes from the PATCH answer: a read right after the write may come from
// a replica that still shows the old name, so no GET is issued.
func TestWorkItemTag_Update_StateFromPatchAnswer(t *testing.T) {
	r, mock := witTagTestResource(t)
	answer := witTagTestDefPtr("new-name")
	later := azuredevops.Time{Time: time.Date(2026, 3, 4, 5, 6, 8, 123456700, time.UTC)}
	answer.LastUpdated = &later
	mock.EXPECT().UpdateTag(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateTagArgs) (*workitemtracking.WorkItemTagDefinition, error) {
			assert.Equal(t, witMiscTestProjectID, *args.Project)
			assert.Equal(t, witTagTestID.String(), *args.TagIdOrName)
			assert.Equal(t, "new-name", *args.TagData.Name)
			return answer, nil
		},
	)

	plan := witTagTestPlan("new-name")
	plan.ID = types.StringValue(witTagTestID.String())
	resp := witMiscTestResourceUpdate(t, r, witTagTestState("old-name"), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTagTestStateOf(t, resp.State)
	assert.Equal(t, "new-name", got.Name.ValueString())
	assert.Equal(t, "2026-03-04T05:06:08.123Z", got.LastUpdated.ValueString())
}

// A read that is older than state is a stale replica, not a change outside
// Terraform: state is kept. A newer one is taken.
func TestWorkItemTag_Read_StaleReplicaKeepsState(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("old-name"), nil)
	state := witTagTestState("new-name")
	state.LastUpdated = types.StringValue("2026-03-04T05:06:08.123Z")
	resp := witMiscTestResourceRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTagTestStateOf(t, resp.State)
	assert.Equal(t, "new-name", got.Name.ValueString())
	assert.Equal(t, "2026-03-04T05:06:08.123Z", got.LastUpdated.ValueString())
}

func TestWorkItemTag_Read_NewerAnswerReplacesState(t *testing.T) {
	r, mock := witTagTestResource(t)
	newer := witTagTestDefPtr("renamed-outside")
	when := azuredevops.Time{Time: time.Date(2026, 3, 4, 5, 6, 9, 0, time.UTC)}
	newer.LastUpdated = &when
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(newer, nil)
	resp := witMiscTestResourceRead(t, r, witTagTestState("new-name"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTagTestStateOf(t, resp.State)
	assert.Equal(t, "renamed-outside", got.Name.ValueString())
	assert.Equal(t, "2026-03-04T05:06:09Z", got.LastUpdated.ValueString())
}

// When the PATCH answer does not carry the new name, the state waits for GetTag to
// read it back: the service answers with the old name for a few polls.
func TestWorkItemTag_Update_StaleGetAfterRenameIsPolled(t *testing.T) {
	witMiscTestShortPoll(t)
	r, mock := witTagTestResource(t)
	mock.EXPECT().UpdateTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("old-name"), nil)
	fresh := witTagTestDefPtr("new-name")
	later := azuredevops.Time{Time: time.Date(2026, 3, 4, 5, 6, 8, 123456700, time.UTC)}
	fresh.LastUpdated = &later
	gomock.InOrder(
		mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("old-name"), nil).Times(2),
		// A stale answer after a settled one restarts the count.
		mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("new-name"), nil).Times(2),
		mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("old-name"), nil),
		mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("new-name"), nil).Times(witTagSettledReads-1),
		mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	plan := witTagTestPlan("new-name")
	plan.ID = types.StringValue(witTagTestID.String())
	resp := witMiscTestResourceUpdate(t, r, witTagTestState("old-name"), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTagTestStateOf(t, resp.State)
	assert.Equal(t, "new-name", got.Name.ValueString())
	assert.Equal(t, "2026-03-04T05:06:08.123Z", got.LastUpdated.ValueString())
}

func TestWitTagFlatten_TruncatesLastUpdatedToMilliseconds(t *testing.T) {
	for name, nanos := range map[string]int{"seven digits": 180368400, "milliseconds": 180000000} {
		when := azuredevops.Time{Time: time.Date(2026, 12, 4, 11, 26, 45, nanos, time.UTC)}
		def := witTagTestDef("x")
		def.LastUpdated = &when
		got, err := witTagFlatten(&def)
		require.NoError(t, err, name)
		assert.Equal(t, "2026-12-04T11:26:45.18Z", got.LastUpdated.ValueString(), name)
	}
}

func TestWorkItemTag_Update_NeverSettlingTimesOut(t *testing.T) {
	witMiscTestShortPoll(t)
	r, mock := witTagTestResource(t)
	mock.EXPECT().UpdateTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("old-name"), nil)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("old-name"), nil).MinTimes(1)

	plan := witTagTestPlan("new-name")
	plan.ID = types.StringValue(witTagTestID.String())
	resp := witMiscTestResourceUpdate(t, r, witTagTestState("old-name"), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestWorkItemTag_Update_GetErrorIsReturned(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().UpdateTag(gomock.Any(), gomock.Any()).Return(witTagTestDefPtr("old-name"), nil)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())

	plan := witTagTestPlan("new-name")
	plan.ID = types.StringValue(witTagTestID.String())
	resp := witMiscTestResourceUpdate(t, r, witTagTestState("old-name"), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "server error")
}

func TestWorkItemTag_Update_ErrorIsReturned(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().UpdateTag(gomock.Any(), gomock.Any()).Return(nil, errors.New("name already in use"))
	plan := witTagTestPlan("new-name")
	plan.ID = types.StringValue(witTagTestID.String())
	resp := witMiscTestResourceUpdate(t, r, witTagTestState("old-name"), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "name already in use")
}

func TestWorkItemTag_Delete(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().DeleteTag(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.DeleteTagArgs) error {
			assert.Equal(t, witTagTestID.String(), *args.TagIdOrName)
			return nil
		},
	)
	assert.False(t, witMiscTestResourceDelete(t, r, witTagTestState("x")).Diagnostics.HasError())
}

func TestWorkItemTag_Delete_AlreadyGoneIsFine(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().DeleteTag(gomock.Any(), gomock.Any()).Return(witMiscTestNotFound())
	assert.False(t, witMiscTestResourceDelete(t, r, witTagTestState("x")).Diagnostics.HasError())
}

func TestWorkItemTag_Delete_OtherErrorIsReturned(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().DeleteTag(gomock.Any(), gomock.Any()).Return(witMiscTestServerError())
	assert.True(t, witMiscTestResourceDelete(t, r, witTagTestState("x")).Diagnostics.HasError())
}

func witTagTestImport(t *testing.T, r *WorkItemTagResource, id string) resource.ImportStateResponse {
	t.Helper()
	sch := witMiscTestSchemaResponse(t, r)
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

func TestWorkItemTag_ImportByIDAndByName(t *testing.T) {
	for _, ref := range []string{witTagTestID.String(), "WANTED"} {
		r, mock := witTagTestResource(t)
		mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{witTagTestDef("wanted")}, nil)
		resp := witTagTestImport(t, r, witMiscTestProjectID+"/"+ref)
		require.False(t, resp.Diagnostics.HasError(), "%s: %v", ref, resp.Diagnostics)
		got := witTagTestStateOf(t, resp.State)
		assert.Equal(t, witMiscTestProjectID, got.ProjectID.ValueString())
		assert.Equal(t, witTagTestID.String(), got.ID.ValueString())
	}
}

func TestWorkItemTag_ImportRejectsBadIDs(t *testing.T) {
	for _, id := range []string{"", "tag", "/tag", witMiscTestProjectID + "/", "my-project/tag"} {
		r, _ := witTagTestResource(t)
		assert.True(t, witTagTestImport(t, r, id).Diagnostics.HasError(), "id %q", id)
	}
}

func TestWorkItemTag_ImportUnknownTag(t *testing.T) {
	r, mock := witTagTestResource(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{witTagTestDef("wanted")}, nil)
	assert.True(t, witTagTestImport(t, r, witMiscTestProjectID+"/absent").Diagnostics.HasError())
}
