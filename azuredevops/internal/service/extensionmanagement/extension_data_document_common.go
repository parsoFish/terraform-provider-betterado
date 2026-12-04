package extensionmanagement

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

const (
	// Defaults of the data-store scope of an extension: shared by everyone in the organisation.
	extensionDataDefaultScopeType  = "Default"
	extensionDataDefaultScopeValue = "Current"

	// Members the service reserves in every document.
	extensionDataIDMember   = "id"
	extensionDataEtagMember = "__etag"

	extensionDataIDSeparator = "/"
	extensionDataIDParts     = 6
)

// extensionDataKey addresses one document (or, with an empty DocumentID, one collection).
type extensionDataKey struct {
	PublisherName  string
	ExtensionName  string
	ScopeType      string
	ScopeValue     string
	CollectionName string
	DocumentID     string
}

// ID renders the Terraform id of a document:
// publisher/extension/scope_type/scope_value/collection/document_id.
func (k extensionDataKey) ID() string {
	return strings.Join([]string{k.PublisherName, k.ExtensionName, k.ScopeType, k.ScopeValue, k.CollectionName, k.DocumentID}, extensionDataIDSeparator)
}

// CollectionID renders the Terraform id of a collection:
// publisher/extension/scope_type/scope_value/collection.
func (k extensionDataKey) CollectionID() string {
	return strings.Join([]string{k.PublisherName, k.ExtensionName, k.ScopeType, k.ScopeValue, k.CollectionName}, extensionDataIDSeparator)
}

func (k extensionDataKey) collectionArgs() extensionmgmtdata.CollectionArgs {
	return extensionmgmtdata.CollectionArgs{
		PublisherName:  &k.PublisherName,
		ExtensionName:  &k.ExtensionName,
		ScopeType:      &k.ScopeType,
		ScopeValue:     &k.ScopeValue,
		CollectionName: &k.CollectionName,
	}
}

func (k extensionDataKey) documentArgs() *extensionmgmtdata.DocumentArgs {
	return &extensionmgmtdata.DocumentArgs{CollectionArgs: k.collectionArgs(), DocumentID: &k.DocumentID}
}

// parseExtensionDataDocumentID splits the import id of a document and rejects
// anything that is not exactly six non-empty segments.
func parseExtensionDataDocumentID(id string) (extensionDataKey, error) {
	parts := strings.Split(id, extensionDataIDSeparator)
	if len(parts) != extensionDataIDParts {
		return extensionDataKey{}, fmt.Errorf("expected an id of the form publisher/extension/scope_type/scope_value/collection/document_id, got %q", id)
	}
	for i, p := range parts {
		if strings.TrimSpace(p) == "" {
			return extensionDataKey{}, fmt.Errorf("segment %d of the id %q is empty", i+1, id)
		}
	}
	return extensionDataKey{
		PublisherName:  parts[0],
		ExtensionName:  parts[1],
		ScopeType:      parts[2],
		ScopeValue:     parts[3],
		CollectionName: parts[4],
		DocumentID:     parts[5],
	}, nil
}

// extensionDataDocument is a stored document split into its reserved members
// and the caller's own properties.
type extensionDataDocument struct {
	ID      string
	Etag    int64
	Content string // canonical JSON of the caller's own properties
}

// decodeExtensionDataObject parses a JSON object, keeping numbers exact.
func decodeExtensionDataObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("expected a JSON object, got null")
	}
	if dec.More() {
		return nil, errors.New("unexpected data after the JSON object")
	}
	return obj, nil
}

// encodeExtensionDataObject renders an object as compact JSON with sorted keys
// and no HTML escaping, so equal objects always render identically.
func encodeExtensionDataObject(obj map[string]any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(obj); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// extensionDataContentEqual reports whether two JSON object strings hold the same data.
func extensionDataContentEqual(a, b string) bool {
	objA, errA := decodeExtensionDataObject([]byte(a))
	objB, errB := decodeExtensionDataObject([]byte(b))
	if errA != nil || errB != nil {
		return false
	}
	encA, errA := encodeExtensionDataObject(objA)
	encB, errB := encodeExtensionDataObject(objB)
	return errA == nil && errB == nil && encA == encB
}

// splitExtensionDataDocument separates a stored document into id, etag and content.
func splitExtensionDataDocument(raw extensionmgmtdata.Document) (extensionDataDocument, error) {
	obj, err := decodeExtensionDataObject(raw)
	if err != nil {
		return extensionDataDocument{}, fmt.Errorf("the service returned a document that is not a JSON object: %w", err)
	}
	doc := extensionDataDocument{}
	if id, ok := obj[extensionDataIDMember]; ok {
		doc.ID = fmt.Sprint(id)
		delete(obj, extensionDataIDMember)
	}
	if etag, ok := obj[extensionDataEtagMember]; ok {
		n, ok := etag.(json.Number)
		if !ok {
			return extensionDataDocument{}, fmt.Errorf("the document's %s is %v, not a number", extensionDataEtagMember, etag)
		}
		v, err := n.Int64()
		if err != nil {
			return extensionDataDocument{}, fmt.Errorf("the document's %s %q is not an integer: %w", extensionDataEtagMember, n, err)
		}
		doc.Etag = v
		delete(obj, extensionDataEtagMember)
	}
	if doc.ID == "" {
		return extensionDataDocument{}, errors.New("the service returned a document without an id")
	}
	if doc.Content, err = encodeExtensionDataObject(obj); err != nil {
		return extensionDataDocument{}, err
	}
	return doc, nil
}

// buildExtensionDataBody renders the request body of a write: the caller's
// content plus the document id when one is known.
func buildExtensionDataBody(content, documentID string) (extensionmgmtdata.Document, error) {
	obj, err := decodeExtensionDataObject([]byte(content))
	if err != nil {
		return nil, fmt.Errorf("content is not a JSON object: %w", err)
	}
	for _, reserved := range []string{extensionDataIDMember, extensionDataEtagMember} {
		if _, ok := obj[reserved]; ok {
			return nil, fmt.Errorf("content must not set %q: it is managed by the service", reserved)
		}
	}
	if documentID != "" {
		obj[extensionDataIDMember] = documentID
	}
	body, err := encodeExtensionDataObject(obj)
	if err != nil {
		return nil, err
	}
	return extensionmgmtdata.Document(body), nil
}

// extensionDataClient returns the extension data client or a diagnostic-ready error.
func extensionDataClient(agg *client.AggregatedClient) (extensionmgmtdata.Client, error) {
	if agg == nil || agg.ExtensionMgmtDataClient == nil {
		return nil, errors.New("the provider was not configured with valid credentials")
	}
	return agg.ExtensionMgmtDataClient, nil
}

// ── validators ────────────────────────────────────────────────────────────────

// extensionDataContentValidator accepts a JSON object that leaves the reserved
// members to the service.
type extensionDataContentValidator struct{}

func (extensionDataContentValidator) Description(context.Context) string {
	return "must be a JSON object without the reserved members id and __etag"
}

func (v extensionDataContentValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (extensionDataContentValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := buildExtensionDataBody(req.ConfigValue.ValueString(), ""); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid document content", err.Error())
	}
}

// extensionDataSegmentValidator accepts a value that can be one URL path segment
// of the extension data routes: not blank, no slash.
type extensionDataSegmentValidator struct{}

func (extensionDataSegmentValidator) Description(context.Context) string {
	return "must not be blank and must not contain a slash"
}

func (v extensionDataSegmentValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (extensionDataSegmentValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	v := req.ConfigValue.ValueString()
	if strings.TrimSpace(v) == "" || strings.Contains(v, extensionDataIDSeparator) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", fmt.Sprintf("%q must not be blank and must not contain a slash.", v))
	}
}
