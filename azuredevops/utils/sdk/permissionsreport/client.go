// Package permissionsreport is a minimal client for the permissions report
// routes (GET _apis/PermissionsReport and GET _apis/PermissionsReport/{id}),
// which the vendored SDK has no client for. Only the list and the get are
// covered: creating a report and downloading it are job requests.
package permissionsreport

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	locationID = "4599291a-3810-4a31-ab22-5c4211cfaf05"
	apiVersion = "7.1-preview.1"
)

// Report is one permissions report. Times are the service's ISO 8601 strings.
type Report struct {
	ID                          *uuid.UUID `json:"id,omitempty"`
	ReportName                  *string    `json:"reportName,omitempty"`
	ReportStatus                *string    `json:"reportStatus,omitempty"`
	ReportStatusLastUpdatedTime *string    `json:"reportStatusLastUpdatedTime,omitempty"`
	RequestedTime               *string    `json:"requestedTime,omitempty"`
	Requestor                   *string    `json:"requestor,omitempty"`
	Error                       *string    `json:"error,omitempty"`
}

// Client reads the permissions reports of the organisation.
type Client interface {
	// ListPermissionsReports returns every permissions report.
	ListPermissionsReports(ctx context.Context) ([]Report, error)
	// GetPermissionsReport returns one report by id.
	GetPermissionsReport(ctx context.Context, id uuid.UUID) (*Report, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// ListPermissionsReports implements Client.
func (c *ClientImpl) ListPermissionsReports(ctx context.Context) ([]Report, error) {
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(locationID), apiVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var reports []Report
	if err := c.Client.UnmarshalCollectionBody(resp, &reports); err != nil {
		return nil, fmt.Errorf("decoding the permissions reports: %w", err)
	}
	return reports, nil
}

// GetPermissionsReport implements Client.
func (c *ClientImpl) GetPermissionsReport(ctx context.Context, id uuid.UUID) (*Report, error) {
	routeValues := map[string]string{"id": id.String()}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(locationID), apiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var report Report
	if err := c.Client.UnmarshalBody(resp, &report); err != nil {
		return nil, fmt.Errorf("decoding the permissions report: %w", err)
	}
	return &report, nil
}
