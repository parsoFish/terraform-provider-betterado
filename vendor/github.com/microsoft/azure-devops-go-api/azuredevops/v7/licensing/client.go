// --------------------------------------------------------------------------------------------
// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT License.
// --------------------------------------------------------------------------------------------
// Hand-written to match the generated clients: the upstream Go SDK ships the Licensing models
// but no client. Routes are those of the live service (Licensing area, served by vssps).
// --------------------------------------------------------------------------------------------

package licensing

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

var ResourceAreaId, _ = uuid.Parse("c73a23a1-59bb-458c-8ce3-02c83215e015")

const licensingApiVersion = "7.1-preview.1"

// Client reads account licensing: who holds which license, how many licenses are used, and which
// extensions are assigned. It also assigns an extension to users and revokes it again.
type Client interface {
	// [Preview API] Get the account entitlement of one user.
	GetAccountEntitlement(context.Context, GetAccountEntitlementArgs) (*AccountEntitlement, error)
	// [Preview API] Get the entitlements of the account, a page at a time.
	GetAccountEntitlements(context.Context, GetAccountEntitlementsArgs) (*[]AccountEntitlement, error)
	// [Preview API] Get the account entitlement of the caller.
	GetMyAccountEntitlement(context.Context, GetMyAccountEntitlementArgs) (*AccountEntitlement, error)
	// [Preview API] Search the account entitlements; the result carries a continuation token.
	SearchAccountEntitlements(context.Context, SearchAccountEntitlementsArgs) (*AccountEntitlementSearchResult, error)
	// [Preview API] Get how many licenses of each kind the account holds and uses.
	GetAccountLicensesUsage(context.Context, GetAccountLicensesUsageArgs) (*[]AccountLicenseUsage, error)
	// [Preview API] Get the extensions assigned in the account.
	GetAccountAssignedExtensions(context.Context, GetAccountAssignedExtensionsArgs) (*[]ExtensionSource, error)
	// [Preview API] Get, per user, whether an extension is assigned to them.
	GetExtensionStatusForUsers(context.Context, GetExtensionStatusForUsersArgs) (*map[string]ExtensionAssignmentDetails, error)
	// [Preview API] Get the extensions assigned to one user, keyed by extension id.
	GetExtensionsAssignedToUser(context.Context, GetExtensionsAssignedToUserArgs) (*map[string]interface{}, error)
	// [Preview API] Assign an extension to users.
	AssignExtensionToUsers(context.Context, AssignExtensionToUsersArgs) (*[]ExtensionOperationResult, error)
	// [Preview API] Revoke an extension from users.
	RevokeExtensionFromUsers(context.Context, RevokeExtensionFromUsersArgs) (*[]ExtensionOperationResult, error)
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

// [Preview API] Get the account entitlement of one user.
func (client *ClientImpl) GetAccountEntitlement(ctx context.Context, args GetAccountEntitlementArgs) (*AccountEntitlement, error) {
	routeValues := make(map[string]string)
	if args.UserId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.UserId"}
	}
	routeValues["userId"] = (*args.UserId).String()

	locationId, _ := uuid.Parse("6490e566-b299-49a7-a4e4-28749752581f")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue AccountEntitlement
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetAccountEntitlement function
type GetAccountEntitlementArgs struct {
	// (required) ID of the user.
	UserId *uuid.UUID
}

// [Preview API] Get the entitlements of the account, a page at a time.
func (client *ClientImpl) GetAccountEntitlements(ctx context.Context, args GetAccountEntitlementsArgs) (*[]AccountEntitlement, error) {
	queryParams := url.Values{}
	if args.Top != nil {
		queryParams.Add("top", strconv.Itoa(*args.Top))
	}
	if args.Skip != nil {
		queryParams.Add("skip", strconv.Itoa(*args.Skip))
	}
	locationId, _ := uuid.Parse("ea37be6f-8cd7-48dd-983d-2b72d6e3da0f")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []AccountEntitlement
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetAccountEntitlements function
type GetAccountEntitlementsArgs struct {
	// (optional) Number of entitlements to return.
	Top *int
	// (optional) Number of entitlements to skip.
	Skip *int
}

// [Preview API] Get the account entitlement of the caller.
func (client *ClientImpl) GetMyAccountEntitlement(ctx context.Context, args GetMyAccountEntitlementArgs) (*AccountEntitlement, error) {
	locationId, _ := uuid.Parse("c01e9fd5-0d8c-4d5e-9a68-734bd8da6a38")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue AccountEntitlement
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetMyAccountEntitlement function
type GetMyAccountEntitlementArgs struct {
}

// [Preview API] Search the account entitlements; the result carries a continuation token.
func (client *ClientImpl) SearchAccountEntitlements(ctx context.Context, args SearchAccountEntitlementsArgs) (*AccountEntitlementSearchResult, error) {
	queryParams := url.Values{}
	if args.ContinuationToken != nil {
		queryParams.Add("continuationToken", *args.ContinuationToken)
	}
	if args.Filter != nil {
		queryParams.Add("$filter", *args.Filter)
	}
	if args.OrderBy != nil {
		queryParams.Add("$orderBy", *args.OrderBy)
	}
	locationId, _ := uuid.Parse("06a191b0-ec2f-4ee2-8c15-3ab15eafe8e6")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue AccountEntitlementSearchResult
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the SearchAccountEntitlements function
type SearchAccountEntitlementsArgs struct {
	// (optional) Continuation token for getting the next page of data set. If null is passed, gets the first page.
	ContinuationToken *string
	// (optional) Filter on the name, for example "name eq 'contoso'", or on the license, for example "licenseId eq 'Account-Stakeholder'".
	Filter *string
	// (optional) Property and order (separated by a space) to sort on.
	OrderBy *string
}

// [Preview API] Get how many licenses of each kind the account holds and uses.
func (client *ClientImpl) GetAccountLicensesUsage(ctx context.Context, args GetAccountLicensesUsageArgs) (*[]AccountLicenseUsage, error) {
	locationId, _ := uuid.Parse("d3266b87-d395-4e91-97a5-0215b81a0b7d")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []AccountLicenseUsage
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetAccountLicensesUsage function
type GetAccountLicensesUsageArgs struct {
}

// [Preview API] Get the extensions assigned in the account.
func (client *ClientImpl) GetAccountAssignedExtensions(ctx context.Context, args GetAccountAssignedExtensionsArgs) (*[]ExtensionSource, error) {
	locationId, _ := uuid.Parse("01bce8d3-c130-480f-a332-474ae3f6662e")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []ExtensionSource
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetAccountAssignedExtensions function
type GetAccountAssignedExtensionsArgs struct {
}

// [Preview API] Get, per user, whether an extension is assigned to them.
func (client *ClientImpl) GetExtensionStatusForUsers(ctx context.Context, args GetExtensionStatusForUsersArgs) (*map[string]ExtensionAssignmentDetails, error) {
	routeValues := make(map[string]string)
	if args.ExtensionId == nil || *args.ExtensionId == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ExtensionId"}
	}
	routeValues["extensionId"] = *args.ExtensionId

	locationId, _ := uuid.Parse("5434f182-7f32-4135-8326-9340d887c08a")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue map[string]ExtensionAssignmentDetails
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetExtensionStatusForUsers function
type GetExtensionStatusForUsersArgs struct {
	// (required) Gallery id of the extension, "<publisher>.<extension>".
	ExtensionId *string
}

// [Preview API] Get the extensions assigned to one user, keyed by extension id. The value of each
// entry is returned as the service sends it: no user in the test organisation holds an extension
// assignment, so its shape has not been observed.
func (client *ClientImpl) GetExtensionsAssignedToUser(ctx context.Context, args GetExtensionsAssignedToUserArgs) (*map[string]interface{}, error) {
	routeValues := make(map[string]string)
	if args.UserId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.UserId"}
	}
	routeValues["userId"] = (*args.UserId).String()

	locationId, _ := uuid.Parse("8cec75ea-044f-4245-ab0d-a82dafcc85ea")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingApiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue map[string]interface{}
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetExtensionsAssignedToUser function
type GetExtensionsAssignedToUserArgs struct {
	// (required) ID of the user.
	UserId *uuid.UUID
}

// [Preview API] Assign an extension to users. The service answers one result per user.
func (client *ClientImpl) AssignExtensionToUsers(ctx context.Context, args AssignExtensionToUsersArgs) (*[]ExtensionOperationResult, error) {
	if args.Body == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Body"}
	}
	body, marshalErr := json.Marshal(*args.Body)
	if marshalErr != nil {
		return nil, marshalErr
	}

	locationId, _ := uuid.Parse("8cec75ea-044f-4245-ab0d-a82dafcc85ea")
	resp, err := client.Client.Send(ctx, http.MethodPut, locationId, licensingApiVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []ExtensionOperationResult
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the AssignExtensionToUsers function
type AssignExtensionToUsersArgs struct {
	// (required) The extension and the users to assign it to.
	Body *ExtensionAssignment
}

// [Preview API] Revoke an extension from users: a DELETE on the extension entitlements route, the
// extension and the users given as query parameters. The route and its parameters are not part of
// the public SDKs and have not been exercised against the service (no extension with seats exists
// in the test organisation).
func (client *ClientImpl) RevokeExtensionFromUsers(ctx context.Context, args RevokeExtensionFromUsersArgs) (*[]ExtensionOperationResult, error) {
	if args.ExtensionId == nil || *args.ExtensionId == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ExtensionId"}
	}
	if args.UserIds == nil || len(*args.UserIds) == 0 {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.UserIds"}
	}
	ids := make([]string, 0, len(*args.UserIds))
	for _, id := range *args.UserIds {
		ids = append(ids, id.String())
	}
	queryParams := url.Values{}
	queryParams.Add("extensionId", *args.ExtensionId)
	queryParams.Add("userIds", strings.Join(ids, ","))

	locationId, _ := uuid.Parse("8cec75ea-044f-4245-ab0d-a82dafcc85ea")
	resp, err := client.Client.Send(ctx, http.MethodDelete, locationId, licensingApiVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []ExtensionOperationResult
	if resp.StatusCode == http.StatusNoContent || resp.ContentLength == 0 {
		return &responseValue, nil
	}
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the RevokeExtensionFromUsers function
type RevokeExtensionFromUsersArgs struct {
	// (required) Gallery id of the extension, "<publisher>.<extension>".
	ExtensionId *string
	// (required) The users to revoke the extension from.
	UserIds *[]uuid.UUID
}
