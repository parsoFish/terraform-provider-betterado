// Package taskagentorgextras is a minimal client for the organisation-scope
// distributed task routes the vendored taskagent SDK has no method for: hosted
// parallelism limits, the task hub licence, task definitions (list, get,
// upload, delete), the maintenance definitions of an agent pool and the
// task group query.
package taskagentorgextras

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

const (
	resourceLimitsLocationID         = "1f1f0557-c445-42a6-b4a0-0df605a3a0f8"
	hubLicenseLocationID             = "f9f0f436-b8a1-4475-9041-1ccdbf8f0128"
	tasksLocationID                  = "60aac929-f0cd-4bc8-9ce4-6b30e8f1b1bd"
	maintenanceDefinitionsLocationID = "80572e16-58f0-4419-ac07-d19fde32195c"
	taskGroupsQueryLocationID        = "7abe49bc-6acb-41ca-ad17-9d738ba6601f"

	apiVersionPreview1 = "7.1-preview.1"
	apiVersionPreview3 = "7.1-preview.3"
	apiVersionQuery    = "7.2-preview.1"

	mediaJSON  = "application/json"
	mediaBytes = "application/octet-stream"
)

// ResourceLimit is one row of the organisation's parallelism limits. The
// vendored taskagent.ResourceLimit lacks quotaId, so the row is declared here.
type ResourceLimit struct {
	FailedToReachAllProviders *bool             `json:"failedToReachAllProviders,omitempty"`
	HostID                    *uuid.UUID        `json:"hostId,omitempty"`
	IsHosted                  *bool             `json:"isHosted,omitempty"`
	IsPremium                 *bool             `json:"isPremium,omitempty"`
	ParallelismTag            *string           `json:"parallelismTag,omitempty"`
	QuotaID                   *uuid.UUID        `json:"quotaId,omitempty"`
	ResourceLimitsData        map[string]string `json:"resourceLimitsData,omitempty"`
	TotalCount                *int              `json:"totalCount,omitempty"`
	TotalMinutes              *int              `json:"totalMinutes,omitempty"`
}

// TaskGroupQuery selects task groups by id or by name.
type TaskGroupQuery struct {
	IDs   []uuid.UUID `json:"ids,omitempty"`
	Names []string    `json:"names,omitempty"`
}

// Client reads and writes the organisation-scope distributed task objects.
type Client interface {
	// GetResourceLimits lists the parallelism limits of the organisation.
	GetResourceLimits(ctx context.Context) ([]ResourceLimit, error)
	// GetHubLicense returns the licence details of the named hub ("build", "release").
	GetHubLicense(ctx context.Context, hubName string) (*taskagent.TaskHubLicenseDetails, error)
	// UpdateHubLicense replaces the licence details of the named hub and returns
	// what the service answered.
	UpdateHubLicense(ctx context.Context, hubName string, details taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error)
	// ListTaskDefinitions returns every version of the task definition.
	ListTaskDefinitions(ctx context.Context, taskID uuid.UUID) ([]taskagent.TaskDefinition, error)
	// GetTaskDefinition returns one version ("major.minor.patch") of a task definition.
	GetTaskDefinition(ctx context.Context, taskID uuid.UUID, version string) (*taskagent.TaskDefinition, error)
	// UploadTaskDefinition uploads a task package (zip). The returned definition
	// is nil when the service answers with an empty body.
	UploadTaskDefinition(ctx context.Context, taskID uuid.UUID, pkg []byte, overwrite bool) (*taskagent.TaskDefinition, error)
	// DeleteTaskDefinition deletes one version of a task definition.
	DeleteTaskDefinition(ctx context.Context, taskID uuid.UUID, version string) error
	// QueryTaskGroups lists the task groups of a project that match the query.
	QueryTaskGroups(ctx context.Context, project string, query TaskGroupQuery) ([]taskagent.TaskGroup, error)
	// GetMaintenanceDefinitions lists the maintenance definitions of an agent pool.
	GetMaintenanceDefinitions(ctx context.Context, poolID int) ([]taskagent.TaskAgentPoolMaintenanceDefinition, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func (c *ClientImpl) GetResourceLimits(ctx context.Context) ([]ResourceLimit, error) {
	resp, err := c.send(ctx, http.MethodGet, resourceLimitsLocationID, apiVersionPreview1, nil, nil, nil, "")
	if err != nil {
		return nil, err
	}
	var limits []ResourceLimit
	if err := c.Client.UnmarshalCollectionBody(resp, &limits); err != nil {
		return nil, fmt.Errorf("decoding resource limits: %w", err)
	}
	return limits, nil
}

func (c *ClientImpl) GetHubLicense(ctx context.Context, hubName string) (*taskagent.TaskHubLicenseDetails, error) {
	if hubName == "" {
		return nil, errors.New("hubName must not be empty")
	}
	resp, err := c.send(ctx, http.MethodGet, hubLicenseLocationID, apiVersionPreview3, map[string]string{"hubName": hubName}, nil, nil, "")
	if err != nil {
		return nil, err
	}
	var details taskagent.TaskHubLicenseDetails
	if err := c.Client.UnmarshalBody(resp, &details); err != nil {
		return nil, fmt.Errorf("decoding hub licence %q: %w", hubName, err)
	}
	return &details, nil
}

func (c *ClientImpl) UpdateHubLicense(ctx context.Context, hubName string, details taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
	if hubName == "" {
		return nil, errors.New("hubName must not be empty")
	}
	body, err := json.Marshal(details)
	if err != nil {
		return nil, fmt.Errorf("encoding hub licence %q: %w", hubName, err)
	}
	resp, err := c.send(ctx, http.MethodPut, hubLicenseLocationID, apiVersionPreview3, map[string]string{"hubName": hubName}, nil, bytes.NewReader(body), mediaJSON)
	if err != nil {
		return nil, err
	}
	var updated taskagent.TaskHubLicenseDetails
	if err := c.Client.UnmarshalBody(resp, &updated); err != nil {
		return nil, fmt.Errorf("decoding hub licence %q: %w", hubName, err)
	}
	return &updated, nil
}

func (c *ClientImpl) ListTaskDefinitions(ctx context.Context, taskID uuid.UUID) ([]taskagent.TaskDefinition, error) {
	resp, err := c.send(ctx, http.MethodGet, tasksLocationID, apiVersionPreview1, map[string]string{"taskId": taskID.String()}, nil, nil, "")
	if err != nil {
		return nil, err
	}
	var defs []taskagent.TaskDefinition
	if err := c.Client.UnmarshalCollectionBody(resp, &defs); err != nil {
		return nil, fmt.Errorf("decoding task definitions of %s: %w", taskID, err)
	}
	return defs, nil
}

func (c *ClientImpl) GetTaskDefinition(ctx context.Context, taskID uuid.UUID, version string) (*taskagent.TaskDefinition, error) {
	if version == "" {
		return nil, errors.New("version must not be empty")
	}
	resp, err := c.send(ctx, http.MethodGet, tasksLocationID, apiVersionPreview1, taskRoute(taskID, version), nil, nil, "")
	if err != nil {
		return nil, err
	}
	var def taskagent.TaskDefinition
	if err := c.Client.UnmarshalBody(resp, &def); err != nil {
		return nil, fmt.Errorf("decoding task definition %s %s: %w", taskID, version, err)
	}
	return &def, nil
}

func (c *ClientImpl) UploadTaskDefinition(ctx context.Context, taskID uuid.UUID, pkg []byte, overwrite bool) (*taskagent.TaskDefinition, error) {
	if len(pkg) == 0 {
		return nil, errors.New("task package must not be empty")
	}
	query := url.Values{"overwrite": []string{strconv.FormatBool(overwrite)}}
	resp, err := c.send(ctx, http.MethodPut, tasksLocationID, apiVersionPreview1, map[string]string{"taskId": taskID.String()}, query, bytes.NewReader(pkg), mediaBytes)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the task upload response: %w", err)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, nil
	}
	var def taskagent.TaskDefinition
	if err := json.Unmarshal(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")), &def); err != nil {
		return nil, fmt.Errorf("decoding the task upload response: %w", err)
	}
	return &def, nil
}

func (c *ClientImpl) DeleteTaskDefinition(ctx context.Context, taskID uuid.UUID, version string) error {
	if version == "" {
		return errors.New("version must not be empty")
	}
	resp, err := c.send(ctx, http.MethodDelete, tasksLocationID, apiVersionPreview1, taskRoute(taskID, version), nil, nil, "")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (c *ClientImpl) GetMaintenanceDefinitions(ctx context.Context, poolID int) ([]taskagent.TaskAgentPoolMaintenanceDefinition, error) {
	resp, err := c.send(ctx, http.MethodGet, maintenanceDefinitionsLocationID, apiVersionPreview1, map[string]string{"poolId": strconv.Itoa(poolID)}, nil, nil, "")
	if err != nil {
		return nil, err
	}
	var defs []taskagent.TaskAgentPoolMaintenanceDefinition
	if err := c.Client.UnmarshalCollectionBody(resp, &defs); err != nil {
		return nil, fmt.Errorf("decoding maintenance definitions of pool %d: %w", poolID, err)
	}
	return defs, nil
}

func (c *ClientImpl) QueryTaskGroups(ctx context.Context, project string, query TaskGroupQuery) ([]taskagent.TaskGroup, error) {
	if project == "" {
		return nil, errors.New("project must not be empty")
	}
	body, err := json.Marshal(query)
	if err != nil {
		return nil, fmt.Errorf("encoding the task group query: %w", err)
	}
	resp, err := c.send(ctx, http.MethodPost, taskGroupsQueryLocationID, apiVersionQuery, map[string]string{"project": project}, nil, bytes.NewReader(body), mediaJSON)
	if err != nil {
		return nil, err
	}
	var groups []taskagent.TaskGroup
	if err := c.Client.UnmarshalCollectionBody(resp, &groups); err != nil {
		return nil, fmt.Errorf("decoding the task group query result of project %s: %w", project, err)
	}
	return groups, nil
}

// send issues one request; media is the request body's content type ("" for none).
func (c *ClientImpl) send(ctx context.Context, method, locationID, apiVersion string, route map[string]string, query url.Values, body io.Reader, media string) (*http.Response, error) {
	loc, err := uuid.Parse(locationID)
	if err != nil {
		return nil, fmt.Errorf("invalid location id %q: %w", locationID, err)
	}
	return c.Client.Send(ctx, method, loc, apiVersion, route, query, body, media, mediaJSON, nil)
}

func taskRoute(taskID uuid.UUID, version string) map[string]string {
	return map[string]string{"taskId": taskID.String(), "versionString": version}
}

// IsNotFound reports whether err is the SDK's wrapped 404, which the SDK
// returns by value or by pointer depending on whether the body was empty.
func IsNotFound(err error) bool {
	var status *int
	switch e := err.(type) {
	case azuredevops.WrappedError:
		status = e.StatusCode
	case *azuredevops.WrappedError:
		status = e.StatusCode
	}
	return status != nil && *status == http.StatusNotFound
}
