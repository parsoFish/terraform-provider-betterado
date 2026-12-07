// Package dashboardgroup reads and writes the dashboard group of a team.
//
// The SDK's dashboard.GetDashboardsByProject asks the collection route at 7.1-preview.3, which answers a bare
// list of dashboards. Only api-version 3.0-preview.2 answers the whole group, with the team dashboard
// permission, so the group is read and written here.
package dashboardgroup

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
)

// ResourceAreaID is the resource area of the dashboard service.
var ResourceAreaID = uuid.MustParse("31c84e0a-3ece-48fd-a29d-100849af99ba")

// groupLocationID is the location id of {project}/{team}/_apis/dashboard/dashboards.
var groupLocationID = uuid.MustParse("454b3e51-2e6e-48d4-ad81-978154089351")

// APIVersion is the api-version at which the collection route answers the whole group.
const APIVersion = "3.0-preview.2"

// Client reads and replaces the dashboard group of a team.
type Client interface {
	// [Preview API] Get the dashboard group of a team: its dashboards and the team's dashboard permission.
	GetDashboardGroup(context.Context, GetDashboardGroupArgs) (*dashboard.DashboardGroup, error)
	// [Preview API] Update the name and position of the dashboards in the group; dashboards omitted from it are removed.
	ReplaceDashboardGroup(context.Context, ReplaceDashboardGroupArgs) (*dashboard.DashboardGroup, error)
}

// GetDashboardGroupArgs are the arguments of GetDashboardGroup.
type GetDashboardGroupArgs struct {
	// (required) Project ID or project name
	Project *string
	// (required) Team ID or team name
	Team *string
}

// ReplaceDashboardGroupArgs are the arguments of ReplaceDashboardGroup.
type ReplaceDashboardGroupArgs struct {
	// (required) The group to write
	Group *dashboard.DashboardGroup
	// (required) Project ID or project name
	Project *string
	// (required) Team ID or team name
	Team *string
}

// ClientImpl is the Client that talks to the service.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client for the connection.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, ResourceAreaID)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

// GetDashboardGroup returns the dashboard group of a team.
func (c *ClientImpl) GetDashboardGroup(ctx context.Context, args GetDashboardGroupArgs) (*dashboard.DashboardGroup, error) {
	routeValues, err := routeValuesFor(args.Project, args.Team)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, groupLocationID, APIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var group dashboard.DashboardGroup
	err = c.Client.UnmarshalBody(resp, &group)
	return &group, err
}

// ReplaceDashboardGroup writes the name and position of the dashboards of a team's group.
func (c *ClientImpl) ReplaceDashboardGroup(ctx context.Context, args ReplaceDashboardGroupArgs) (*dashboard.DashboardGroup, error) {
	if args.Group == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Group"}
	}
	routeValues, err := routeValuesFor(args.Project, args.Team)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(args.Group)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodPut, groupLocationID, APIVersion, routeValues, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var group dashboard.DashboardGroup
	err = c.Client.UnmarshalBody(resp, &group)
	return &group, err
}

func routeValuesFor(project, team *string) (map[string]string, error) {
	if project == nil || *project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if team == nil || *team == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Team"}
	}
	return map[string]string{"project": *project, "team": *team}, nil
}
