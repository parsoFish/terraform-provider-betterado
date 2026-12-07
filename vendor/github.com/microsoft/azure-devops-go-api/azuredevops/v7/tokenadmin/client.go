// --------------------------------------------------------------------------------------------
// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT License.
// --------------------------------------------------------------------------------------------
// Generated file, DO NOT EDIT
// Changes may cause incorrect behavior and will be lost if the code is regenerated.
// --------------------------------------------------------------------------------------------

package tokenadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"net/http"
	"net/url"
	"strconv"
)

var ResourceAreaId, _ = uuid.Parse("af68438b-ed04-4407-9eb6-f1dbae3f922e")

type Client interface {
	// [Preview API] Creates a revocation rule to prevent the further usage of any OAuth authorizations that were created before the current point in time and which match the conditions in the rule.
	CreateRevocationRule(context.Context, CreateRevocationRuleArgs) error
	// [Preview API] Gets the session token details of one personal access token (PAT) by its access token key.
	GetPersonalAccessToken(context.Context, GetPersonalAccessTokenArgs) (*TokenAdminSessionTokenResult, error)
	// [Preview API] Lists the revocation rules of the organisation (TokenRevocation/Rules).
	ListRevocationRules(context.Context) (*[]TokenRevocationRule, error)
	// [Preview API] Deletes one revocation rule (TokenRevocation/Rules/{ruleId}).
	DeleteRevocationRule(context.Context, DeleteRevocationRuleArgs) error
	// [Preview API] Lists of all the session token details of the personal access tokens (PATs) for a particular user.
	ListPersonalAccessTokens(context.Context, ListPersonalAccessTokensArgs) (*TokenAdminPagedSessionTokens, error)
	// [Preview API] Revokes one personal access token (PAT) by its access token key.
	RevokePersonalAccessToken(context.Context, RevokePersonalAccessTokenArgs) error
	// [Preview API] Revokes the listed OAuth authorizations.
	RevokeAuthorizations(context.Context, RevokeAuthorizationsArgs) error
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

// [Preview API] Creates a revocation rule to prevent the further usage of any OAuth authorizations that were created before the current point in time and which match the conditions in the rule.
func (client *ClientImpl) CreateRevocationRule(ctx context.Context, args CreateRevocationRuleArgs) error {
	if args.RevocationRule == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.RevocationRule"}
	}
	body, marshalErr := json.Marshal(*args.RevocationRule)
	if marshalErr != nil {
		return marshalErr
	}
	locationId, _ := uuid.Parse("ee4afb16-e7ab-4ed8-9d4b-4ef3e78f97e4")
	_, err := client.Client.Send(ctx, http.MethodPost, locationId, "7.1-preview.1", nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return err
	}

	return nil
}

// Arguments for the CreateRevocationRule function
type CreateRevocationRuleArgs struct {
	// (required) The revocation rule to create. The rule must specify a space-separated list of scopes, after which preexisting OAuth authorizations that match that any of the scopes will be rejected. For a list of all OAuth scopes supported by VSTS, see: https://docs.microsoft.com/en-us/vsts/integrate/get-started/authentication/oauth?view=vsts#scopes The rule may also specify the time before which to revoke tokens.
	RevocationRule *TokenAdminRevocationRule
}

// [Preview API] Lists of all the session token details of the personal access tokens (PATs) for a particular user.
func (client *ClientImpl) ListPersonalAccessTokens(ctx context.Context, args ListPersonalAccessTokensArgs) (*TokenAdminPagedSessionTokens, error) {
	routeValues := make(map[string]string)
	if args.SubjectDescriptor == nil || *args.SubjectDescriptor == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.SubjectDescriptor"}
	}
	routeValues["subjectDescriptor"] = *args.SubjectDescriptor

	queryParams := url.Values{}
	if args.PageSize != nil {
		queryParams.Add("pageSize", strconv.Itoa(*args.PageSize))
	}
	if args.ContinuationToken != nil {
		queryParams.Add("continuationToken", *args.ContinuationToken)
	}
	if args.IsPublic != nil {
		queryParams.Add("isPublic", strconv.FormatBool(*args.IsPublic))
	}
	locationId, _ := uuid.Parse("af68438b-ed04-4407-9eb6-f1dbae3f922e")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, "7.1-preview.1", routeValues, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue TokenAdminPagedSessionTokens
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the ListPersonalAccessTokens function
type ListPersonalAccessTokensArgs struct {
	// (required) The descriptor of the target user.
	SubjectDescriptor *string
	// (optional) The maximum number of results to return on each page.
	PageSize *int
	// (optional) An opaque data blob that allows the next page of data to resume immediately after where the previous page ended. The only reliable way to know if there is more data left is the presence of a continuation token.
	ContinuationToken *string
	// (optional) Set to false for PAT tokens and true for SSH tokens.
	IsPublic *bool
}

// [Preview API] Revokes the listed OAuth authorizations.
func (client *ClientImpl) RevokeAuthorizations(ctx context.Context, args RevokeAuthorizationsArgs) error {
	if args.Revocations == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.Revocations"}
	}
	queryParams := url.Values{}
	if args.IsPublic != nil {
		queryParams.Add("isPublic", strconv.FormatBool(*args.IsPublic))
	}
	body, marshalErr := json.Marshal(*args.Revocations)
	if marshalErr != nil {
		return marshalErr
	}
	locationId, _ := uuid.Parse("a9c08b2c-5466-4e22-8626-1ff304ffdf0f")
	_, err := client.Client.Send(ctx, http.MethodPost, locationId, "7.1-preview.1", nil, queryParams, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return err
	}

	return nil
}

// Arguments for the RevokeAuthorizations function
type RevokeAuthorizationsArgs struct {
	// (required) The list of objects containing the authorization IDs of the OAuth authorizations, such as session tokens retrieved by listed a users PATs, that should be revoked.
	Revocations *[]TokenAdminRevocation
	// (optional) Set to false for PAT tokens and true for SSH tokens.
	IsPublic *bool
}

// [Preview API] Gets the session token details of one personal access token (PAT) by its access token key.
// The route is POST only. It takes the key as the whole request body (a JSON string; an object with an
// accessTokenKey field is refused with "Parameter 'accessTokenKey' cannot be omitted") and isPublic as a query
// parameter (without it the route is not found: 404 "No HTTP resource was found"). A key that matches no token is
// answered with 200 and HasError set, SessionTokenError "authorizationNotFound". The answer for a key that does
// match a token has not been seen: the key is not the accessId or the authorizationId the token list shows.
func (client *ClientImpl) GetPersonalAccessToken(ctx context.Context, args GetPersonalAccessTokenArgs) (*TokenAdminSessionTokenResult, error) {
	if args.AccessTokenKey == nil || *args.AccessTokenKey == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.AccessTokenKey"}
	}
	queryParams := url.Values{}
	queryParams.Add("isPublic", strconv.FormatBool(args.IsPublic != nil && *args.IsPublic))
	body, marshalErr := json.Marshal(*args.AccessTokenKey)
	if marshalErr != nil {
		return nil, marshalErr
	}
	locationId, _ := uuid.Parse("11e3d37f-fa7e-4721-ab2d-2d931bd944c4")
	resp, err := client.Client.Send(ctx, http.MethodPost, locationId, "7.1-preview.1", nil, queryParams, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue TokenAdminSessionTokenResult
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetPersonalAccessToken function
type GetPersonalAccessTokenArgs struct {
	// (required) The access token key of the personal access token. Neither the accessId nor the authorizationId of
	// a listed token matched it when read live, so it is most likely the token value itself: treat it as a credential.
	AccessTokenKey *string
	// (optional) Set to false for PAT tokens and true for SSH tokens. Defaults to false.
	IsPublic *bool
}

// [Preview API] Revokes one personal access token (PAT) by its access token key.
// The route is POST only and takes the key and isPublic the way GetPersonalAccessToken does. That request shape is
// carried over from the lookup route; it has not been exercised against a live organisation, because revoking a
// token cannot be undone. An answer that reports HasError is returned as an error.
func (client *ClientImpl) RevokePersonalAccessToken(ctx context.Context, args RevokePersonalAccessTokenArgs) error {
	if args.AccessTokenKey == nil || *args.AccessTokenKey == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.AccessTokenKey"}
	}
	queryParams := url.Values{}
	queryParams.Add("isPublic", strconv.FormatBool(args.IsPublic != nil && *args.IsPublic))
	body, marshalErr := json.Marshal(*args.AccessTokenKey)
	if marshalErr != nil {
		return marshalErr
	}
	locationId, _ := uuid.Parse("55687c95-c811-41e7-889f-25afb03eda19")
	resp, err := client.Client.Send(ctx, http.MethodPost, locationId, "7.1-preview.1", nil, queryParams, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return err
	}

	// An empty answer is a success; an answer that reports an error is not.
	answer, readErr := io.ReadAll(resp.Body)
	if closeErr := resp.Body.Close(); readErr == nil {
		readErr = closeErr
	}
	if readErr != nil {
		return readErr
	}
	answer = bytes.TrimSpace(answer)
	if len(answer) == 0 {
		return nil
	}
	var responseValue TokenAdminSessionTokenResult
	if err := json.Unmarshal(answer, &responseValue); err != nil {
		return err
	}
	if responseValue.HasError != nil && *responseValue.HasError {
		reason := "unknown error"
		if responseValue.SessionTokenError != nil {
			reason = *responseValue.SessionTokenError
		}
		return fmt.Errorf("the service did not revoke the token: %s", reason)
	}
	return nil
}

// Arguments for the RevokePersonalAccessToken function
type RevokePersonalAccessTokenArgs struct {
	// (required) The access token key of the personal access token to revoke.
	AccessTokenKey *string
	// (optional) Set to false for PAT tokens and true for SSH tokens. Defaults to false.
	IsPublic *bool
}

// [Preview API] Lists the revocation rules of the organisation. The list of the test organisation is empty
// ({"count":0,"value":[]}), so the shape of a rule is taken from the create request.
func (client *ClientImpl) ListRevocationRules(ctx context.Context) (*[]TokenRevocationRule, error) {
	locationId, _ := uuid.Parse("03923358-d412-40ba-a63f-36a1836c7706")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, "7.1-preview.1", nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []TokenRevocationRule
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// [Preview API] Deletes one revocation rule. Deleting a rule lets the tokens it rejected work again.
func (client *ClientImpl) DeleteRevocationRule(ctx context.Context, args DeleteRevocationRuleArgs) error {
	if args.RuleId == nil || *args.RuleId == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.RuleId"}
	}
	routeValues := make(map[string]string)
	routeValues["ruleId"] = *args.RuleId

	locationId, _ := uuid.Parse("03923358-d412-40ba-a63f-36a1836c7706")
	_, err := client.Client.Send(ctx, http.MethodDelete, locationId, "7.1-preview.1", routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return err
	}

	return nil
}

// Arguments for the DeleteRevocationRule function
type DeleteRevocationRuleArgs struct {
	// (required) The id of the rule to delete.
	RuleId *string
}
