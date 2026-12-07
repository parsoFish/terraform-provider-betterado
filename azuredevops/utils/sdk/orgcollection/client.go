// Package orgcollection is a small client for the Organization area's
// Collections routes of the Azure DevOps VSSPS host
// (`_apis/Organization/Collections/...`): the collection record, its avatar and
// its property bag. The vendored SDK has none of them.
//
// On Azure DevOps Services only the `Me` alias is addressable for a read of the
// collection record (any other id is refused with VS850021), so the record of
// the collection the credentials belong to is read from Collections/Me; the
// avatar is read from Collections/{id}/Avatar with the real collection id.
// The property bag route is PATCH-only (GET answers 405), so the bag is read
// back from Collections/Me.properties.
package orgcollection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	apiVersion = "7.1-preview.1"

	// MeAlias addresses the collection the credentials belong to.
	MeAlias = "Me"

	orgHostPrefix    = "https://dev.azure.com/"
	orgVsspsTemplate = "https://vssps.dev.azure.com/%s"
	globalVsspsURL   = "https://app.vssps.visualstudio.com"

	// maxBodyBytes bounds how much of any response is read (an avatar is a few KB).
	maxBodyBytes = 8 << 20
	// maxErrorBodyBytes bounds how much of an error body is kept in an error.
	maxErrorBodyBytes = 2048
)

// Collection is the collection (the Azure DevOps organization) record.
type Collection struct {
	ID                 string                 `json:"id,omitempty"`
	Name               string                 `json:"name,omitempty"`
	Status             string                 `json:"status,omitempty"`
	Owner              string                 `json:"owner,omitempty"`
	TenantID           string                 `json:"tenantId,omitempty"`
	DateCreated        string                 `json:"dateCreated,omitempty"`
	LastUpdated        string                 `json:"lastUpdated,omitempty"`
	PreferredRegion    string                 `json:"preferredRegion,omitempty"`
	PreferredGeography string                 `json:"preferredGeography,omitempty"`
	Properties         map[string]interface{} `json:"properties,omitempty"`
}

// Image is a served avatar image.
type Image struct {
	Data        []byte
	ContentType string
}

// PropertyPatchOperation is one JSON Patch operation on the property bag.
type PropertyPatchOperation struct {
	Op    string      `json:"op"`
	Path  string      `json:"path"`
	Value interface{} `json:"value,omitempty"`
}

// Client reads and writes the collection record, avatar and property bag.
type Client interface {
	// GetCollection reads the record of the collection the credentials belong to.
	GetCollection(ctx context.Context) (*Collection, error)
	// GetCollectionWithProperties reads the same record with its property bag
	// filled in. The bag is not part of the default answer: the service returns
	// it only when asked for every property name, and it holds the organization's
	// own policy settings next to anything written through PatchProperties.
	GetCollectionWithProperties(ctx context.Context) (*Collection, error)
	// RenameCollection PATCHes the collection's name and returns the record the
	// service answers with, or nil when the answer carries none.
	RenameCollection(ctx context.Context, collectionID, name string) (*Collection, error)
	// TransferOwnership PATCHes the collection's owner to the identity with the
	// given id and returns the record the service answers with, or nil when the
	// answer carries none. The wire shape ({"owner": id}) mirrors the record's own
	// field and is not confirmed against a live transfer.
	TransferOwnership(ctx context.Context, collectionID, ownerID string) (*Collection, error)
	// GetAvatar reads the collection's avatar image.
	GetAvatar(ctx context.Context, collectionID string) (*Image, error)
	// SetAvatar uploads image (raw bytes) as the collection's avatar.
	SetAvatar(ctx context.Context, collectionID string, image []byte) error
	// DeleteAvatar resets the collection's avatar to the default.
	DeleteAvatar(ctx context.Context, collectionID string) error
	// PatchProperties PATCHes the property bag with a JSON Patch document.
	PatchProperties(ctx context.Context, collectionID string, operations []PropertyPatchOperation) error
}

// StatusError is returned for a non-2xx response.
type StatusError struct {
	Method     string
	StatusCode int
	Body       string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("organization collection %s: HTTP %d: %s", e.Method, e.StatusCode, e.Body)
}

// IsNotFound reports whether err is an HTTP 404 from the service.
func IsNotFound(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.StatusCode == http.StatusNotFound
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	// BaseURL is the VSSPS address without a trailing slash.
	BaseURL string
	// AuthHeader is the full Authorization header value ("Basic ...").
	AuthHeader string
	// HTTP is the transport; nil means http.DefaultClient.
	HTTP *http.Client
}

// NewClient builds a Client for the organization at organizationURL
// (https://dev.azure.com/<org>), using authHeader for authentication.
func NewClient(organizationURL, authHeader string) Client {
	return &ClientImpl{BaseURL: VsspsBaseURL(organizationURL), AuthHeader: authHeader}
}

// VsspsBaseURL returns the organization-specific VSSPS address for an
// organization URL of the form https://dev.azure.com/<org>[/...], or the global
// VSSPS address when the URL does not have that form.
func VsspsBaseURL(organizationURL string) string {
	s := strings.TrimRight(organizationURL, "/")
	if len(s) > len(orgHostPrefix) && strings.EqualFold(s[:len(orgHostPrefix)], orgHostPrefix) {
		rest := s[len(orgHostPrefix):]
		if idx := strings.Index(rest, "/"); idx >= 0 {
			rest = rest[:idx]
		}
		if rest != "" {
			return fmt.Sprintf(orgVsspsTemplate, strings.ToLower(rest))
		}
	}
	return globalVsspsURL
}

func (c *ClientImpl) collectionURL(collectionID, suffix string, query url.Values) (string, error) {
	if strings.TrimSpace(collectionID) == "" {
		return "", errors.New("organization collection client: collection id is empty")
	}
	if c.BaseURL == "" {
		return "", errors.New("organization collection client has no base URL")
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("api-version", apiVersion)
	return fmt.Sprintf("%s/_apis/Organization/Collections/%s%s?%s", strings.TrimRight(c.BaseURL, "/"), url.PathEscape(collectionID), suffix, query.Encode()), nil
}

type collectionResponse struct {
	data        []byte
	contentType string
}

func (c *ClientImpl) do(ctx context.Context, method, target, accept, bodyType string, body []byte) (*collectionResponse, error) {
	if c.AuthHeader == "" {
		return nil, errors.New("organization collection client has no credentials")
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, fmt.Errorf("organization collection %s: building request: %w", method, err)
	}
	req.Header.Set("Authorization", c.AuthHeader)
	req.Header.Set("Accept", accept)
	if body != nil {
		req.Header.Set("Content-Type", bodyType)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("organization collection %s: %w", method, err)
	}
	defer resp.Body.Close() //nolint:errcheck
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("organization collection %s: reading response: %w", method, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := data
		if len(snippet) > maxErrorBodyBytes {
			snippet = snippet[:maxErrorBodyBytes]
		}
		return nil, &StatusError{Method: method, StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(snippet))}
	}
	return &collectionResponse{data: data, contentType: resp.Header.Get("Content-Type")}, nil
}

// GetCollection reads Collections/Me.
func (c *ClientImpl) GetCollection(ctx context.Context) (*Collection, error) {
	return c.getMe(ctx, nil)
}

// GetCollectionWithProperties reads Collections/Me with the property bag.
func (c *ClientImpl) GetCollectionWithProperties(ctx context.Context) (*Collection, error) {
	return c.getMe(ctx, url.Values{"propertyNames": {"*"}})
}

func (c *ClientImpl) getMe(ctx context.Context, query url.Values) (*Collection, error) {
	target, err := c.collectionURL(MeAlias, "", query)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, http.MethodGet, target, "application/json", "", nil)
	if err != nil {
		return nil, err
	}
	var collection Collection
	if err := json.Unmarshal(resp.data, &collection); err != nil {
		return nil, fmt.Errorf("organization collection GET: decoding response: %w", err)
	}
	if collection.ID == "" {
		return nil, errors.New("organization collection GET: the response carries no collection id")
	}
	return &collection, nil
}

// RenameCollection PATCHes the collection's name.
func (c *ClientImpl) RenameCollection(ctx context.Context, collectionID, name string) (*Collection, error) {
	return c.patchCollection(ctx, collectionID, struct {
		Name string `json:"name"`
	}{Name: name})
}

// TransferOwnership PATCHes the collection's owner.
func (c *ClientImpl) TransferOwnership(ctx context.Context, collectionID, ownerID string) (*Collection, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, errors.New("organization collection PATCH: owner id is empty")
	}
	return c.patchCollection(ctx, collectionID, struct {
		Owner string `json:"owner"`
	}{Owner: ownerID})
}

// patchCollection PATCHes the collection record with a partial record. It
// returns the record the service answers with, or nil when the answer is not one.
func (c *ClientImpl) patchCollection(ctx context.Context, collectionID string, partial interface{}) (*Collection, error) {
	target, err := c.collectionURL(collectionID, "", nil)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(partial)
	if err != nil {
		return nil, fmt.Errorf("organization collection PATCH: encoding body: %w", err)
	}
	resp, err := c.do(ctx, http.MethodPatch, target, "application/json", "application/json", body)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(resp.data)) == 0 {
		return nil, nil
	}
	var collection Collection
	if err := json.Unmarshal(resp.data, &collection); err != nil || collection.ID == "" {
		return nil, nil //nolint:nilerr // an answer that is not a collection record carries no state: the caller polls
	}
	return &collection, nil
}

// GetAvatar reads Collections/{id}/Avatar as raw image bytes.
func (c *ClientImpl) GetAvatar(ctx context.Context, collectionID string) (*Image, error) {
	target, err := c.collectionURL(collectionID, "/Avatar", url.Values{"format": {"png"}})
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, http.MethodGet, target, "image/png", "", nil)
	if err != nil {
		return nil, err
	}
	if len(resp.data) == 0 {
		return nil, errors.New("organization collection avatar GET: the response was empty")
	}
	contentType := resp.contentType
	if idx := strings.Index(contentType, ";"); idx >= 0 {
		contentType = contentType[:idx]
	}
	return &Image{Data: resp.data, ContentType: strings.TrimSpace(contentType)}, nil
}

// SetAvatar uploads the image as the collection's avatar. The route takes a bare
// JSON string holding the base64-encoded image (verified live: a JSON object with a
// value field, or a raw image body, is refused).
func (c *ClientImpl) SetAvatar(ctx context.Context, collectionID string, image []byte) error {
	if len(image) == 0 {
		return errors.New("organization collection avatar PUT: the image is empty")
	}
	target, err := c.collectionURL(collectionID, "/Avatar", nil)
	if err != nil {
		return err
	}
	body, err := json.Marshal(image)
	if err != nil {
		return fmt.Errorf("organization collection avatar PUT: encoding body: %w", err)
	}
	_, err = c.do(ctx, http.MethodPut, target, "application/json", "application/json", body)
	return err
}

// DeleteAvatar resets the collection's avatar to the default one.
func (c *ClientImpl) DeleteAvatar(ctx context.Context, collectionID string) error {
	target, err := c.collectionURL(collectionID, "/Avatar", nil)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodDelete, target, "application/json", "", nil)
	return err
}

// PatchProperties PATCHes Collections/{id}/Properties with a JSON Patch document.
func (c *ClientImpl) PatchProperties(ctx context.Context, collectionID string, operations []PropertyPatchOperation) error {
	if len(operations) == 0 {
		return errors.New("organization collection properties PATCH: no operations")
	}
	target, err := c.collectionURL(collectionID, "/Properties", nil)
	if err != nil {
		return err
	}
	body, err := json.Marshal(operations)
	if err != nil {
		return fmt.Errorf("organization collection properties PATCH: encoding body: %w", err)
	}
	_, err = c.do(ctx, http.MethodPatch, target, "application/json", "application/json-patch+json", body)
	return err
}
