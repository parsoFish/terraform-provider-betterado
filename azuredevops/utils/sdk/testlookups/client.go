// Package testlookups is a small client for the two project-level test lookup lists
// served under the TCMServiceMigration area: the failure types and the resolution
// states a test result can be tagged with. The vendored SDK carries the models but no
// method for the resolution states, and its failure type method lives in the
// testresults client, which needs a separate resource area lookup.
package testlookups

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
)

const (
	// testLookupsFailureTypeLocationID is the resource location of
	// {project}/_apis/TCMServiceMigration/testfailuretype.
	testLookupsFailureTypeLocationID = "f9ceee62-c8be-4c16-84f2-710929df32d2"
	// testLookupsResolutionStateLocationID is the resource location of
	// {project}/_apis/TCMServiceMigration/testresolutionstate.
	testLookupsResolutionStateLocationID = "d1d88a69-25f9-4a42-a537-c605e0077ce8"
	// testLookupsAPIVersion is the version both routes are served at.
	testLookupsAPIVersion = "7.1-preview.1"
)

type Client interface {
	// GetFailureTypes lists the failure types of a project.
	GetFailureTypes(ctx context.Context, project string) ([]test.TestFailureType, error)
	// GetResolutionStates lists the resolution states of a project.
	GetResolutionStates(ctx context.Context, project string) ([]test.TestResolutionState, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// testLookupsList issues the GET of one lookup route and decodes the collection into out.
func (client *ClientImpl) testLookupsList(ctx context.Context, project, location string, out interface{}) error {
	if project == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "project"}
	}
	locationID, err := uuid.Parse(location)
	if err != nil {
		return fmt.Errorf("parsing the test lookup location id: %w", err)
	}
	route := map[string]string{"project": project}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, testLookupsAPIVersion, route, nil, nil, "", "application/json", nil)
	if err != nil {
		return err
	}
	return client.Client.UnmarshalCollectionBody(resp, out)
}

func (client *ClientImpl) GetFailureTypes(ctx context.Context, project string) ([]test.TestFailureType, error) {
	var out []test.TestFailureType
	if err := client.testLookupsList(ctx, project, testLookupsFailureTypeLocationID, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (client *ClientImpl) GetResolutionStates(ctx context.Context, project string) ([]test.TestResolutionState, error) {
	var out []test.TestResolutionState
	if err := client.testLookupsList(ctx, project, testLookupsResolutionStateLocationID, &out); err != nil {
		return nil, err
	}
	return out, nil
}
