// Package buildstagetimeline is a minimal client for the stage timeline routes of the build area
// (GET {project}/_apis/build/builds/{buildId}/Timeline[/{timelineId}]/stages/{stageName}), which
// the vendored build SDK has the model for (Timeline) but no client method, and which the service
// serves at API version 7.2-preview only.
package buildstagetimeline

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

const (
	// stageTimelineLocationID is the route without a timeline ID: the build's current timeline.
	stageTimelineLocationID = "1295822d-7281-4f15-b59f-fbe01981f8f1"
	// stageTimelineByIDLocationID is the route with a timeline ID.
	stageTimelineByIDLocationID = "e184da01-2d96-4573-afdf-025a7c296615"
	apiVersion                  = "7.2-preview.1"
)

// GetStageTimelineArgs are the arguments of GetStageTimeline.
type GetStageTimelineArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) The ID of the build.
	BuildID *int
	// (required) The reference name of the stage.
	StageName *string
	// (optional) The ID of the timeline. Without it the build's current timeline is read.
	TimelineID *uuid.UUID
	// (optional) Only records changed after this change ID.
	ChangeID *int
	// (optional) The ID of the orchestration plan.
	PlanID *uuid.UUID
}

// Client reads the timeline of one stage of a build.
type Client interface {
	GetStageTimeline(ctx context.Context, args GetStageTimelineArgs) (*build.Timeline, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// GetStageTimeline returns the timeline records of one stage of a build.
func (c *ClientImpl) GetStageTimeline(ctx context.Context, args GetStageTimelineArgs) (*build.Timeline, error) {
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if args.BuildID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.BuildID"}
	}
	if args.StageName == nil || *args.StageName == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.StageName"}
	}
	routeValues := map[string]string{
		"project":   *args.Project,
		"buildId":   strconv.Itoa(*args.BuildID),
		"stageName": *args.StageName,
	}
	location := stageTimelineLocationID
	if args.TimelineID != nil {
		routeValues["timelineId"] = args.TimelineID.String()
		location = stageTimelineByIDLocationID
	}
	query := url.Values{}
	if args.ChangeID != nil {
		query.Add("changeId", strconv.Itoa(*args.ChangeID))
	}
	if args.PlanID != nil {
		query.Add("planId", args.PlanID.String())
	}

	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(location), apiVersion, routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var timeline build.Timeline
	if err := c.Client.UnmarshalBody(resp, &timeline); err != nil {
		return nil, fmt.Errorf("decoding the stage timeline: %w", err)
	}
	return &timeline, nil
}
