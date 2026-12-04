// Package taskagentusage is a minimal client for the read-only task agent
// licence and parallelism routes the vendored taskagent SDK has no method for:
// GET _apis/distributedtask/hublicense/{hubName} and
// GET _apis/distributedtask/resourceusage.
package taskagentusage

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

const (
	hubLicenseLocationID    = "f9f0f436-b8a1-4475-9041-1ccdbf8f0128"
	hubLicenseAPIVersion    = "7.1-preview.3"
	resourceUsageLocationID = "eae1d376-a8b1-4475-9041-1dfdbe8f0143"
	// The resourceusage route is served only as a preview: plain 7.1 is rejected.
	resourceUsageAPIVersion = "7.1-preview.2"
)

// Client reads the licence and parallelism usage of the organisation.
type Client interface {
	// GetHubLicense returns the licence counts of a hub (for example Build or Release).
	GetHubLicense(ctx context.Context, args GetHubLicenseArgs) (*taskagent.TaskHubLicenseDetails, error)
	// GetResourceUsage returns the parallelism usage, optionally for one tag and pool kind.
	GetResourceUsage(ctx context.Context, args GetResourceUsageArgs) (*taskagent.ResourceUsage, error)
}

// GetHubLicenseArgs are the arguments of GetHubLicense.
type GetHubLicenseArgs struct {
	// (required) Name of the hub.
	HubName *string
	// (optional) Include the count of enterprise users.
	IncludeEnterpriseUsersCount *bool
	// (optional) Include the hosted agent minutes.
	IncludeHostedAgentMinutes *bool
}

// GetResourceUsageArgs are the arguments of GetResourceUsage.
type GetResourceUsageArgs struct {
	// (optional) Parallelism tag, for example Private or Public.
	ParallelismTag *string
	// (optional) Whether the usage of Microsoft-hosted pools is wanted.
	PoolIsHosted *bool
	// (optional) Whether to include the running requests.
	IncludeRunningRequests *bool
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func (c *ClientImpl) GetHubLicense(ctx context.Context, args GetHubLicenseArgs) (*taskagent.TaskHubLicenseDetails, error) {
	if args.HubName == nil || *args.HubName == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.HubName"}
	}
	routeValues := map[string]string{"hubName": *args.HubName}
	queryParams := url.Values{}
	if args.IncludeEnterpriseUsersCount != nil {
		queryParams.Add("includeEnterpriseUsersCount", strconv.FormatBool(*args.IncludeEnterpriseUsersCount))
	}
	if args.IncludeHostedAgentMinutes != nil {
		queryParams.Add("includeHostedAgentMinutes", strconv.FormatBool(*args.IncludeHostedAgentMinutes))
	}
	locationID := uuid.MustParse(hubLicenseLocationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, locationID, hubLicenseAPIVersion, routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var value taskagent.TaskHubLicenseDetails
	err = c.Client.UnmarshalBody(resp, &value)
	return &value, err
}

func (c *ClientImpl) GetResourceUsage(ctx context.Context, args GetResourceUsageArgs) (*taskagent.ResourceUsage, error) {
	queryParams := url.Values{}
	if args.ParallelismTag != nil {
		queryParams.Add("parallelismTag", *args.ParallelismTag)
	}
	if args.PoolIsHosted != nil {
		queryParams.Add("poolIsHosted", strconv.FormatBool(*args.PoolIsHosted))
	}
	if args.IncludeRunningRequests != nil {
		queryParams.Add("includeRunningRequests", strconv.FormatBool(*args.IncludeRunningRequests))
	}
	locationID := uuid.MustParse(resourceUsageLocationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, locationID, resourceUsageAPIVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var value taskagent.ResourceUsage
	err = c.Client.UnmarshalBody(resp, &value)
	return &value, err
}
