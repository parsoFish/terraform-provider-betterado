// Package testsettings is a small client for the test settings route
// ({project}/_apis/test/TestSettings/{testSettingsId}). The vendored SDK carries the
// TestSettings model but no method for the route.
package testsettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
)

// testSettingsLocationID is the resource location of the route (area "Test").
const testSettingsLocationID = "8133ce14-962f-42af-a5f9-6aa9defcb9c8"

// testSettingsAPIVersion is the version the route is served at.
const testSettingsAPIVersion = "7.1-preview.1"

type Client interface {
	// CreateTestSettings creates test settings in a project and returns the new id.
	CreateTestSettings(ctx context.Context, project string, settings *test.TestSettings) (int, error)
	// GetTestSettingsByID returns the test settings with the given id.
	GetTestSettingsByID(ctx context.Context, project string, id int) (*test.TestSettings, error)
	// DeleteTestSettings deletes the test settings with the given id.
	DeleteTestSettings(ctx context.Context, project string, id int) error
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

func testSettingsRoute(project string, id *int) (map[string]string, uuid.UUID, error) {
	if project == "" {
		return nil, uuid.Nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "project"}
	}
	route := map[string]string{"project": project}
	if id != nil {
		route["testSettingsId"] = strconv.Itoa(*id)
	}
	locationID, err := uuid.Parse(testSettingsLocationID)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("parsing the test settings location id: %w", err)
	}
	return route, locationID, nil
}

func (client *ClientImpl) CreateTestSettings(ctx context.Context, project string, settings *test.TestSettings) (int, error) {
	if settings == nil {
		return 0, &azuredevops.ArgumentNilError{ArgumentName: "settings"}
	}
	route, locationID, err := testSettingsRoute(project, nil)
	if err != nil {
		return 0, err
	}
	body, err := json.Marshal(settings)
	if err != nil {
		return 0, fmt.Errorf("encoding the test settings: %w", err)
	}
	resp, err := client.Client.Send(ctx, http.MethodPost, locationID, testSettingsAPIVersion, route, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return 0, err
	}
	// The service answers the new id as a bare number; accept an object carrying it too.
	var raw json.RawMessage
	if err := client.Client.UnmarshalBody(resp, &raw); err != nil {
		return 0, err
	}
	return testSettingsParseID(raw)
}

// testSettingsParseID reads the id out of the create response.
func testSettingsParseID(raw json.RawMessage) (int, error) {
	var id int
	if err := json.Unmarshal(raw, &id); err == nil {
		return id, nil
	}
	var object struct {
		ID *int `json:"testSettingsId"`
	}
	if err := json.Unmarshal(raw, &object); err == nil && object.ID != nil {
		return *object.ID, nil
	}
	return 0, fmt.Errorf("the create test settings response carries no id: %s", string(raw))
}

func (client *ClientImpl) GetTestSettingsByID(ctx context.Context, project string, id int) (*test.TestSettings, error) {
	route, locationID, err := testSettingsRoute(project, &id)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, testSettingsAPIVersion, route, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var settings test.TestSettings
	if err := client.Client.UnmarshalBody(resp, &settings); err != nil {
		return nil, err
	}
	return &settings, nil
}

func (client *ClientImpl) DeleteTestSettings(ctx context.Context, project string, id int) error {
	route, locationID, err := testSettingsRoute(project, &id)
	if err != nil {
		return err
	}
	resp, err := client.Client.Send(ctx, http.MethodDelete, locationID, testSettingsAPIVersion, route, nil, nil, "", "application/json", nil)
	if err != nil {
		return err
	}
	if resp == nil || resp.Body == nil {
		return nil
	}
	_, copyErr := io.Copy(io.Discard, resp.Body)
	return errors.Join(copyErr, resp.Body.Close())
}
