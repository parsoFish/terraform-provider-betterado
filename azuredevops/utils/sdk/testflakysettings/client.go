// Package testflakysettings is a small client for the project test-results
// settings route (GET and PATCH {project}/_apis/testresults/settings), served by
// the test results service (vstmr). The vendored SDK has no method for it.
package testflakysettings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// ResourceAreaID is the resource area of the test results service (area "testresults").
const ResourceAreaID = "c83eaf52-edf3-4034-ae11-17d38f25404c"

// settingsLocationID is the resource location of the settings route.
const settingsLocationID = "7319952e-e5a9-4e19-a006-84f3be8b7c68"

// settingsAPIVersion is the preview version the route is served at.
const settingsAPIVersion = "7.1-preview.3"

// FlakyDetectionTypeSystem and FlakyDetectionTypeCustom are the values the service
// reports and accepts for FlakyDetection.FlakyDetectionType.
const (
	FlakyDetectionTypeSystem = "system"
	FlakyDetectionTypeCustom = "custom"
)

// FlakyDetectionPipelines says which pipelines take part in flaky detection.
type FlakyDetectionPipelines struct {
	// Definition ids of the pipelines allowed when IsAllPipelinesAllowed is false.
	AllowedPipelines      *[]int `json:"allowedPipelines,omitempty"`
	IsAllPipelinesAllowed *bool  `json:"isAllPipelinesAllowed,omitempty"`
}

// FlakyDetection configures how flaky tests are detected.
type FlakyDetection struct {
	FlakyDetectionPipelines *FlakyDetectionPipelines `json:"flakyDetectionPipelines,omitempty"`
	FlakyDetectionType      *string                  `json:"flakyDetectionType,omitempty"`
}

// FlakySettings are the project's flaky-test settings.
type FlakySettings struct {
	AdvancedSystemDetectionMode *string         `json:"advancedSystemDetectionMode,omitempty"`
	FlakyDetection              *FlakyDetection `json:"flakyDetection,omitempty"`
	FlakyInSummaryReport        *bool           `json:"flakyInSummaryReport,omitempty"`
	IsFlakyBugCreated           *bool           `json:"isFlakyBugCreated,omitempty"`
	ManualMarkUnmarkFlaky       *bool           `json:"manualMarkUnmarkFlaky,omitempty"`
	// ClearIsFlakyBugCreated sends an explicit null for IsFlakyBugCreated, which the
	// service reports as null until someone sets it. It is not part of the service's
	// model and applies to a write only.
	ClearIsFlakyBugCreated bool `json:"-"`
}

// MarshalJSON writes the settings, with isFlakyBugCreated as an explicit null when
// ClearIsFlakyBugCreated is set and the value itself is not.
func (s FlakySettings) MarshalJSON() ([]byte, error) {
	type plain FlakySettings
	if !s.ClearIsFlakyBugCreated || s.IsFlakyBugCreated != nil {
		return json.Marshal(plain(s))
	}
	return json.Marshal(struct {
		plain
		IsFlakyBugCreated *bool `json:"isFlakyBugCreated"`
	}{plain: plain(s)})
}

// ResultsSettings is the body of the settings route, for both the read and the update.
type ResultsSettings struct {
	FlakySettings *FlakySettings `json:"flakySettings,omitempty"`
}

type Client interface {
	// GetFlakySettings returns the flaky-test settings of a project (id or name).
	GetFlakySettings(ctx context.Context, project string) (*FlakySettings, error)
	// UpdateFlakySettings PATCHes the given flaky-test settings and returns what the
	// service answers.
	UpdateFlakySettings(ctx context.Context, project string, settings *FlakySettings) (*FlakySettings, error)
}

// ClientImpl resolves the host of the test results service lazily, on the first
// call, so that provider configuration never depends on that host being reachable.
type ClientImpl struct {
	resolve func(ctx context.Context) (*azuredevops.Client, error)
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{resolve: func(ctx context.Context) (*azuredevops.Client, error) {
		areaID, err := uuid.Parse(ResourceAreaID)
		if err != nil {
			return nil, fmt.Errorf("parsing the test results resource area id: %w", err)
		}
		return connection.GetClientByResourceAreaId(ctx, areaID)
	}}
}

func (client *ClientImpl) send(ctx context.Context, method, project string, body []byte) (*ResultsSettings, error) {
	if project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "project"}
	}
	sdk, err := client.resolve(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolving the test results service: %w", err)
	}
	locationID, err := uuid.Parse(settingsLocationID)
	if err != nil {
		return nil, fmt.Errorf("parsing the test results settings location id: %w", err)
	}
	var reader io.Reader
	mediaType := ""
	if body != nil {
		reader = bytes.NewReader(body)
		mediaType = "application/json"
	}
	resp, err := sdk.Send(ctx, method, locationID, settingsAPIVersion, map[string]string{"project": project}, nil, reader, mediaType, "application/json", nil)
	if err != nil {
		return nil, err
	}
	var settings ResultsSettings
	if err := sdk.UnmarshalBody(resp, &settings); err != nil {
		return nil, err
	}
	return &settings, nil
}

func (client *ClientImpl) GetFlakySettings(ctx context.Context, project string) (*FlakySettings, error) {
	settings, err := client.send(ctx, http.MethodGet, project, nil)
	if err != nil {
		return nil, err
	}
	if settings.FlakySettings == nil {
		return nil, fmt.Errorf("the test results settings of project %q hold no flaky settings", project)
	}
	return settings.FlakySettings, nil
}

func (client *ClientImpl) UpdateFlakySettings(ctx context.Context, project string, settings *FlakySettings) (*FlakySettings, error) {
	if settings == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "settings"}
	}
	body, err := json.Marshal(ResultsSettings{FlakySettings: settings})
	if err != nil {
		return nil, fmt.Errorf("encoding the flaky settings: %w", err)
	}
	updated, err := client.send(ctx, http.MethodPatch, project, body)
	if err != nil {
		return nil, err
	}
	return updated.FlakySettings, nil
}
