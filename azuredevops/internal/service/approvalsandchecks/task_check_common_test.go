//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/require"
)

// taskCheckFakeAPI is an in-memory check service whose reads can lag behind its writes.
type taskCheckFakeAPI struct {
	// The embedded interface satisfies the rest of the client; only the four check methods are used.
	pipelineschecksextras.Client

	// writeResponse is returned by Add/Update; nil means "return the written configuration".
	writeResponse func(written *pipelineschecksextras.CheckConfiguration) *pipelineschecksextras.CheckConfiguration
	// readQueue is consumed one entry per Get; once empty, stored is returned.
	readQueue []readResult
	stored    *pipelineschecksextras.CheckConfiguration
	// staleForever makes every read answer not-found, however much was written.
	staleForever bool
	gets         int
	writes       int
	deleted      []int
	deleteErr    error
}

type readResult struct {
	check *pipelineschecksextras.CheckConfiguration
	err   error
}

func taskCheckFakeNotFound() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func (f *taskCheckFakeAPI) AddCheckConfiguration(_ context.Context, a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
	f.writes++
	id := 41
	written := *a.Configuration
	written.Id = &id
	f.stored = &written
	if f.writeResponse != nil {
		return f.writeResponse(&written), nil
	}
	return &written, nil
}

func (f *taskCheckFakeAPI) UpdateCheckConfiguration(_ context.Context, a pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
	f.writes++
	written := *a.Configuration
	next := *written.Version + 1
	written.Version = &next
	f.stored = &written
	if f.writeResponse != nil {
		return f.writeResponse(&written), nil
	}
	return &written, nil
}

func (f *taskCheckFakeAPI) GetCheckConfiguration(_ context.Context, _ pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
	f.gets++
	if len(f.readQueue) > 0 {
		next := f.readQueue[0]
		f.readQueue = f.readQueue[1:]
		return next.check, next.err
	}
	if f.stored == nil || f.staleForever {
		return nil, taskCheckFakeNotFound()
	}
	return f.stored, nil
}

func (f *taskCheckFakeAPI) DeleteCheckConfiguration(_ context.Context, a pipelineschecksextras.DeleteCheckConfigurationArgs) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, *a.Id)
	return nil
}

var taskCheckFastPoll = taskCheckPoller{timeout: 200 * time.Millisecond, interval: time.Millisecond}

func taskCheckTestConfiguration(t *testing.T) *pipelineschecksextras.CheckConfiguration {
	t.Helper()
	retry := int64(7)
	group := "vars"
	check, err := taskCheckBuildConfiguration(
		taskCheckEnvelope{TargetResourceID: "res-1", TargetResourceType: "endpoint", Timeout: 300, Version: 1},
		taskCheckSettings{
			DisplayName:         "gate",
			Definition:          taskCheckDefinitionRef{ID: "def-1", Name: "Task", Version: "1.2.3"},
			Inputs:              map[string]string{"a": "1", "b": "two"},
			RetryInterval:       &retry,
			LinkedVariableGroup: &group,
		},
	)
	require.NoError(t, err)
	return check
}

func TestTaskCheckBuildAndDecodeRoundTrip(t *testing.T) {
	check := taskCheckTestConfiguration(t)
	require.Equal(t, approvalAndCheckType.TaskCheck, check.Type)
	require.Equal(t, 300, *check.Timeout)
	require.Nil(t, check.Id, "a create carries no id")

	got, err := taskCheckDecodeSettings(check)
	require.NoError(t, err)
	require.Equal(t, "gate", got.DisplayName)
	require.Equal(t, taskCheckDefinitionRef{ID: "def-1", Name: "Task", Version: "1.2.3"}, got.Definition)
	require.Equal(t, map[string]string{"a": "1", "b": "two"}, got.Inputs)
	require.Equal(t, int64(7), *got.RetryInterval)
	require.Equal(t, "vars", *got.LinkedVariableGroup)
}

func TestTaskCheckBuildConfigurationDefaultsAndRejectsBadID(t *testing.T) {
	check, err := taskCheckBuildConfiguration(taskCheckEnvelope{TargetResourceID: "r", TargetResourceType: "endpoint"}, taskCheckSettings{})
	require.NoError(t, err)
	require.Equal(t, taskCheckDefaultTimeoutMinutes, *check.Timeout, "a zero timeout becomes the service default")
	settings, err := taskCheckDecodeSettings(check)
	require.NoError(t, err)
	require.Nil(t, settings.RetryInterval, "an unset retry interval is not sent")
	require.Nil(t, settings.LinkedVariableGroup)

	_, err = taskCheckBuildConfiguration(taskCheckEnvelope{ID: "not-a-number"}, taskCheckSettings{})
	require.Error(t, err)
}

func TestTaskCheckDecodeSettingsStringifiesNonStringInputs(t *testing.T) {
	check := &pipelineschecksextras.CheckConfiguration{Settings: map[string]interface{}{
		"displayName": "x",
		"inputs":      map[string]interface{}{"flag": true, "count": float64(3), "gone": nil, "text": "t"},
	}}
	got, err := taskCheckDecodeSettings(check)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"flag": "true", "count": "3", "text": "t"}, got.Inputs)

	_, err = taskCheckDecodeSettings(&pipelineschecksextras.CheckConfiguration{})
	require.Error(t, err, "a check without settings cannot be decoded")
}

func TestTaskCheckWriteUsesTheWriteResponseWithoutReading(t *testing.T) {
	api := &taskCheckFakeAPI{}
	got, err := taskCheckWrite(context.Background(), api, "proj", taskCheckTestConfiguration(t), taskCheckFastPoll)
	require.NoError(t, err)
	require.Equal(t, 41, *got.Id)
	require.Equal(t, 0, api.gets, "state is built from the write's own response, not a read")
}

// A write whose response lacks the settings must poll the read until the service returns them:
// the stale reads in between (404, then an object without settings) must not become state.
func TestTaskCheckWriteSurvivesStaleReads(t *testing.T) {
	id := 41
	api := &taskCheckFakeAPI{
		writeResponse: func(w *pipelineschecksextras.CheckConfiguration) *pipelineschecksextras.CheckConfiguration {
			return &pipelineschecksextras.CheckConfiguration{Id: w.Id}
		},
	}
	fresh := taskCheckTestConfiguration(t)
	fresh.Id = &id
	api.readQueue = []readResult{
		{err: taskCheckFakeNotFound()},
		{check: &pipelineschecksextras.CheckConfiguration{Id: &id}},
		{check: fresh},
	}
	got, err := taskCheckWrite(context.Background(), api, "proj", taskCheckTestConfiguration(t), taskCheckFastPoll)
	require.NoError(t, err)
	require.Equal(t, 3, api.gets)
	settings, err := taskCheckDecodeSettings(got)
	require.NoError(t, err)
	require.Equal(t, "gate", settings.DisplayName)
}

func TestTaskCheckWriteTimesOutWithAClearError(t *testing.T) {
	api := &taskCheckFakeAPI{
		writeResponse: func(w *pipelineschecksextras.CheckConfiguration) *pipelineschecksextras.CheckConfiguration {
			return &pipelineschecksextras.CheckConfiguration{Id: w.Id}
		},
		staleForever: true,
	}
	_, err := taskCheckWrite(context.Background(), api, "proj", taskCheckTestConfiguration(t), taskCheckFastPoll)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed out")
	require.Contains(t, err.Error(), "41")
}

func TestTaskCheckWriteStopsWhenTheContextEnds(t *testing.T) {
	api := &taskCheckFakeAPI{
		writeResponse: func(w *pipelineschecksextras.CheckConfiguration) *pipelineschecksextras.CheckConfiguration {
			return &pipelineschecksextras.CheckConfiguration{Id: w.Id}
		},
	}
	api.staleForever = true
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := taskCheckWrite(ctx, api, "proj", taskCheckTestConfiguration(t), taskCheckPoller{timeout: time.Minute, interval: time.Hour})
	require.ErrorIs(t, err, context.Canceled)
}

func TestTaskCheckWriteUpdateSendsTheID(t *testing.T) {
	api := &taskCheckFakeAPI{}
	check := taskCheckTestConfiguration(t)
	id := 41
	check.Id = &id
	got, err := taskCheckWrite(context.Background(), api, "proj", check, taskCheckFastPoll)
	require.NoError(t, err)
	require.Equal(t, 1, api.writes)
	require.Equal(t, 2, *got.Version, "the update's own response carries the incremented version")
}

func TestTaskCheckWriteReturnsServiceErrors(t *testing.T) {
	api := &errorAddAPI{}
	_, err := taskCheckWrite(context.Background(), api, "proj", taskCheckTestConfiguration(t), taskCheckFastPoll)
	require.ErrorContains(t, err, "scalability")
}

type errorAddAPI struct{ taskCheckFakeAPI }

func (e *errorAddAPI) AddCheckConfiguration(context.Context, pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
	return nil, errors.New("not compliant with our checks scalability limits")
}

func TestTaskCheckReadDistinguishesNotFoundFromFailure(t *testing.T) {
	api := &taskCheckFakeAPI{}
	_, notFound, err := taskCheckRead(context.Background(), api, "proj", 9)
	require.NoError(t, err)
	require.True(t, notFound)

	boom := errors.New("service unavailable")
	api.readQueue = []readResult{{err: boom}}
	_, notFound, err = taskCheckRead(context.Background(), api, "proj", 9)
	require.ErrorIs(t, err, boom)
	require.False(t, notFound, "a failure other than not-found is never treated as gone")
}

func TestTaskCheckDeleteToleratesGoneButNotFailure(t *testing.T) {
	api := &taskCheckFakeAPI{}
	require.NoError(t, taskCheckDelete(context.Background(), api, "proj", 5))
	require.Equal(t, []int{5}, api.deleted)

	api.deleteErr = taskCheckFakeNotFound()
	require.NoError(t, taskCheckDelete(context.Background(), api, "proj", 5))

	api.deleteErr = errors.New("forbidden")
	require.Error(t, taskCheckDelete(context.Background(), api, "proj", 5))
}

func TestTaskCheckReadForDataSource(t *testing.T) {
	ctx := context.Background()
	api := &taskCheckFakeAPI{}
	check := taskCheckTestConfiguration(t)
	id := 41
	check.Id = &id
	api.stored = check

	got, err := taskCheckReadForDataSource(ctx, api, "proj", "41", "", "a task check")
	require.NoError(t, err)
	require.Equal(t, 41, *got.Id)

	_, err = taskCheckReadForDataSource(ctx, api, "proj", "41", "DEF-1", "check one")
	require.NoError(t, err, "the definition id matches case-insensitively")

	_, err = taskCheckReadForDataSource(ctx, api, "proj", "41", "other-definition", "an Invoke Azure Function check")
	require.ErrorContains(t, err, "is not an Invoke Azure Function check")

	_, err = taskCheckReadForDataSource(ctx, api, "proj", "abc", "", "a task check")
	require.ErrorContains(t, err, "not an integer")

	api.stored = nil
	_, err = taskCheckReadForDataSource(ctx, api, "proj", "41", "", "a task check")
	require.ErrorContains(t, err, "does not exist")

	notTask := taskCheckTestConfiguration(t)
	notTask.Id = &id
	notTask.Type = approvalAndCheckType.ExclusiveLock
	api.stored = notTask
	_, err = taskCheckReadForDataSource(ctx, api, "proj", "41", "", "a task check")
	require.ErrorContains(t, err, "not a task check")
}

func TestTaskCheckListHelpers(t *testing.T) {
	require.Equal(t, "Acknowledged,New", taskCheckJoinSorted([]string{"New", "Acknowledged"}))
	require.Equal(t, []string{"Fired", "Resolved"}, taskCheckSplitList(" Fired ,Resolved,, "))
	require.Empty(t, taskCheckSplitList(""))
}
