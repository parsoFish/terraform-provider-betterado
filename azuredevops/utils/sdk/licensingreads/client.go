// Package licensingreads holds the read-only Licensing account entitlement
// routes. The vendored azure-devops-go-api licensing package ships models only,
// and its AccountEntitlement model describes "license" as an object while the
// service answers a string such as "Account-Express", so this package carries
// its own wire models. It lives outside "internal" because azdosdkmocks
// depends on it.
package licensingreads

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// ResourceAreaId is the Licensing resource area.
var ResourceAreaId, _ = uuid.Parse("c73a23a1-59bb-458c-8ce3-02c83215e015") //nolint:errcheck

const (
	entitlementByUserLocationID = "6490e566-b299-49a7-a4e4-28749752581f"
	entitlementsLocationID      = "ea37be6f-8cd7-48dd-983d-2b72d6e3da0f"
	entitlementsSearchLocation  = "06a191b0-ec2f-4ee2-8c15-3ab15eafe8e6"
	entitlementMeLocationID     = "c01e9fd5-0d8c-4d5e-9a68-734bd8da6a38"

	apiVersion = "7.1-preview.1"
)

// IdentityRef is the identity a licence belongs to. The self url is not modelled.
type IdentityRef struct {
	DisplayName *string `json:"displayName,omitempty"`
	UniqueName  *string `json:"uniqueName,omitempty"`
	Descriptor  *string `json:"descriptor,omitempty"`
	ImageUrl    *string `json:"imageUrl,omitempty"`
	Id          *string `json:"id,omitempty"`
}

// AccountRights are the computed rights of a user in the account. The service
// returns them for the calling identity only.
type AccountRights struct {
	Level  *string `json:"level,omitempty"`
	Reason *string `json:"reason,omitempty"`
}

// AccountEntitlement is a licence granted to a user in the account. Dates are
// kept as the service sends them (the service uses 0001-01-01 for "never").
type AccountEntitlement struct {
	AccountId            *uuid.UUID     `json:"accountId,omitempty"`
	UserId               *uuid.UUID     `json:"userId,omitempty"`
	License              *string        `json:"license,omitempty"`
	AssignmentSource     *string        `json:"assignmentSource,omitempty"`
	Origin               *string        `json:"origin,omitempty"`
	Status               *string        `json:"status,omitempty"`
	AssignmentDate       *string        `json:"assignmentDate,omitempty"`
	LastAccessedDate     *string        `json:"lastAccessedDate,omitempty"`
	DateCreated          *string        `json:"dateCreated,omitempty"`
	LastUpdated          *string        `json:"lastUpdated,omitempty"`
	ExternalLastSyncDate *string        `json:"externalLastSyncDate,omitempty"`
	User                 *IdentityRef   `json:"user,omitempty"`
	Rights               *AccountRights `json:"rights,omitempty"`
}

// SearchPage is one page of the filtered entitlement search.
type SearchPage struct {
	ContinuationToken   *string               `json:"continuationToken,omitempty"`
	AccountEntitlements *[]AccountEntitlement `json:"accountEntitlements,omitempty"`
}

// Client is the set of read-only routes served by this package.
type Client interface {
	// GetAccountEntitlement returns the licence of one user.
	GetAccountEntitlement(context.Context, GetAccountEntitlementArgs) (*AccountEntitlement, error)
	// GetMyAccountEntitlement returns the licence of the calling identity.
	GetMyAccountEntitlement(context.Context) (*AccountEntitlement, error)
	// ListAccountEntitlements returns one page of the account's licences.
	ListAccountEntitlements(context.Context, ListAccountEntitlementsArgs) (*[]AccountEntitlement, error)
	// SearchAccountEntitlements returns one page of the licences matching a filter.
	SearchAccountEntitlements(context.Context, SearchAccountEntitlementsArgs) (*SearchPage, error)
}

// ClientImpl talks to the Licensing service.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient resolves the Licensing host and returns a Client.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

// GetAccountEntitlementArgs are the arguments of GetAccountEntitlement.
type GetAccountEntitlementArgs struct {
	// (required) Id of the user.
	UserId *uuid.UUID
}

// ListAccountEntitlementsArgs are the arguments of ListAccountEntitlements.
type ListAccountEntitlementsArgs struct {
	// (optional) Maximum number of licences to return.
	Top *int
	// (optional) Number of licences to skip.
	Skip *int
}

// SearchAccountEntitlementsArgs are the arguments of SearchAccountEntitlements.
type SearchAccountEntitlementsArgs struct {
	// (optional) Filter expression, for example "name eq 'jane'".
	Filter *string
	// (optional) Continuation token of the previous page.
	ContinuationToken *string
}

func (client *ClientImpl) GetAccountEntitlement(ctx context.Context, args GetAccountEntitlementArgs) (*AccountEntitlement, error) {
	if args.UserId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.UserId"}
	}
	routeValues := map[string]string{"userId": args.UserId.String()}
	return client.getOne(ctx, entitlementByUserLocationID, routeValues)
}

func (client *ClientImpl) GetMyAccountEntitlement(ctx context.Context) (*AccountEntitlement, error) {
	return client.getOne(ctx, entitlementMeLocationID, nil)
}

func (client *ClientImpl) getOne(ctx context.Context, location string, routeValues map[string]string) (*AccountEntitlement, error) {
	locationID, err := uuid.Parse(location)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out AccountEntitlement
	err = client.Client.UnmarshalBody(resp, &out)
	return &out, err
}

func (client *ClientImpl) ListAccountEntitlements(ctx context.Context, args ListAccountEntitlementsArgs) (*[]AccountEntitlement, error) {
	queryParams := url.Values{}
	if args.Top != nil {
		queryParams.Add("top", strconv.Itoa(*args.Top))
	}
	if args.Skip != nil {
		queryParams.Add("skip", strconv.Itoa(*args.Skip))
	}
	locationID, err := uuid.Parse(entitlementsLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out []AccountEntitlement
	err = client.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}

func (client *ClientImpl) SearchAccountEntitlements(ctx context.Context, args SearchAccountEntitlementsArgs) (*SearchPage, error) {
	queryParams := url.Values{}
	if args.Filter != nil {
		queryParams.Add("$filter", *args.Filter)
	}
	if args.ContinuationToken != nil {
		queryParams.Add("continuationToken", *args.ContinuationToken)
	}
	locationID, err := uuid.Parse(entitlementsSearchLocation)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var out SearchPage
	err = client.Client.UnmarshalBody(resp, &out)
	return &out, err
}
