// Package reportingchart is a small client for the Reporting chart
// configuration route (`{project}/_apis/Reporting/ChartConfiguration/{id}`),
// which the vendored SDK has no package for. The route is served as a preview
// only (released version 0.0), so every call asks for 7.1-preview.1.
package reportingchart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	apiVersion = "7.1-preview.1"
	// area "Reporting", resource "ChartConfiguration".
	chartConfigurationLocationID = "50fbd84e-398e-41da-8688-9a3a7b0e602b"
)

// ErrChartNotFound is returned by Get when the service answers 200 without a
// chart.
var ErrChartNotFound = errors.New("the service returned no chart configuration")

// ChartConfiguration is a saved chart: where it belongs (scope and group key),
// what it is called, its type and how its data is transformed. The service
// names the identifier chartId.
type ChartConfiguration struct {
	ID               *uuid.UUID        `json:"chartId,omitempty"`
	Scope            *string           `json:"scope,omitempty"`
	GroupKey         *string           `json:"groupKey,omitempty"`
	Title            *string           `json:"title,omitempty"`
	ChartType        *string           `json:"chartType,omitempty"`
	TransformOptions *TransformOptions `json:"transformOptions,omitempty"`
}

// TransformOptions say how the data behind a chart is filtered, grouped,
// ordered and measured. The service fills the fields it does not need with
// empty strings.
type TransformOptions struct {
	// The identifier of the stored transform; an update has to carry the one
	// the chart already has.
	TransformID *string `json:"transformId,omitempty"`
	// For a work item query chart, the ID of the query.
	Filter       *string  `json:"filter,omitempty"`
	GroupBy      *string  `json:"groupBy,omitempty"`
	Series       *string  `json:"series,omitempty"`
	HistoryRange *string  `json:"historyRange,omitempty"`
	OrderBy      *OrderBy `json:"orderBy,omitempty"`
	Measure      *Measure `json:"measure,omitempty"`
}

// OrderBy is the ordering of the groups of a chart.
type OrderBy struct {
	Direction    *string `json:"direction,omitempty"`
	PropertyName *string `json:"propertyName,omitempty"`
}

// Measure is what a chart counts or aggregates.
type Measure struct {
	Aggregation  *string `json:"aggregation,omitempty"`
	PropertyName *string `json:"propertyName,omitempty"`
}

// Client reads and writes chart configurations.
type Client interface {
	// GetChartConfiguration returns the chart with the ID, or an error the
	// service answered (404 for a chart that does not exist).
	GetChartConfiguration(ctx context.Context, args GetArgs) (*ChartConfiguration, error)
	// CreateChartConfiguration saves a new chart and returns it as the service stored it.
	CreateChartConfiguration(ctx context.Context, args WriteArgs) (*ChartConfiguration, error)
	// UpdateChartConfiguration replaces the chart with the ID and returns it as stored.
	UpdateChartConfiguration(ctx context.Context, args WriteArgs) (*ChartConfiguration, error)
	// DeleteChartConfiguration deletes the chart with the ID.
	DeleteChartConfiguration(ctx context.Context, args GetArgs) error
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// GetArgs names one chart.
type GetArgs struct {
	// (required) The project ID or name.
	Project *string
	// (required) The chart ID.
	ID *uuid.UUID
}

// WriteArgs carries a chart to save.
type WriteArgs struct {
	// (required) The project ID or name.
	Project *string
	// (required) The chart. Update needs its ID.
	Chart *ChartConfiguration
}

func (a GetArgs) route() (map[string]string, error) {
	if a.Project == nil || strings.TrimSpace(*a.Project) == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if a.ID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ID"}
	}
	return map[string]string{"project": *a.Project, "id": a.ID.String()}, nil
}

func (a WriteArgs) validate() error {
	if a.Project == nil || strings.TrimSpace(*a.Project) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if a.Chart == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.Chart"}
	}
	return nil
}

func (client *ClientImpl) send(ctx context.Context, method string, route map[string]string, body []byte) (*http.Response, error) {
	locationID, err := uuid.Parse(chartConfigurationLocationID)
	if err != nil {
		return nil, fmt.Errorf("parsing the chart configuration location id: %w", err)
	}
	var reader *bytes.Reader
	mediaType := ""
	if body != nil {
		reader = bytes.NewReader(body)
		mediaType = "application/json"
	}
	if reader == nil {
		return client.Client.Send(ctx, method, locationID, apiVersion, route, nil, nil, mediaType, "application/json", nil)
	}
	return client.Client.Send(ctx, method, locationID, apiVersion, route, nil, reader, mediaType, "application/json", nil)
}

func (client *ClientImpl) GetChartConfiguration(ctx context.Context, args GetArgs) (*ChartConfiguration, error) {
	route, err := args.route()
	if err != nil {
		return nil, err
	}
	resp, err := client.send(ctx, http.MethodGet, route, nil)
	if err != nil {
		return nil, err
	}
	return decodeChart(client, resp)
}

func (client *ClientImpl) CreateChartConfiguration(ctx context.Context, args WriteArgs) (*ChartConfiguration, error) {
	if err := args.validate(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(args.Chart)
	if err != nil {
		return nil, fmt.Errorf("encoding the chart configuration: %w", err)
	}
	resp, err := client.send(ctx, http.MethodPost, map[string]string{"project": *args.Project}, body)
	if err != nil {
		return nil, err
	}
	return decodeChart(client, resp)
}

func (client *ClientImpl) UpdateChartConfiguration(ctx context.Context, args WriteArgs) (*ChartConfiguration, error) {
	if err := args.validate(); err != nil {
		return nil, err
	}
	if args.Chart.ID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Chart.ID"}
	}
	body, err := json.Marshal(args.Chart)
	if err != nil {
		return nil, fmt.Errorf("encoding the chart configuration: %w", err)
	}
	resp, err := client.send(ctx, http.MethodPut, map[string]string{"project": *args.Project, "id": args.Chart.ID.String()}, body)
	if err != nil {
		return nil, err
	}
	return decodeChart(client, resp)
}

func (client *ClientImpl) DeleteChartConfiguration(ctx context.Context, args GetArgs) error {
	route, err := args.route()
	if err != nil {
		return err
	}
	_, err = client.send(ctx, http.MethodDelete, route, nil)
	return err
}

func decodeChart(client *ClientImpl, resp *http.Response) (*ChartConfiguration, error) {
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the chart configuration response: %w", err)
	}
	var wrapper struct {
		ChartConfiguration *ChartConfiguration `json:"chartConfiguration"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, fmt.Errorf("decoding the chart configuration response %q: %w", raw, err)
	}
	chart := ChartConfiguration{}
	if wrapper.ChartConfiguration != nil {
		chart = *wrapper.ChartConfiguration
	} else if err := json.Unmarshal(raw, &chart); err != nil {
		return nil, fmt.Errorf("decoding the chart configuration response %q: %w", raw, err)
	}
	if chart.ID == nil {
		return nil, fmt.Errorf("%w: %s", ErrChartNotFound, raw)
	}
	return &chart, nil
}
