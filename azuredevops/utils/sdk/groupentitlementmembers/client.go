// Package groupentitlementmembers reads the direct members of a group
// entitlement. The vendored memberentitlementmanagement client has the route
// (GetGroupMembers) but its PagedGraphMemberList drops the continuation token,
// so a group with more members than one page could not be read in full. It
// lives outside "internal" because azdosdkmocks depends on it.
package groupentitlementmembers

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
)

const (
	groupMembersLocationID = "45a36e53-5286-4518-aa72-2d29f7acc5d8"
	apiVersion             = "7.1-preview.1"
)

// MembersPage is one page of the members of a group entitlement.
type MembersPage struct {
	Members           *[]memberentitlementmanagement.UserEntitlement `json:"members,omitempty"`
	ContinuationToken *string                                        `json:"continuationToken,omitempty"`
}

// Client is the set of read-only routes served by this package.
type Client interface {
	// GetGroupMembers returns one page of the direct members of a group entitlement.
	GetGroupMembers(context.Context, GetGroupMembersArgs) (*MembersPage, error)
}

// ClientImpl talks to the Member Entitlement Management service.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient resolves the Member Entitlement Management host and returns a Client.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, memberentitlementmanagement.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

// GetGroupMembersArgs are the arguments of GetGroupMembers.
type GetGroupMembersArgs struct {
	// (required) Id of the group entitlement.
	GroupId *uuid.UUID
	// (optional) Maximum number of members per page.
	MaxResults *int
	// (optional) Continuation token of the previous page.
	PagingToken *string
}

func (client *ClientImpl) GetGroupMembers(ctx context.Context, args GetGroupMembersArgs) (*MembersPage, error) {
	if args.GroupId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.GroupId"}
	}
	routeValues := map[string]string{"groupId": args.GroupId.String()}
	queryParams := url.Values{}
	if args.MaxResults != nil {
		queryParams.Add("maxResults", strconv.Itoa(*args.MaxResults))
	}
	if args.PagingToken != nil {
		queryParams.Add("pagingToken", *args.PagingToken)
	}
	locationID, err := uuid.Parse(groupMembersLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out MembersPage
	err = client.Client.UnmarshalBody(resp, &out)
	return &out, err
}
