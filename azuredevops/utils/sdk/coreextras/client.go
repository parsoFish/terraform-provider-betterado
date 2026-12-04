// Package coreextras holds the project-core routes the vendored core SDK does
// not carry: the project settings singleton (served read-only).
package coreextras

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	projectSettingsLocationID = "86fdef9d-7cf6-496e-8cc9-d1c6a682cd30"
	projectSettingsAPIVersion = "7.1-preview.1"
)

// Client is the extra core routes.
type Client interface {
	GetProjectSettings(ctx context.Context, args *GetProjectSettingsArgs) (*ProjectSettings, error)
}

// ClientImpl talks to the organization host.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client bound to the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// GetProjectSettingsArgs are the arguments of GetProjectSettings.
type GetProjectSettingsArgs struct {
	// Project is the project id or name.
	Project *string
}

// GetProjectSettings reads the project settings singleton.
func (client *ClientImpl) GetProjectSettings(ctx context.Context, args *GetProjectSettingsArgs) (*ProjectSettings, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues := map[string]string{"project": *args.Project}

	locationID, err := uuid.Parse(projectSettingsLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, projectSettingsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue ProjectSettings
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}
