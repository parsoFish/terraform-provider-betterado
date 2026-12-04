//go:build all || buildstagetimeline

package buildstagetimeline

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stageTimelineLocationsBody = `{"count":2,"value":[` +
	`{"id":"1295822d-7281-4f15-b59f-fbe01981f8f1","area":"build","resourceName":"stageTimeline","routeTemplate":"{project}/_apis/{area}/builds/{buildId}/Timeline/stages/{stageName}","resourceVersion":1,"minVersion":"7.2","maxVersion":"7.2","releasedVersion":"0.0"},` +
	`{"id":"e184da01-2d96-4573-afdf-025a7c296615","area":"build","resourceName":"stageTimeline","routeTemplate":"{project}/_apis/{area}/builds/{buildId}/Timeline/{timelineId}/stages/{stageName}","resourceVersion":1,"minVersion":"7.2","maxVersion":"7.2","releasedVersion":"0.0"}]}`

const stageTimelineBody = `{"id":"81613a78-e815-4add-b83d-f972ad2de6d3","changeId":11,"records":[` +
	`{"id":"96ac2280-8cb4-5df5-99de-dd2da759617d","type":"Stage","name":"Build","refName":"build","state":"completed","result":"succeeded","order":1}]}`

func stageTimelineServer(t *testing.T, status int, body string, gotPath, gotQuery, gotAccept *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(stageTimelineLocationsBody))
			return
		}
		*gotPath, *gotQuery, *gotAccept = r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGetStageTimeline_CurrentTimelineRoute(t *testing.T) {
	var path, query, accept string
	srv := stageTimelineServer(t, http.StatusOK, stageTimelineBody, &path, &query, &accept)
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))

	project, stage, build := "proj", "build", 129
	got, err := c.GetStageTimeline(context.Background(), GetStageTimelineArgs{Project: &project, BuildID: &build, StageName: &stage})
	require.NoError(t, err)
	assert.Equal(t, "/proj/_apis/build/builds/129/Timeline/stages/build", path)
	assert.Contains(t, accept, "api-version=7.2-preview.1")
	assert.Empty(t, query)
	require.NotNil(t, got.Records)
	require.Len(t, *got.Records, 1)
	assert.Equal(t, "build", *(*got.Records)[0].RefName)
	assert.Equal(t, 11, *got.ChangeId)
}

func TestGetStageTimeline_ExplicitTimelineRouteAndQuery(t *testing.T) {
	var path, query, accept string
	srv := stageTimelineServer(t, http.StatusOK, stageTimelineBody, &path, &query, &accept)
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))

	project, stage, build, change := "proj", "build", 129, 7
	timeline, plan := uuid.MustParse("81613a78-e815-4add-b83d-f972ad2de6d3"), uuid.MustParse("11111111-2222-3333-4444-555555555555")
	_, err := c.GetStageTimeline(context.Background(), GetStageTimelineArgs{
		Project: &project, BuildID: &build, StageName: &stage, TimelineID: &timeline, ChangeID: &change, PlanID: &plan,
	})
	require.NoError(t, err)
	assert.Equal(t, "/proj/_apis/build/builds/129/Timeline/81613a78-e815-4add-b83d-f972ad2de6d3/stages/build", path)
	assert.Contains(t, query, "changeId=7")
	assert.Contains(t, query, "planId=11111111-2222-3333-4444-555555555555")
}

func TestGetStageTimeline_RequiredArguments(t *testing.T) {
	c := &ClientImpl{}
	project, stage, build, empty := "proj", "build", 1, ""
	for name, args := range map[string]GetStageTimelineArgs{
		"no project":    {BuildID: &build, StageName: &stage},
		"empty stage":   {Project: &project, BuildID: &build, StageName: &empty},
		"no build id":   {Project: &project, StageName: &stage},
		"empty project": {Project: &empty, BuildID: &build, StageName: &stage},
	} {
		_, err := c.GetStageTimeline(context.Background(), args)
		require.Error(t, err, name)
	}
}

func TestGetStageTimeline_ErrorIsReturned(t *testing.T) {
	var path, query, accept string
	srv := stageTimelineServer(t, http.StatusNotFound, `{"message":"no such stage","typeKey":"TimelineNotFoundException"}`, &path, &query, &accept)
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))

	project, stage, build := "proj", "nope", 129
	_, err := c.GetStageTimeline(context.Background(), GetStageTimelineArgs{Project: &project, BuildID: &build, StageName: &stage})
	require.Error(t, err)
}
