// Package entitlementreads holds the read-only entitlement routes the
// entitlement search and summary data sources need: the paged user and member
// entitlement searches, the licence summary and the Licensing extension
// entitlement reads. The vendored SDK decodes the member search as a bare array
// (the service answers a paged object), drops the paging members of the user
// search and answers the keyed extension reads as untyped maps, so this package
// carries its own wire models. It lives outside "internal" because azdosdkmocks
// depends on it.
package entitlementreads

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// The resource areas the routes belong to.
var (
	// LicensingAreaId is the Licensing area (vssps).
	LicensingAreaId = uuid.MustParse("c73a23a1-59bb-458c-8ce3-02c83215e015")
	// MemberEntitlementAreaId is the MemberEntitlementManagement area (vsaex).
	MemberEntitlementAreaId = uuid.MustParse("68ddce18-2501-45f1-a17b-7931a9922690")
)

// utf8ByteOrderMark prefixes some service bodies.
var utf8ByteOrderMark = []byte{0xEF, 0xBB, 0xBF}

const (
	extensionStatusLocationID   = "5434f182-7f32-4135-8326-9340d887c08a"
	userExtensionsLocationID    = "8cec75ea-044f-4245-ab0d-a82dafcc85ea"
	memberEntitlementsLocation  = "1e8cabfb-1fda-461e-860f-eeeae54d06bb"
	userEntitlementsLocation    = "387f832c-dbf2-4643-88e9-c1aa94dbb737"
	userEntitlementSummaryLocID = "5ae55b13-c9dd-49d1-957e-6e76c152e3d9"

	licensingAPIVersion      = "7.1-preview.1"
	memberEntitlementVersion = "7.1-preview.2"
	userEntitlementVersion   = "7.1-preview.3"
	summaryAPIVersion        = "7.1-preview.1"
)

// Client is the set of read-only routes served by this package.
type Client interface {
	// GetExtensionStatusForUsers returns, per user id, whether the extension is assigned.
	GetExtensionStatusForUsers(context.Context, GetExtensionStatusForUsersArgs) (map[string]ExtensionAssignmentDetails, error)
	// GetExtensionsAssignedToUser returns the extensions assigned to one user.
	GetExtensionsAssignedToUser(context.Context, GetExtensionsAssignedToUserArgs) ([]UserExtension, error)
	// SearchMemberEntitlements returns one page of the member entitlement search.
	SearchMemberEntitlements(context.Context, SearchEntitlementsArgs) (*EntitlementPage, error)
	// SearchUserEntitlements returns one page of the user entitlement search.
	SearchUserEntitlements(context.Context, SearchEntitlementsArgs) (*EntitlementPage, error)
	// GetUsersSummary returns the organisation-wide licence summary.
	GetUsersSummary(context.Context, GetUsersSummaryArgs) (*UsersSummary, error)
}

// ClientImpl talks to the Licensing and MemberEntitlementManagement services.
type ClientImpl struct {
	Licensing         azuredevops.Client
	MemberEntitlement azuredevops.Client
}

// NewClient resolves the two hosts and returns a Client.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	licensing, err := connection.GetClientByResourceAreaId(ctx, LicensingAreaId)
	if err != nil {
		return nil, fmt.Errorf("resolving the Licensing host: %w", err)
	}
	memberEntitlement, err := connection.GetClientByResourceAreaId(ctx, MemberEntitlementAreaId)
	if err != nil {
		return nil, fmt.Errorf("resolving the MemberEntitlementManagement host: %w", err)
	}
	return &ClientImpl{Licensing: *licensing, MemberEntitlement: *memberEntitlement}, nil
}

// GetExtensionStatusForUsersArgs are the arguments of GetExtensionStatusForUsers.
type GetExtensionStatusForUsersArgs struct {
	// (required) Gallery id of the extension, "<publisher>.<extension>".
	ExtensionId *string
}

// GetExtensionsAssignedToUserArgs are the arguments of GetExtensionsAssignedToUser.
type GetExtensionsAssignedToUserArgs struct {
	// (required) Id of the user.
	UserId *uuid.UUID
}

// SearchEntitlementsArgs are the arguments of both entitlement searches.
type SearchEntitlementsArgs struct {
	// (optional) Continuation token of the previous page.
	ContinuationToken *string
	// (optional) Filter expression, for example "licenseId eq 'Account-Express'".
	Filter *string
	// (optional) Property and order to sort on, for example "name desc".
	OrderBy *string
	// (optional) Comma separated properties to select: license, extensions, projects, groupRules.
	Select *string
}

// GetUsersSummaryArgs are the arguments of GetUsersSummary.
type GetUsersSummaryArgs struct {
	// (optional) Comma separated properties to select: AccessLevels, Licenses, Projects, Groups.
	Select *string
}

func (client *ClientImpl) GetExtensionStatusForUsers(ctx context.Context, args GetExtensionStatusForUsersArgs) (map[string]ExtensionAssignmentDetails, error) {
	if args.ExtensionId == nil || strings.TrimSpace(*args.ExtensionId) == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ExtensionId"}
	}
	routeValues := map[string]string{"extensionId": *args.ExtensionId}
	resp, err := client.Licensing.Send(ctx, http.MethodGet, uuid.MustParse(extensionStatusLocationID),
		licensingAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var users map[string]ExtensionAssignmentDetails
	if err := decodeEnvelope(resp, &users); err != nil {
		return nil, fmt.Errorf("decoding the extension status of %q: %w", *args.ExtensionId, err)
	}
	return users, nil
}

func (client *ClientImpl) GetExtensionsAssignedToUser(ctx context.Context, args GetExtensionsAssignedToUserArgs) ([]UserExtension, error) {
	if args.UserId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.UserId"}
	}
	routeValues := map[string]string{"userId": args.UserId.String()}
	resp, err := client.Licensing.Send(ctx, http.MethodGet, uuid.MustParse(userExtensionsLocationID),
		licensingAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := decodeEnvelope(resp, &raw); err != nil {
		return nil, fmt.Errorf("decoding the extensions of user %s: %w", args.UserId, err)
	}
	return userExtensionsFromWire(raw)
}

func (client *ClientImpl) SearchMemberEntitlements(ctx context.Context, args SearchEntitlementsArgs) (*EntitlementPage, error) {
	return searchEntitlements(ctx, client.MemberEntitlement, memberEntitlementsLocation, memberEntitlementVersion, args)
}

func (client *ClientImpl) SearchUserEntitlements(ctx context.Context, args SearchEntitlementsArgs) (*EntitlementPage, error) {
	return searchEntitlements(ctx, client.MemberEntitlement, userEntitlementsLocation, userEntitlementVersion, args)
}

func (client *ClientImpl) GetUsersSummary(ctx context.Context, args GetUsersSummaryArgs) (*UsersSummary, error) {
	queryParams := url.Values{}
	if args.Select != nil && *args.Select != "" {
		queryParams.Add("select", *args.Select)
	}
	resp, err := client.MemberEntitlement.Send(ctx, http.MethodGet, uuid.MustParse(userEntitlementSummaryLocID),
		summaryAPIVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var summary UsersSummary
	if err := client.MemberEntitlement.UnmarshalBody(resp, &summary); err != nil {
		return nil, fmt.Errorf("decoding the users summary: %w", err)
	}
	return &summary, nil
}

func searchEntitlements(ctx context.Context, c azuredevops.Client, location, apiVersion string, args SearchEntitlementsArgs) (*EntitlementPage, error) {
	queryParams := url.Values{}
	if args.ContinuationToken != nil && *args.ContinuationToken != "" {
		queryParams.Add("continuationToken", *args.ContinuationToken)
	}
	if args.Select != nil && *args.Select != "" {
		queryParams.Add("select", *args.Select)
	}
	if args.Filter != nil && *args.Filter != "" {
		queryParams.Add("$filter", *args.Filter)
	}
	if args.OrderBy != nil && *args.OrderBy != "" {
		queryParams.Add("$orderBy", *args.OrderBy)
	}
	resp, err := c.Send(ctx, http.MethodGet, uuid.MustParse(location), apiVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var page EntitlementPage
	if err := c.UnmarshalBody(resp, &page); err != nil {
		return nil, fmt.Errorf("decoding the entitlement search page: %w", err)
	}
	return &page, nil
}

// decodeEnvelope reads a {count, value} body and decodes value into target. A
// body without the envelope is decoded as is.
func decodeEnvelope(resp *http.Response, target interface{}) error {
	if resp == nil || resp.Body == nil {
		return fmt.Errorf("the service sent no body")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	body = bytes.TrimPrefix(body, utf8ByteOrderMark)
	var envelope collectionWire
	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	if envelope.Value == nil {
		return json.Unmarshal(body, target)
	}
	return json.Unmarshal(envelope.Value, target)
}
