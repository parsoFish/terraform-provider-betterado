// Package oauthauthorizations is a small client for the delegated OAuth
// authorizations of a user (GET _apis/DelegatedAuth/Authorizations/{userId} on
// the organisation's vssps host) and for the signed-in user's identifier. The
// vendored SDK carries the models (delegatedauthorization) but no client
// methods. Requests go to an explicit URL, so no resource-area discovery (an
// OPTIONS probe that can answer 401 on vssps for a PAT scoped to one
// organisation) is issued.
package oauthauthorizations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
)

const (
	// authorizationsAPIVersion is the released version of the Authorizations route.
	authorizationsAPIVersion = "7.1"
	// profileAPIVersion is the version of the profile route the provider's profile data source uses.
	profileAPIVersion = "7.1-preview.3"

	authorizationsPath = "/_apis/DelegatedAuth/Authorizations/"
	currentProfilePath = "/_apis/profile/profiles/me"
)

// Client reads the delegated OAuth authorizations of a user.
type Client interface {
	// ListAuthorizations returns the authorizations a user has granted. The
	// service answers an empty list for a user that has granted none.
	ListAuthorizations(ctx context.Context, userID uuid.UUID) ([]delegatedauthorization.Authorization, error)
	// CurrentUserID returns the identifier of the signed-in user.
	CurrentUserID(ctx context.Context) (uuid.UUID, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client  azuredevops.Client
	BaseURL string
}

// NewClient builds a Client on a connection bound to the vssps host of the organisation.
func NewClient(connection *azuredevops.Connection) Client {
	return NewClientWithBaseURL(connection, connection.BaseUrl)
}

// NewClientWithBaseURL builds a Client on an explicit base URL, authenticating as the connection does.
func NewClientWithBaseURL(connection *azuredevops.Connection, baseURL string) Client {
	bound := &azuredevops.Connection{
		AuthProvider:            connection.AuthProvider,
		BaseUrl:                 baseURL,
		UserAgent:               connection.UserAgent,
		SuppressFedAuthRedirect: connection.SuppressFedAuthRedirect,
		ForceMsaPassThrough:     connection.ForceMsaPassThrough,
		Timeout:                 connection.Timeout,
		TlsConfig:               connection.TlsConfig,
	}
	return &ClientImpl{Client: *bound.GetClientByUrl(baseURL), BaseURL: strings.TrimRight(baseURL, "/")}
}

// UnavailableClient answers every call with Err. It stands in where the
// organisation has no vssps host (Azure DevOps Server).
type UnavailableClient struct{ Err error }

func (u UnavailableClient) failure() error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("OAuth authorizations are not available")
}

// ListAuthorizations implements Client.
func (u UnavailableClient) ListAuthorizations(context.Context, uuid.UUID) ([]delegatedauthorization.Authorization, error) {
	return nil, u.failure()
}

// CurrentUserID implements Client.
func (u UnavailableClient) CurrentUserID(context.Context) (uuid.UUID, error) {
	return uuid.Nil, u.failure()
}

// get issues one GET and returns the response body without its byte-order mark.
func (c *ClientImpl) get(ctx context.Context, path, apiVersion string) ([]byte, error) {
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, c.BaseURL+path, apiVersion, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the response: %w", err)
	}
	return []byte(strings.TrimPrefix(strings.TrimSpace(string(raw)), "\xef\xbb\xbf")), nil
}

// ListAuthorizations implements Client.
func (c *ClientImpl) ListAuthorizations(ctx context.Context, userID uuid.UUID) ([]delegatedauthorization.Authorization, error) {
	if userID == uuid.Nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "userID"}
	}
	raw, err := c.get(ctx, authorizationsPath+userID.String(), authorizationsAPIVersion)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return []delegatedauthorization.Authorization{}, nil
	}
	var envelope struct {
		Value []delegatedauthorization.Authorization `json:"value"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("decoding the authorizations: %w", err)
	}
	if envelope.Value == nil {
		return []delegatedauthorization.Authorization{}, nil
	}
	return envelope.Value, nil
}

// CurrentUserID implements Client.
func (c *ClientImpl) CurrentUserID(ctx context.Context) (uuid.UUID, error) {
	raw, err := c.get(ctx, currentProfilePath, profileAPIVersion)
	if err != nil {
		return uuid.Nil, err
	}
	var profile struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &profile); err != nil {
		return uuid.Nil, fmt.Errorf("decoding the signed-in user's profile: %w", err)
	}
	id, err := uuid.Parse(profile.ID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("the signed-in user's profile carries no valid identifier: %w", err)
	}
	return id, nil
}
