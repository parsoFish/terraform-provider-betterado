//go:build all || taskagent_library_reads

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func taskGroupRevisionsListConfig(t *testing.T, taskGroupID string) tfsdk.Config {
	t.Helper()
	return taskAgentLibraryConfig(t, NewTaskGroupRevisionsDataSource(), map[string]tftypes.Value{
		"project_id":    taskAgentLibraryString(taskAgentLibraryTestProjectID),
		"task_group_id": taskAgentLibraryString(taskGroupID),
	})
}

func TestTaskGroupRevisionsDataSource_Read_listsTheHistoryOldestFirst(t *testing.T) {
	taskGroupID := uuid.New()
	changed := azuredevops.Time{Time: time.Date(2026, 12, 4, 14, 48, 0, 583000000, time.UTC)}
	update, add := taskagent.AuditActionValues.Update, taskagent.AuditActionValues.Add
	fake := &taskAgentLibraryFake{t: t, listTaskGroupRevisions: func(args *taskagentlibrary.ListTaskGroupRevisionsArgs) (*[]taskagent.TaskGroupRevision, error) {
		assert.Equal(t, taskAgentLibraryTestProjectID, *args.Project)
		assert.Equal(t, taskGroupID, *args.TaskGroupID)
		return &[]taskagent.TaskGroupRevision{
			{Revision: converter.Int(2), MajorVersion: converter.Int(1), ChangeType: &update, Comment: converter.String("tightened the timeout"), FileId: converter.Int(9), ChangedDate: &changed, ChangedBy: &webapi.IdentityRef{DisplayName: converter.String("Ann")}},
			{Revision: converter.Int(1), MajorVersion: converter.Int(1), ChangeType: &add},
		}, nil
	}}
	ds := &TaskGroupRevisionsDataSource{client: taskAgentLibraryClient(fake)}

	resp := taskAgentLibraryRead(t, ds, taskGroupRevisionsListConfig(t, taskGroupID.String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model taskGroupRevisionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())

	assert.Equal(t, taskAgentLibraryTestProjectID+"/"+taskGroupID.String(), model.ID.ValueString())
	require.Len(t, model.Revisions, 2)
	first, second := model.Revisions[0], model.Revisions[1]
	assert.Equal(t, int64(1), first.Revision.ValueInt64(), "oldest first")
	assert.Equal(t, "add", first.ChangeType.ValueString())
	assert.Equal(t, "", first.Comment.ValueString(), "no comment reads as empty")
	assert.Equal(t, "", first.ChangedBy.ValueString())
	assert.Equal(t, int64(2), second.Revision.ValueInt64())
	assert.Equal(t, "update", second.ChangeType.ValueString())
	assert.Equal(t, "tightened the timeout", second.Comment.ValueString())
	assert.Equal(t, "Ann", second.ChangedBy.ValueString())
	assert.Equal(t, "2026-12-04T14:48:00.583Z", second.ChangedDate.ValueString())
	assert.Equal(t, int64(9), second.FileID.ValueInt64())
	assert.Equal(t, int64(1), second.MajorVersion.ValueInt64())
}

func TestTaskGroupRevisionsDataSource_Read_noHistoryIsAnEmptyList(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listTaskGroupRevisions: func(*taskagentlibrary.ListTaskGroupRevisionsArgs) (*[]taskagent.TaskGroupRevision, error) {
		return &[]taskagent.TaskGroupRevision{}, nil
	}}
	ds := &TaskGroupRevisionsDataSource{client: taskAgentLibraryClient(fake)}
	resp := taskAgentLibraryRead(t, ds, taskGroupRevisionsListConfig(t, uuid.NewString()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model taskGroupRevisionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.Revisions)
	assert.Empty(t, model.Revisions)
}

func TestTaskGroupRevisionsDataSource_Read_apiErrorIsReported(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listTaskGroupRevisions: func(*taskagentlibrary.ListTaskGroupRevisionsArgs) (*[]taskagent.TaskGroupRevision, error) {
		return nil, errors.New("boom")
	}}
	ds := &TaskGroupRevisionsDataSource{client: taskAgentLibraryClient(fake)}
	resp := taskAgentLibraryRead(t, ds, taskGroupRevisionsListConfig(t, uuid.NewString()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestTaskGroupRevisionsDataSource_Schema_validators(t *testing.T) {
	ds := NewTaskGroupRevisionsDataSource()
	for _, attr := range []string{"project_id", "task_group_id"} {
		bad := taskAgentLibraryConfig(t, ds, map[string]tftypes.Value{attr: taskAgentLibraryString("not-a-uuid")})
		assert.True(t, taskAgentLibraryValidateAttribute(t, ds, bad, attr).HasError(), "%s must be a UUID", attr)
		good := taskAgentLibraryConfig(t, ds, map[string]tftypes.Value{attr: taskAgentLibraryString(uuid.NewString())})
		assert.False(t, taskAgentLibraryValidateAttribute(t, ds, good, attr).HasError())
	}
}
