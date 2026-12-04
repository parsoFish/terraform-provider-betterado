// Package projectproperties is a small client for the bulk project properties
// route (GET _apis/projectsproperties). The vendored core SDK has the
// ProjectProperties model but no method for the route.
package projectproperties

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
)

// projectsPropertiesLocationID is the resource location of the bulk project
// properties route (area "core", resource "projectsproperties").
const projectsPropertiesLocationID = "0a3ffdfc-fe94-47a6-bb27-79bf3f762eac"

// projectsPropertiesAPIVersion is the preview version the route is served at.
const projectsPropertiesAPIVersion = "7.1-preview.1"

type Client interface {
	// GetProjectsProperties returns the properties of the given projects in one
	// call. The service answers an error when any project does not exist.
	GetProjectsProperties(ctx context.Context, args *GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *client}
}

// Arguments for the GetProjectsProperties function.
type GetProjectsPropertiesArgs struct {
	// (required) The project ids to read the properties of.
	ProjectIds *[]uuid.UUID
	// (optional) Property names to return. Wildcard characters ("?" and "*") are
	// supported. When omitted every property is returned.
	Properties *[]string
}

func (client *ClientImpl) GetProjectsProperties(ctx context.Context, args *GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.ProjectIds == nil || len(*args.ProjectIds) == 0 {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.ProjectIds"}
	}

	ids := make([]string, 0, len(*args.ProjectIds))
	for _, id := range *args.ProjectIds {
		ids = append(ids, id.String())
	}
	queryParams := url.Values{}
	queryParams.Add("projectIds", strings.Join(ids, ","))
	if args.Properties != nil && len(*args.Properties) > 0 {
		queryParams.Add("properties", strings.Join(*args.Properties, ","))
	}

	locationID, err := uuid.Parse(projectsPropertiesLocationID)
	if err != nil {
		return nil, fmt.Errorf("parsing projects properties location id: %w", err)
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, projectsPropertiesAPIVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []core.ProjectProperties
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}
