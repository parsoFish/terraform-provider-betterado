// Package oauthwhitelist: the client of the OAuthWhitelist routes of the
// organisation's vssps host, the list of OAuth applications allowed to reach an
// organisation that has turned third-party OAuth access off.
//
// Only the list has been read live (GET answers 200 with {"count":0,"value":[]}
// for the test organisation, under 7.1-preview.1 only: a plain 7.1 is refused as
// a preview route). The entries are therefore untyped: no entry has ever been
// seen, and a write to this list changes who can get into the organisation, so
// the client only reads.
package oauthwhitelist

import (
	"context"
	"fmt"
	"net/http"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// apiVersion is the version the route is served under (preview only).
	apiVersion = "7.1-preview.1"

	entriesPath = "/_apis/OAuthWhitelist/OAuthWhitelistEntries"
)

// Entry is one whitelist entry as the service sends and takes it.
type Entry map[string]interface{}

type Client interface {
	// Lists the entries of the whitelist.
	ListEntries(context.Context) (*[]Entry, error)
}

type ClientImpl struct {
	Client azuredevops.Client
	// BaseUrl is the vssps base URL the requests go to, without a trailing slash.
	BaseUrl string
}

// NewClient binds a client to the vssps host of the connection's organisation.
func NewClient(connection *azuredevops.Connection) Client {
	client, baseUrl := connection.GetVsspsClient()
	return &ClientImpl{Client: *client, BaseUrl: baseUrl}
}

func (client *ClientImpl) ListEntries(ctx context.Context) (*[]Entry, error) {
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+entriesPath, apiVersion, nil)
	if err != nil {
		return nil, err
	}
	entries := []Entry{}
	if len(raw) > 0 {
		if err := client.Client.UnmarshalCollectionJson(raw, &entries); err != nil {
			return nil, fmt.Errorf("decoding the whitelist entries: %w", err)
		}
	}
	return &entries, nil
}
