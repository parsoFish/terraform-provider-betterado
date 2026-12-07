// Package releaseorgsettings holds the organisation-wide release pipeline
// settings route (orgPipelineReleaseSettings), which the vendored release SDK
// carries the models for but no client methods.
package releaseorgsettings

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

const (
	orgPipelineReleaseSettingsLocationID = "d156c759-ca4e-492b-90d4-db03971796ea"
	orgPipelineReleaseSettingsAPIVersion = "7.1"
)

// Client reads and writes the organisation's release pipeline settings.
type Client interface {
	GetOrgPipelineReleaseSettings(ctx context.Context) (*release.OrgPipelineReleaseSettings, error)
	UpdateOrgPipelineReleaseSettings(ctx context.Context, args UpdateOrgPipelineReleaseSettingsArgs) (*release.OrgPipelineReleaseSettings, error)
}

// ClientImpl talks to the release resource area host (vsrm).
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client bound to the host that serves the release
// resource area (vsrm.dev.azure.com on Azure DevOps Services).
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	releaseHost, err := connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *releaseHost}, nil
}

// GetOrgPipelineReleaseSettings reads the organisation's release pipeline settings.
func (client *ClientImpl) GetOrgPipelineReleaseSettings(ctx context.Context) (*release.OrgPipelineReleaseSettings, error) {
	locationID, err := uuid.Parse(orgPipelineReleaseSettingsLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, orgPipelineReleaseSettingsAPIVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue release.OrgPipelineReleaseSettings
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// UpdateOrgPipelineReleaseSettingsArgs are the arguments of UpdateOrgPipelineReleaseSettings.
type UpdateOrgPipelineReleaseSettingsArgs struct {
	// (required) The settings to change.
	NewSettings *release.OrgPipelineReleaseSettingsUpdateParameters
}

// UpdateOrgPipelineReleaseSettings changes the organisation's release pipeline
// settings and returns what the service reports after the change.
func (client *ClientImpl) UpdateOrgPipelineReleaseSettings(ctx context.Context, args UpdateOrgPipelineReleaseSettingsArgs) (*release.OrgPipelineReleaseSettings, error) {
	if args.NewSettings == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.NewSettings"}
	}
	body, err := json.Marshal(*args.NewSettings)
	if err != nil {
		return nil, err
	}
	locationID, err := uuid.Parse(orgPipelineReleaseSettingsLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodPatch, locationID, orgPipelineReleaseSettingsAPIVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue release.OrgPipelineReleaseSettings
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}
