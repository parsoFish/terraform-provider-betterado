package organization

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// organizationRoutesAPIVersion is the version the Organization routes are served under (preview only:
	// a plain 7.1 is refused as a preview route).
	organizationRoutesAPIVersion = "7.1-preview.1"

	collectionsPath   = "/_apis/Organization/Collections"
	organizationsPath = "/_apis/Organization/Organizations"
)

func (c ClientImpl) GetCurrentOrganization(ctx context.Context) (*Account, error) {
	raw, err := c.Vssps.SendJson(ctx, http.MethodGet, c.VsspsUrl+organizationsPath+"/me", organizationRoutesAPIVersion, nil)
	if err != nil {
		return nil, err
	}
	var account Account
	if err := json.Unmarshal(raw, &account); err != nil {
		return nil, fmt.Errorf("decoding the account: %w", err)
	}
	return &account, nil
}

// Arguments for the CreateCollection function
type CreateCollectionArgs struct {
	// (required) The collection to create; Name is required.
	Collection *CollectionSpec
}

func (c ClientImpl) CreateCollection(ctx context.Context, args CreateCollectionArgs) (*Organization, error) {
	if args.Collection == nil || args.Collection.Name == nil || strings.TrimSpace(*args.Collection.Name) == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Collection.Name"}
	}
	return c.sendCollection(ctx, http.MethodPost, c.VsspsUrl+collectionsPath, args.Collection)
}

// Arguments for the UpdateCollection function
type UpdateCollectionArgs struct {
	// (required) The collection id.
	CollectionId *string
	// (required) The fields to change; a nil field is left as it is.
	Collection *CollectionSpec
}

func (c ClientImpl) UpdateCollection(ctx context.Context, args UpdateCollectionArgs) (*Organization, error) {
	if err := requireId("args.CollectionId", args.CollectionId); err != nil {
		return nil, err
	}
	if args.Collection == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Collection"}
	}
	return c.sendCollection(ctx, http.MethodPatch, c.collectionUrl(*args.CollectionId, ""), args.Collection)
}

// Arguments for the DeleteCollection function
type DeleteCollectionArgs struct {
	// (required) The collection id.
	CollectionId *string
}

func (c ClientImpl) DeleteCollection(ctx context.Context, args DeleteCollectionArgs) error {
	if err := requireId("args.CollectionId", args.CollectionId); err != nil {
		return err
	}
	_, err := c.Vssps.SendJson(ctx, http.MethodDelete, c.collectionUrl(*args.CollectionId, ""), organizationRoutesAPIVersion, nil)
	return err
}

// sendCollection sends a collection write and decodes the collection in the
// answer; nil when the service answers with no body.
func (c ClientImpl) sendCollection(ctx context.Context, method, target string, spec *CollectionSpec) (*Organization, error) {
	raw, err := c.Vssps.SendJson(ctx, method, target, organizationRoutesAPIVersion, spec)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var collection Organization
	if err := json.Unmarshal(raw, &collection); err != nil {
		return nil, fmt.Errorf("decoding the collection: %w", err)
	}
	return &collection, nil
}

func (c ClientImpl) collectionUrl(id, suffix string) string {
	return c.VsspsUrl + collectionsPath + "/" + url.PathEscape(id) + suffix
}

func (c ClientImpl) organizationUrl(id, suffix string) string {
	return c.VsspsUrl + organizationsPath + "/" + url.PathEscape(id) + suffix
}

func jsonEncode(value interface{}) ([]byte, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encoding the request body: %w", err)
	}
	return payload, nil
}

func requireId(name string, id *string) error {
	if id == nil || strings.TrimSpace(*id) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: name}
	}
	return nil
}
