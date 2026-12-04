//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	iterationDatesStart  = "2026-01-05T00:00:00Z"
	iterationDatesFinish = "2026-01-16T00:00:00Z"
)

func iterationDatesNode(id int, name, apiPath, start, finish string) *workitemtracking.WorkItemClassificationNode {
	n := iterationTestNode(id, name, apiPath)
	attrs := map[string]interface{}{}
	if start != "" {
		attrs["startDate"] = start
	}
	if finish != "" {
		attrs["finishDate"] = finish
	}
	if len(attrs) > 0 {
		n.Attributes = &attrs
	}
	return n
}

func TestIterationSameInstant(t *testing.T) {
	assert.True(t, iterationSameInstant("", ""))
	assert.False(t, iterationSameInstant("", iterationDatesStart))
	assert.False(t, iterationSameInstant(iterationDatesStart, ""))
	assert.True(t, iterationSameInstant("2026-01-05T02:00:00+02:00", iterationDatesStart), "an offset is the same instant")
	assert.False(t, iterationSameInstant(iterationDatesStart, iterationDatesFinish))
	assert.True(t, iterationSameInstant("garbage", "garbage"), "unparsable values compare as text")
	assert.False(t, iterationSameInstant("garbage", iterationDatesStart))
}

func TestIterationValidateDate(t *testing.T) {
	for _, ok := range []string{iterationDatesStart, "2026-01-05T09:30:00Z"} {
		assert.Empty(t, iterationValidateDate(ok), "accepts %q", ok)
	}
	for _, bad := range []string{"", "2026-01-05", "05/01/2026", "tomorrow", "2026-13-01T00:00:00Z", "2026-01-05T09:30:00+10:00", "2026-01-05T00:00:00.5Z", "2026-01-05T00:00:00z"} {
		assert.NotEmpty(t, iterationValidateDate(bad), "rejects %q", bad)
	}
}

func TestIterationAttributesBody_EmptyDatesAreSentAsNull(t *testing.T) {
	both := *iterationAttributesBody(iterationDatesStart, iterationDatesFinish)
	assert.Equal(t, iterationDatesStart, both["startDate"])
	assert.Equal(t, iterationDatesFinish, both["finishDate"])

	cleared := *iterationAttributesBody("", iterationDatesFinish)
	start, present := cleared["startDate"]
	assert.True(t, present, "a cleared date must be sent, as null")
	assert.Nil(t, start)
	assert.Equal(t, iterationDatesFinish, cleared["finishDate"])
}

func TestIterationIdentityOf_ReadsDates(t *testing.T) {
	id, err := iterationIdentityOf(iterationDatesNode(5, "x", `\P\Iteration\x`, iterationDatesStart, iterationDatesFinish))
	require.NoError(t, err)
	assert.Equal(t, iterationDatesStart, id.StartDate)
	assert.Equal(t, iterationDatesFinish, id.FinishDate)

	id, err = iterationIdentityOf(iterationDatesNode(5, "x", `\P\Iteration\x`, "", ""))
	require.NoError(t, err)
	assert.Empty(t, id.StartDate)
	assert.Empty(t, id.FinishDate)
}

func iterationDatesCreatePlan(name, parent, start, finish string) iterationModel {
	m := iterationTestCreatePlan(name, parent)
	if start != "" {
		m.StartDate = types.StringValue(start)
	}
	if finish != "" {
		m.FinishDate = types.StringValue(finish)
	}
	return m
}

func TestIterationResource_Create_SendsDatesAndKeepsTheirSpelling(t *testing.T) {
	r, mock := iterationTestResource(t)
	planned := iterationDatesStart
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			require.NotNil(t, a.PostedNode.Attributes)
			assert.Equal(t, planned, (*a.PostedNode.Attributes)["startDate"])
			assert.Equal(t, iterationDatesFinish, (*a.PostedNode.Attributes)["finishDate"])
			// The API spells the same instant with fractional seconds.
			return iterationDatesNode(42, "Sprint 1", `\P\Iteration\Sprint 1`, "2026-01-05T00:00:00.000Z", iterationDatesFinish), nil
		},
	).Times(1)

	resp := iterationTestCreate(t, r, iterationDatesCreatePlan("Sprint 1", "/", planned, iterationDatesFinish))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, planned, state.StartDate.ValueString(), "the configured spelling of the same instant is kept")
	assert.Equal(t, iterationDatesFinish, state.FinishDate.ValueString())
}

func TestIterationResource_Create_WithoutDatesSendsNoAttributes(t *testing.T) {
	r, mock := iterationTestResource(t)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Nil(t, a.PostedNode.Attributes)
			return iterationTestNode(42, "x", `\P\Iteration\x`), nil
		},
	)
	resp := iterationTestCreate(t, r, iterationTestCreatePlan("x", "/"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.True(t, state.StartDate.IsNull())
	assert.True(t, state.FinishDate.IsNull())
}

// A create whose response lacks the dates (the service answering from before the write)
// is polled until the read shows them: a state without them would be rejected as inconsistent.
func TestIterationResource_Create_StaleDatesArePolled(t *testing.T) {
	r, mock := iterationTestResource(t)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(42, "s", `\P\Iteration\s`), nil)
	gomock.InOrder(
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*iterationTestNode(42, "s", `\P\Iteration\s`)}, nil),
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*iterationDatesNode(42, "s", `\P\Iteration\s`, iterationDatesStart, iterationDatesFinish)}, nil),
	)
	resp := iterationTestCreate(t, r, iterationDatesCreatePlan("s", "/", iterationDatesStart, iterationDatesFinish))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, iterationDatesStart, state.StartDate.ValueString())
}

func iterationDatesStored(start, finish string) iterationModel {
	m := iterationTestStored("s", "/", 42)
	if start != "" {
		m.StartDate = types.StringValue(start)
	}
	if finish != "" {
		m.FinishDate = types.StringValue(finish)
	}
	return m
}

func TestIterationResource_Update_ChangedDatesPatchInPlace(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationDatesStored(iterationDatesStart, iterationDatesFinish)
	plan := stored
	plan.FinishDate = types.StringValue("2026-01-23T00:00:00Z")
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.UpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Equal(t, "s", *a.Path)
			assert.Equal(t, "2026-01-23T00:00:00Z", (*a.PostedNode.Attributes)["finishDate"])
			return iterationDatesNode(42, "s", `\P\Iteration\s`, iterationDatesStart, "2026-01-23T00:00:00Z"), nil
		},
	).Times(1)
	resp := iterationTestUpdate(t, r, stored, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "2026-01-23T00:00:00Z", state.FinishDate.ValueString())
	assert.Equal(t, iterationDatesStart, state.StartDate.ValueString())
}

func TestIterationResource_Update_RemovedDateIsClearedWithNull(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationDatesStored(iterationDatesStart, iterationDatesFinish)
	plan := stored
	plan.StartDate = types.StringNull()
	plan.FinishDate = types.StringNull()
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.UpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			body := *a.PostedNode.Attributes
			assert.Contains(t, body, "startDate")
			assert.Nil(t, body["startDate"])
			assert.Contains(t, body, "finishDate")
			assert.Nil(t, body["finishDate"])
			return iterationTestNode(42, "s", `\P\Iteration\s`), nil
		},
	)
	resp := iterationTestUpdate(t, r, stored, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.True(t, state.StartDate.IsNull())
	assert.True(t, state.FinishDate.IsNull())
}

func TestIterationResource_Update_StaleDatesArePolled(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationDatesStored(iterationDatesStart, iterationDatesFinish)
	plan := stored
	plan.StartDate = types.StringValue("2026-02-02T00:00:00Z")
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(iterationDatesNode(42, "s", `\P\Iteration\s`, iterationDatesStart, iterationDatesFinish), nil)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*iterationDatesNode(42, "s", `\P\Iteration\s`, "2026-02-02T00:00:00Z", iterationDatesFinish)}, nil)
	resp := iterationTestUpdate(t, r, stored, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "2026-02-02T00:00:00Z", state.StartDate.ValueString())
}

func TestIterationResource_Update_UnchangedDatesAreNotSent(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationDatesStored(iterationDatesStart, iterationDatesFinish)
	plan := stored
	plan.Name = types.StringValue("renamed")
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.UpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Nil(t, a.PostedNode.Attributes, "a rename alone must not touch the dates")
			return iterationDatesNode(42, "renamed", `\P\Iteration\renamed`, iterationDatesStart, iterationDatesFinish), nil
		},
	)
	resp := iterationTestUpdate(t, r, stored, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIterationResource_Read_ReportsDatesChangedOutsideTerraform(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationDatesStored(iterationDatesStart, iterationDatesFinish)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*iterationDatesNode(42, "s", `\P\Iteration\s`, "2026-03-02T00:00:00Z", "")}, nil)
	resp := iterationTestRead(t, r, stored)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "2026-03-02T00:00:00Z", state.StartDate.ValueString())
	assert.True(t, state.FinishDate.IsNull(), "a date cleared outside Terraform reads back as null")
}

func TestIterationResource_Import_ReadsDates(t *testing.T) {
	r, mock := iterationTestResource(t)
	mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(iterationDatesNode(9, "Sprint", `\P\Iteration\Sprint`, iterationDatesStart, iterationDatesFinish), nil)
	resp := iterationTestImport(t, r, iterationTestProjectID+"/Sprint")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, iterationDatesStart, state.StartDate.ValueString())
	assert.Equal(t, iterationDatesFinish, state.FinishDate.ValueString())
}

func iterationDatesValidate(t *testing.T, start, finish string) *resource.ValidateConfigResponse {
	t.Helper()
	m := iterationTestNullModel()
	m.ProjectID = types.StringValue(iterationTestProjectID)
	m.Name = types.StringValue("s")
	if start != "" {
		m.StartDate = types.StringValue(start)
	}
	if finish != "" {
		m.FinishDate = types.StringValue(finish)
	}
	s := iterationTestSchema(t)
	resp := &resource.ValidateConfigResponse{}
	NewIterationResource().(resource.ResourceWithValidateConfig).ValidateConfig(context.Background(),
		resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: iterationTestRaw(t, m)}}, resp)
	return resp
}

func TestIterationResource_ValidateConfig_FinishBeforeStartIsRejected(t *testing.T) {
	assert.False(t, iterationDatesValidate(t, iterationDatesStart, iterationDatesFinish).Diagnostics.HasError())
	assert.False(t, iterationDatesValidate(t, iterationDatesStart, iterationDatesStart).Diagnostics.HasError(), "same day is allowed")
	assert.False(t, iterationDatesValidate(t, iterationDatesStart, "").Diagnostics.HasError())
	assert.False(t, iterationDatesValidate(t, "", iterationDatesFinish).Diagnostics.HasError())
	assert.True(t, iterationDatesValidate(t, iterationDatesFinish, iterationDatesStart).Diagnostics.HasError())
}
