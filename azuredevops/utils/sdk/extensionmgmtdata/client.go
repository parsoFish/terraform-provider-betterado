// Package extensionmgmtdata is a small client for the extension management
// routes the vendored SDK fork does not expose: the data store (documents and
// collections), the audit log, the authorizations, the user policy and the
// requested extensions. It resolves the same resource area as the SDK's
// extensionmanagement client (extmgmt.dev.azure.com).
package extensionmgmtdata

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
)

// ResourceAreaID is the extension management resource area.
var ResourceAreaID = extensionmanagement.ResourceAreaId

const (
	apiVersion = "7.1-preview.1"

	jsonMediaType = "application/json"

	// Resource location ids (see the live route census of extmgmt.dev.azure.com).
	locationData               = "bbe06c18-1c8b-4fcd-b9c6-1535aaab8749"
	locationAuditLog           = "23a312e0-562d-42fb-a505-5a046b5635db"
	locationAuthorizations     = "f21cfc80-d2d2-4248-98bb-7820c74c4606"
	locationPolicies           = "e5cc8c09-407b-4867-8319-2ae3338cbf6f"
	locationRequestedAll       = "216b978f-b164-424e-ada2-b77561e842b7"
	locationRequestedExtension = "ba93e1f3-511c-4364-8b9c-eb98818f2e0b"
)

// Client reads and writes the routes described in the package comment.
type Client interface {
	// GetDocument returns one data-store document.
	GetDocument(ctx context.Context, args *DocumentArgs) (Document, error)
	// CreateDocument creates a document (POST); the service refuses an id that already exists.
	CreateDocument(ctx context.Context, args *WriteDocumentArgs) (Document, error)
	// SetDocument creates or replaces a document (PUT).
	SetDocument(ctx context.Context, args *WriteDocumentArgs) (Document, error)
	// DeleteDocument deletes one document.
	DeleteDocument(ctx context.Context, args *DocumentArgs) error
	// ListDocuments returns every document of a collection.
	ListDocuments(ctx context.Context, args *CollectionArgs) ([]Document, error)
	// GetAuditLog returns the install/update history of an extension. The
	// service answers a null body for an extension without history: the result
	// is then an empty (non-nil) log.
	GetAuditLog(ctx context.Context, args *ExtensionArgs) (*ExtensionAuditLog, error)
	// GetAuthorization returns the OAuth scopes an installed extension is authorised for.
	GetAuthorization(ctx context.Context, args *AuthorizationArgs) (*ExtensionAuthorization, error)
	// GetPolicy returns the extension install/request permission of a user.
	GetPolicy(ctx context.Context, args *PolicyArgs) (*ExtensionPolicy, error)
	// GetRequestedExtensions lists the extension requests of the organisation,
	// or only those of one extension when args names it.
	GetRequestedExtensions(ctx context.Context, args *RequestedExtensionsArgs) ([]RequestedExtension, error)
}

// ExtensionArgs names an installed extension.
type ExtensionArgs struct {
	PublisherName *string
	ExtensionName *string
}

// CollectionArgs names a data-store collection of an extension.
type CollectionArgs struct {
	PublisherName  *string
	ExtensionName  *string
	ScopeType      *string
	ScopeValue     *string
	CollectionName *string
}

// DocumentArgs names one data-store document.
type DocumentArgs struct {
	CollectionArgs
	DocumentID *string
}

// WriteDocumentArgs carries the document body to write. The body must be a
// JSON object; for Set the object's "id" selects the document.
type WriteDocumentArgs struct {
	CollectionArgs
	Document Document
}

// AuthorizationArgs names an extension authorization by registration id.
type AuthorizationArgs struct {
	ExtensionArgs
	RegistrationID *string
}

// PolicyArgs names the user whose policy is read ("me" for the caller).
type PolicyArgs struct {
	UserID *string
}

// RequestedExtensionsArgs optionally narrows the request listing to one extension.
type RequestedExtensionsArgs struct {
	PublisherName *string
	ExtensionName *string
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client for the extension management area of the connection.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, ResourceAreaID)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

func required(name string, v *string) (string, error) {
	if v == nil || *v == "" {
		return "", &azuredevops.ArgumentNilOrEmptyError{ArgumentName: name}
	}
	return *v, nil
}

func (c ExtensionArgs) routeValues() (map[string]string, error) {
	pub, err := required("args.PublisherName", c.PublisherName)
	if err != nil {
		return nil, err
	}
	ext, err := required("args.ExtensionName", c.ExtensionName)
	if err != nil {
		return nil, err
	}
	return map[string]string{"publisherName": pub, "extensionName": ext}, nil
}

func (c CollectionArgs) routeValues() (map[string]string, error) {
	rv, err := ExtensionArgs{PublisherName: c.PublisherName, ExtensionName: c.ExtensionName}.routeValues()
	if err != nil {
		return nil, err
	}
	for _, f := range []struct {
		name, key string
		value     *string
	}{
		{"args.ScopeType", "scopeType", c.ScopeType},
		{"args.ScopeValue", "scopeValue", c.ScopeValue},
		{"args.CollectionName", "collectionName", c.CollectionName},
	} {
		v, err := required(f.name, f.value)
		if err != nil {
			return nil, err
		}
		rv[f.key] = v
	}
	return rv, nil
}

func (c *ClientImpl) send(ctx context.Context, method, location string, routeValues map[string]string, body []byte) (*http.Response, error) {
	locationID, err := uuid.Parse(location)
	if err != nil {
		return nil, fmt.Errorf("invalid resource location id %q: %w", location, err)
	}
	var reader io.Reader // stays a nil interface when there is no body
	mediaType := ""
	if body != nil {
		reader = bytes.NewReader(body)
		mediaType = jsonMediaType
	}
	return c.Client.Send(ctx, method, locationID, apiVersion, routeValues, url.Values{}, reader, mediaType, jsonMediaType, nil)
}

func (c *ClientImpl) GetDocument(ctx context.Context, args *DocumentArgs) (Document, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	rv, err := args.CollectionArgs.routeValues()
	if err != nil {
		return nil, err
	}
	if rv["documentId"], err = required("args.DocumentID", args.DocumentID); err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, http.MethodGet, locationData, rv, nil)
	if err != nil {
		return nil, err
	}
	var doc Document
	if err := c.Client.UnmarshalBody(resp, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (c *ClientImpl) writeDocument(ctx context.Context, method string, args *WriteDocumentArgs) (Document, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if len(args.Document) == 0 {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Document"}
	}
	if !json.Valid(args.Document) {
		return nil, fmt.Errorf("args.Document is not valid JSON")
	}
	rv, err := args.CollectionArgs.routeValues()
	if err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, method, locationData, rv, args.Document)
	if err != nil {
		return nil, err
	}
	var doc Document
	if err := c.Client.UnmarshalBody(resp, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (c *ClientImpl) CreateDocument(ctx context.Context, args *WriteDocumentArgs) (Document, error) {
	return c.writeDocument(ctx, http.MethodPost, args)
}

func (c *ClientImpl) SetDocument(ctx context.Context, args *WriteDocumentArgs) (Document, error) {
	return c.writeDocument(ctx, http.MethodPut, args)
}

func (c *ClientImpl) DeleteDocument(ctx context.Context, args *DocumentArgs) error {
	if args == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	rv, err := args.CollectionArgs.routeValues()
	if err != nil {
		return err
	}
	if rv["documentId"], err = required("args.DocumentID", args.DocumentID); err != nil {
		return err
	}
	resp, err := c.send(ctx, http.MethodDelete, locationData, rv, nil)
	if err != nil {
		return err
	}
	return closeBody(resp)
}

func closeBody(resp *http.Response) error {
	if resp != nil && resp.Body != nil {
		return resp.Body.Close()
	}
	return nil
}

func (c *ClientImpl) ListDocuments(ctx context.Context, args *CollectionArgs) ([]Document, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	rv, err := args.routeValues()
	if err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, http.MethodGet, locationData, rv, nil)
	if err != nil {
		return nil, err
	}
	// The service answers a bare array; a {count, value} envelope is accepted as well.
	var raw json.RawMessage
	if err := c.Client.UnmarshalBody(resp, &raw); err != nil {
		return nil, err
	}
	return decodeDocumentList(raw)
}

func decodeDocumentList(raw json.RawMessage) ([]Document, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return []Document{}, nil
	}
	var docs []Document
	if err := json.Unmarshal(raw, &docs); err == nil {
		return docs, nil
	}
	var envelope struct {
		Value []Document `json:"value"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("unexpected document list payload: %w", err)
	}
	return envelope.Value, nil
}

func (c *ClientImpl) GetAuditLog(ctx context.Context, args *ExtensionArgs) (*ExtensionAuditLog, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	rv, err := args.routeValues()
	if err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, http.MethodGet, locationAuditLog, rv, nil)
	if err != nil {
		return nil, err
	}
	var log *ExtensionAuditLog
	if err := c.Client.UnmarshalBody(resp, &log); err != nil {
		return nil, err
	}
	if log == nil {
		log = &ExtensionAuditLog{}
	}
	return log, nil
}

func (c *ClientImpl) GetAuthorization(ctx context.Context, args *AuthorizationArgs) (*ExtensionAuthorization, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	rv, err := args.ExtensionArgs.routeValues()
	if err != nil {
		return nil, err
	}
	if rv["registrationId"], err = required("args.RegistrationID", args.RegistrationID); err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, http.MethodGet, locationAuthorizations, rv, nil)
	if err != nil {
		return nil, err
	}
	var auth ExtensionAuthorization
	if err := c.Client.UnmarshalBody(resp, &auth); err != nil {
		return nil, err
	}
	return &auth, nil
}

func (c *ClientImpl) GetPolicy(ctx context.Context, args *PolicyArgs) (*ExtensionPolicy, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	userID, err := required("args.UserID", args.UserID)
	if err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, http.MethodGet, locationPolicies, map[string]string{"userId": userID}, nil)
	if err != nil {
		return nil, err
	}
	var policy ExtensionPolicy
	if err := c.Client.UnmarshalBody(resp, &policy); err != nil {
		return nil, err
	}
	return &policy, nil
}

func (c *ClientImpl) GetRequestedExtensions(ctx context.Context, args *RequestedExtensionsArgs) ([]RequestedExtension, error) {
	location := locationRequestedAll
	rv := map[string]string{}
	if args != nil && (args.PublisherName != nil || args.ExtensionName != nil) {
		var err error
		if rv, err = (ExtensionArgs{PublisherName: args.PublisherName, ExtensionName: args.ExtensionName}).routeValues(); err != nil {
			return nil, err
		}
		location = locationRequestedExtension
	}
	resp, err := c.send(ctx, http.MethodGet, location, rv, nil)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := c.Client.UnmarshalBody(resp, &raw); err != nil {
		return nil, err
	}
	return decodeRequestedExtensions(raw)
}

// decodeRequestedExtensions accepts the shapes the two request routes use: a
// {count, value} envelope, a bare array, or one requested extension.
func decodeRequestedExtensions(raw json.RawMessage) ([]RequestedExtension, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return []RequestedExtension{}, nil
	}
	if trimmed[0] == '[' {
		var list []RequestedExtension
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("unexpected requested extensions payload: %w", err)
		}
		return list, nil
	}
	var probe struct {
		Value *[]RequestedExtension `json:"value"`
	}
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		return nil, fmt.Errorf("unexpected requested extensions payload: %w", err)
	}
	if probe.Value != nil {
		return *probe.Value, nil
	}
	var single RequestedExtension
	if err := json.Unmarshal(trimmed, &single); err != nil {
		return nil, fmt.Errorf("unexpected requested extensions payload: %w", err)
	}
	return []RequestedExtension{single}, nil
}
