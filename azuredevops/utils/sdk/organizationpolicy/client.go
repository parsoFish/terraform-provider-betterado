// Package organizationpolicy is a small client for the organisation policies of
// Azure DevOps Services (public projects, third-party OAuth access, SSH, ...).
//
// The service serves them through three routes of the OrganizationPolicy area:
//
//   - PolicyInformation/{policyName} (GET): the description and the
//     documentation link of a policy. It answers 200 for any name, with the
//     description and the link empty for a name it does not know.
//   - Policies/{policyName}: the write route. It allows PATCH only (a GET is
//     answered 405 with "Allow: PATCH").
//   - PoliciesBatch: the documented read route. It answers 404 to GET and to
//     POST on every host of the organisation, so the values are read from the
//     data provider that the organisation settings page itself uses
//     (Contribution/HierarchyQuery, ms.vss-admin-web.organization-policies-data-provider).
//
// The data provider lists the policies the settings page shows for the
// organisation. A policy it does not list cannot be read here and is reported
// with ErrPolicyNotListed.
package organizationpolicy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// apiVersion is the preview version the routes are served under.
	apiVersion = "7.1-preview.1"

	policiesLocationID             = "d0ab077b-1b97-4f78-984c-cfe2d248fc79"
	policyInformationLocationID    = "222af71b-7280-4a95-80e4-dcb0deeac834"
	hierarchyQueryLocationID       = "3353e165-a11e-43aa-9d88-14f2bb09b6d9"
	policiesDataProviderID         = "ms.vss-admin-web.organization-policies-data-provider"
	policiesSettingsPageRouteID    = "ms.vss-admin-web.collection-admin-hub-route"
	policiesSettingsPagePivot      = "organizationPolicy"
	policiesSettingsPageController = "ContributedPage"
	policiesSettingsPageAction     = "Execute"
)

// ErrPolicyNotListed is returned when the organisation's policy list does not
// contain the policy, so its value cannot be read.
var ErrPolicyNotListed = errors.New("the policy is not in the organisation's policy list")

// Policy is the state of one organisation policy.
type Policy struct {
	Name string
	// Value is the value set for the organisation, in the orientation the
	// service stores it: for a Disallow* policy true means "disallowed".
	Value bool
	// EffectiveValue is the value the service enforces after the policy
	// inherited from the parent scope is applied. The service reports it for
	// a Disallow* policy as the negation of the stored value.
	EffectiveValue bool
	// IsValueUndefined is true while the organisation has not set a value of
	// its own and the policy follows its default.
	IsValueUndefined bool
}

// Information describes what a policy controls.
type Information struct {
	Name         string
	Description  string
	MoreInfoLink string
}

// Client reads and writes the organisation policies.
type Client interface {
	GetPolicy(ctx context.Context, name string) (*Policy, error)
	GetPolicyInformation(ctx context.Context, name string) (*Information, error)
	SetPolicy(ctx context.Context, name string, value bool) error
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
	// BaseURL is the organisation URL, used to build the settings page the
	// policy data provider is asked for.
	BaseURL string
}

// NewClient builds a Client on a connection bound to the organisation's base URL.
func NewClient(connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl), BaseURL: connection.BaseUrl}
}

// UnavailableClient answers every call with Err.
type UnavailableClient struct{ Err error }

func (u UnavailableClient) err() error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("organization policies are not available")
}

// GetPolicy implements Client.
func (u UnavailableClient) GetPolicy(context.Context, string) (*Policy, error) { return nil, u.err() }

// GetPolicyInformation implements Client.
func (u UnavailableClient) GetPolicyInformation(context.Context, string) (*Information, error) {
	return nil, u.err()
}

// SetPolicy implements Client.
func (u UnavailableClient) SetPolicy(context.Context, string, bool) error { return u.err() }

type wirePolicy struct {
	Name             string `json:"name"`
	Value            bool   `json:"value"`
	EffectiveValue   bool   `json:"effectiveValue"`
	IsValueUndefined bool   `json:"isValueUndefined"`
}

type wirePolicyEntry struct {
	Policy wirePolicy `json:"policy"`
}

type wireProviderData struct {
	Policies map[string][]wirePolicyEntry `json:"policies"`
}

type wireHierarchyResult struct {
	DataProviders map[string]json.RawMessage `json:"dataProviders"`
}

// GetPolicy implements Client.
func (c *ClientImpl) GetPolicy(ctx context.Context, name string) (*Policy, error) {
	if strings.TrimSpace(name) == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "name"}
	}
	loc, err := uuid.Parse(hierarchyQueryLocationID)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(c.policiesQuery())
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodPost, loc, apiVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, fmt.Errorf("querying the organisation policies: %w", err)
	}
	var result wireHierarchyResult
	if err := c.Client.UnmarshalBody(resp, &result); err != nil {
		return nil, fmt.Errorf("decoding the organisation policies: %w", err)
	}
	raw, ok := result.DataProviders[policiesDataProviderID]
	if !ok || len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("the service returned no organisation policies (data provider %s is empty)", policiesDataProviderID)
	}
	var data wireProviderData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("decoding the organisation policies: %w", err)
	}
	for _, entries := range data.Policies {
		for _, entry := range entries {
			if entry.Policy.Name == name {
				return &Policy{
					Name:             entry.Policy.Name,
					Value:            entry.Policy.Value,
					EffectiveValue:   entry.Policy.EffectiveValue,
					IsValueUndefined: entry.Policy.IsValueUndefined,
				}, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrPolicyNotListed, name)
}

// policiesQuery is the request of the settings page's policy data provider.
func (c *ClientImpl) policiesQuery() map[string]any {
	return map[string]any{
		"contributionIds": []string{policiesDataProviderID},
		"dataProviderContext": map[string]any{
			"properties": map[string]any{
				"sourcePage": map[string]any{
					"url":     strings.TrimRight(c.BaseURL, "/") + "/_settings/" + policiesSettingsPagePivot,
					"routeId": policiesSettingsPageRouteID,
					"routeValues": map[string]string{
						"adminPivot": policiesSettingsPagePivot,
						"controller": policiesSettingsPageController,
						"action":     policiesSettingsPageAction,
					},
				},
			},
		},
	}
}

// GetPolicyInformation implements Client.
func (c *ClientImpl) GetPolicyInformation(ctx context.Context, name string) (*Information, error) {
	if strings.TrimSpace(name) == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "name"}
	}
	loc, err := uuid.Parse(policyInformationLocationID)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, map[string]string{"policyName": url.PathEscape(name)}, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, fmt.Errorf("reading the information of policy %q: %w", name, err)
	}
	var wire struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		MoreInfoLink string `json:"moreInfoLink"`
	}
	if err := c.Client.UnmarshalBody(resp, &wire); err != nil {
		return nil, fmt.Errorf("decoding the information of policy %q: %w", name, err)
	}
	return &Information{Name: name, Description: wire.Description, MoreInfoLink: wire.MoreInfoLink}, nil
}

// SetPolicy implements Client. The body {"policy":{"name":...,"value":...}} is
// the shape of the web client's call; it has not been confirmed against the
// live service, because no write was made to the organisation while the client
// was built (every policy governs how people or tokens get in).
func (c *ClientImpl) SetPolicy(ctx context.Context, name string, value bool) error {
	if strings.TrimSpace(name) == "" {
		return &azuredevops.ArgumentNilError{ArgumentName: "name"}
	}
	loc, err := uuid.Parse(policiesLocationID)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"policy": map[string]any{"name": name, "value": value}})
	if err != nil {
		return err
	}
	resp, err := c.Client.Send(ctx, http.MethodPatch, loc, apiVersion, map[string]string{"policyName": url.PathEscape(name)}, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return fmt.Errorf("setting policy %q: %w", name, err)
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return nil
}
