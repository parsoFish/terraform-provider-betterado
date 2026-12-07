package organization

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	defaultImageMediaType = "image/png"
	jsonPatchMediaType    = "application/json-patch+json"
	avatarSuffix          = "/Avatar"
	logoSuffix            = "/Logo"
	propertiesSuffix      = "/Properties"
)

// Arguments for the UpdateCollectionProperties function
type UpdateCollectionPropertiesArgs struct {
	// (required) The collection id.
	CollectionId *string
	// (required) The changes, applied in order.
	Operations *[]PropertyOperation
}

func (c ClientImpl) UpdateCollectionProperties(ctx context.Context, args UpdateCollectionPropertiesArgs) error {
	if err := requireId("args.CollectionId", args.CollectionId); err != nil {
		return err
	}
	return c.patchProperties(ctx, c.collectionUrl(*args.CollectionId, propertiesSuffix), args.Operations)
}

// Arguments for the UpdateOrganizationProperties function
type UpdateOrganizationPropertiesArgs struct {
	// (required) The account id.
	OrganizationId *string
	// (required) The changes, applied in order.
	Operations *[]PropertyOperation
}

func (c ClientImpl) UpdateOrganizationProperties(ctx context.Context, args UpdateOrganizationPropertiesArgs) error {
	if err := requireId("args.OrganizationId", args.OrganizationId); err != nil {
		return err
	}
	return c.patchProperties(ctx, c.organizationUrl(*args.OrganizationId, propertiesSuffix), args.Operations)
}

// patchProperties sends the operations as a JSON Patch document, the form the
// Properties routes of the service family take.
func (c ClientImpl) patchProperties(ctx context.Context, target string, operations *[]PropertyOperation) error {
	if operations == nil || len(*operations) == 0 {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Operations"}
	}
	patch := make([]map[string]interface{}, 0, len(*operations))
	for _, operation := range *operations {
		op := strings.ToLower(operation.Op)
		if op != "add" && op != "replace" && op != "remove" {
			return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Operations[].Op (add, replace or remove)"}
		}
		if strings.TrimSpace(operation.Name) == "" {
			return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Operations[].Name"}
		}
		entry := map[string]interface{}{"op": op, "path": "/" + strings.TrimPrefix(operation.Name, "/")}
		if op != "remove" {
			entry["value"] = operation.Value
		}
		patch = append(patch, entry)
	}
	payload, err := jsonEncode(patch)
	if err != nil {
		return err
	}
	_, err = c.Vssps.SendRaw(ctx, http.MethodPatch, target, organizationRoutesAPIVersion, bytes.NewReader(payload), jsonPatchMediaType, "application/json")
	return err
}

// Arguments for the GetCollectionAvatar function
type GetCollectionAvatarArgs struct {
	// (required) The collection id (not "me").
	CollectionId *string
}

func (c ClientImpl) GetCollectionAvatar(ctx context.Context, args GetCollectionAvatarArgs) ([]byte, error) {
	if err := requireId("args.CollectionId", args.CollectionId); err != nil {
		return nil, err
	}
	return c.Vssps.SendRaw(ctx, http.MethodGet, c.collectionUrl(*args.CollectionId, avatarSuffix), organizationRoutesAPIVersion, nil, "", defaultImageMediaType)
}

// Arguments for the SetCollectionAvatar function
type SetCollectionAvatarArgs struct {
	// (required) The collection id.
	CollectionId *string
	// (required) The image.
	Image *[]byte
	// (optional) The media type of the image. Defaults to image/png.
	MediaType *string
}

func (c ClientImpl) SetCollectionAvatar(ctx context.Context, args SetCollectionAvatarArgs) error {
	if err := requireId("args.CollectionId", args.CollectionId); err != nil {
		return err
	}
	return c.putImage(ctx, c.collectionUrl(*args.CollectionId, avatarSuffix), args.Image, args.MediaType)
}

// Arguments for the DeleteCollectionAvatar function
type DeleteCollectionAvatarArgs struct {
	// (required) The collection id.
	CollectionId *string
}

func (c ClientImpl) DeleteCollectionAvatar(ctx context.Context, args DeleteCollectionAvatarArgs) error {
	if err := requireId("args.CollectionId", args.CollectionId); err != nil {
		return err
	}
	_, err := c.Vssps.SendJson(ctx, http.MethodDelete, c.collectionUrl(*args.CollectionId, avatarSuffix), organizationRoutesAPIVersion, nil)
	return err
}

// Arguments for the GetOrganizationLogo function
type GetOrganizationLogoArgs struct {
	// (required) The account id.
	OrganizationId *string
}

func (c ClientImpl) GetOrganizationLogo(ctx context.Context, args GetOrganizationLogoArgs) ([]byte, error) {
	if err := requireId("args.OrganizationId", args.OrganizationId); err != nil {
		return nil, err
	}
	return c.Vssps.SendRaw(ctx, http.MethodGet, c.organizationUrl(*args.OrganizationId, logoSuffix), organizationRoutesAPIVersion, nil, "", defaultImageMediaType)
}

// Arguments for the SetOrganizationLogo function
type SetOrganizationLogoArgs struct {
	// (required) The account id.
	OrganizationId *string
	// (required) The image.
	Image *[]byte
	// (optional) The media type of the image. Defaults to image/png.
	MediaType *string
}

func (c ClientImpl) SetOrganizationLogo(ctx context.Context, args SetOrganizationLogoArgs) error {
	if err := requireId("args.OrganizationId", args.OrganizationId); err != nil {
		return err
	}
	return c.putImage(ctx, c.organizationUrl(*args.OrganizationId, logoSuffix), args.Image, args.MediaType)
}

// Arguments for the DeleteOrganizationLogo function
type DeleteOrganizationLogoArgs struct {
	// (required) The account id.
	OrganizationId *string
}

func (c ClientImpl) DeleteOrganizationLogo(ctx context.Context, args DeleteOrganizationLogoArgs) error {
	if err := requireId("args.OrganizationId", args.OrganizationId); err != nil {
		return err
	}
	_, err := c.Vssps.SendJson(ctx, http.MethodDelete, c.organizationUrl(*args.OrganizationId, logoSuffix), organizationRoutesAPIVersion, nil)
	return err
}

func (c ClientImpl) putImage(ctx context.Context, target string, image *[]byte, mediaType *string) error {
	if image == nil || len(*image) == 0 {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Image"}
	}
	contentType := defaultImageMediaType
	if mediaType != nil && strings.TrimSpace(*mediaType) != "" {
		contentType = *mediaType
	}
	_, err := c.Vssps.SendRaw(ctx, http.MethodPut, target, organizationRoutesAPIVersion, bytes.NewReader(*image), contentType, "application/json")
	return err
}
