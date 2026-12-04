// Package dashboardextras holds the dashboard calls the vendored SDK does not
// have. Updating a dashboard is dashboard.ReplaceDashboard; what is missing is
// the read of a whole dashboard group, which the SDK only offers as a flat
// project listing.

package dashboardextras

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
)

// ResourceAreaId is the dashboard resource area.
var ResourceAreaId, _ = uuid.Parse("31c84e0a-3ece-48fd-a29d-100849af99ba") //nolint:errcheck

// dashboardGroupLocationID is the location of the dashboard routes; the group
// listing and a single dashboard share it.
const dashboardGroupLocationID = "454b3e51-2e6e-48d4-ad81-978154089351"

// dashboardGroupAPIVersion is the version that answers a request without a
// dashboard id with the whole group (7.1-preview.3 answers with a flat list of
// every dashboard of the project).
const dashboardGroupAPIVersion = "3.0-preview.2"

type Client interface {
	// GetDashboardGroup returns the dashboard group of a team, or the caller's
	// own group when no team is given.
	GetDashboardGroup(context.Context, GetDashboardGroupArgs) (*dashboard.DashboardGroup, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{
		Client: *client,
	}, nil
}

// GetDashboardGroup reads a dashboard group with its entries.
func (client *ClientImpl) GetDashboardGroup(ctx context.Context, args GetDashboardGroupArgs) (*dashboard.DashboardGroup, error) {
	if args.Project == nil || *args.Project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	routeValues := map[string]string{"project": *args.Project}
	if args.Team != nil && *args.Team != "" {
		routeValues["team"] = *args.Team
	}

	locationId, err := uuid.Parse(dashboardGroupLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, dashboardGroupAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue dashboard.DashboardGroup
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}
