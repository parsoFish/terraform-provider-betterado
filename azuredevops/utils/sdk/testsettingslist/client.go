// Package testsettingslist is a small client for the test settings list route
// ({project}/_apis/TCMServiceMigration/testsettings2). The vendored SDK carries the
// TestSettings2 model but no method for the route.
package testsettingslist

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
)

// testSettingsListLocationID is the resource location of the route (area "TCMServiceMigration").
const testSettingsListLocationID = "f64d9b94-aad3-4460-89a6-0258726c2b46"

// testSettingsListAPIVersion is the version the route is served at.
const testSettingsListAPIVersion = "7.1-preview.1"

// Client lists the test settings of a project.
type Client interface {
	// ListTestSettings returns every test settings object of the project.
	ListTestSettings(ctx context.Context, project string) ([]test.TestSettings2, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client that talks to the organisation of the connection.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// ListTestSettings implements Client.
func (client *ClientImpl) ListTestSettings(ctx context.Context, project string) ([]test.TestSettings2, error) {
	if project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "project"}
	}
	locationID, err := uuid.Parse(testSettingsListLocationID)
	if err != nil {
		return nil, fmt.Errorf("parsing the test settings list location id: %w", err)
	}
	route := map[string]string{"project": project}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, testSettingsListAPIVersion, route, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var settings []test.TestSettings2
	if err := client.Client.UnmarshalCollectionBody(resp, &settings); err != nil {
		return nil, err
	}
	return settings, nil
}
