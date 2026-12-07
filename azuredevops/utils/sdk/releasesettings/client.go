// Package releasesettings is a small client for the project release settings
// route (GET/PUT {project}/_apis/release/releasesettings). The vendored release
// SDK has the ReleaseSettings model but no method for the route.
package releasesettings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// releaseSettingsLocationID is the resource location of the release settings
// route (area "Release", resource "releasesettings").
const releaseSettingsLocationID = "c63c3718-7cfd-41e0-b89b-81c1ca143437"

// releaseSettingsAPIVersion is the preview version the route is served at.
const releaseSettingsAPIVersion = "7.1-preview.1"

type Client interface {
	// GetReleaseSettings returns the release retention and compliance settings
	// of a project.
	GetReleaseSettings(ctx context.Context, args GetReleaseSettingsArgs) (*release.ReleaseSettings, error)
	// UpdateReleaseSettings replaces the release retention and compliance
	// settings of a project and returns the stored settings.
	UpdateReleaseSettings(ctx context.Context, args UpdateReleaseSettingsArgs) (*release.ReleaseSettings, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient binds the client to the host that serves the release resource area
// (vsrm.dev.azure.com on Azure DevOps Services).
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	releaseHost, err := connection.GetClientByResourceAreaId(ctx, release.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *releaseHost}, nil
}

// Arguments for the GetReleaseSettings function.
type GetReleaseSettingsArgs struct {
	// (required) Project ID or project name.
	Project *string
}

// Arguments for the UpdateReleaseSettings function.
type UpdateReleaseSettingsArgs struct {
	// (required) The settings to store.
	ReleaseSettings *release.ReleaseSettings
	// (required) Project ID or project name.
	Project *string
}

func releaseSettingsRoute(project *string) (map[string]string, uuid.UUID, error) {
	if project == nil || *project == "" {
		return nil, uuid.Nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	locationID, err := uuid.Parse(releaseSettingsLocationID)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("parsing release settings location id: %w", err)
	}
	return map[string]string{"project": *project}, locationID, nil
}

func (client *ClientImpl) GetReleaseSettings(ctx context.Context, args GetReleaseSettingsArgs) (*release.ReleaseSettings, error) {
	routeValues, locationID, err := releaseSettingsRoute(args.Project)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, releaseSettingsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue release.ReleaseSettings
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

func (client *ClientImpl) UpdateReleaseSettings(ctx context.Context, args UpdateReleaseSettingsArgs) (*release.ReleaseSettings, error) {
	if args.ReleaseSettings == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ReleaseSettings"}
	}
	routeValues, locationID, err := releaseSettingsRoute(args.Project)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(args.ReleaseSettings)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodPut, locationID, releaseSettingsAPIVersion, routeValues, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue release.ReleaseSettings
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}
