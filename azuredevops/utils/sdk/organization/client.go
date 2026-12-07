package organization

import (
	"context"
	"fmt"
	"net/http"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// This API is not publicly released, and the client is generated based on the
// API:https://<orgName>.vssps.visualstudio.com/_apis/Organization/Collections/me
//
// GetOrganization is the original method. The others work on the organisation
// of the connection by explicit URL on its vssps host, without a resource-area
// lookup (see azuredevops.Connection.GetVsspsClient). What the service answers,
// read live, is on each method; the writes (collection, avatar, logo and
// property updates) have not been exercised against a live organisation: they
// change what the organisation is called, who owns it and how it looks.

const baseUrl = "https://%s.vssps.visualstudio.com/_apis/Organization/Collections/me"

type Client interface {
	GetOrganization(ctx context.Context, organizationName string) (*Organization, error)

	// GetCurrentOrganization reads Organizations/me: the account the signed-in
	// user belongs to, with the collections (the organisations) it holds.
	GetCurrentOrganization(ctx context.Context) (*Account, error)

	// CreateCollection creates an organisation (POST Collections). It is a
	// billable, irreversible act and is never made against the live test organisation.
	CreateCollection(ctx context.Context, args CreateCollectionArgs) (*Organization, error)
	// UpdateCollection changes the name or the owner of a collection (PATCH Collections/{id}).
	UpdateCollection(ctx context.Context, args UpdateCollectionArgs) (*Organization, error)
	// DeleteCollection deletes a collection (DELETE Collections/{id}).
	DeleteCollection(ctx context.Context, args DeleteCollectionArgs) error

	// UpdateCollectionProperties adds, replaces and removes properties of a
	// collection (PATCH Collections/{id}/Properties; GET answers 405). The
	// properties are read from the "properties" field of the collection.
	UpdateCollectionProperties(ctx context.Context, args UpdateCollectionPropertiesArgs) error
	// UpdateOrganizationProperties does the same for the account (PATCH Organizations/{id}/Properties).
	UpdateOrganizationProperties(ctx context.Context, args UpdateOrganizationPropertiesArgs) error

	// GetCollectionAvatar reads the avatar of a collection (GET Collections/{id}/Avatar
	// answers the PNG image; the id must be the collection's real id, "me" is refused with 400).
	GetCollectionAvatar(ctx context.Context, args GetCollectionAvatarArgs) ([]byte, error)
	// SetCollectionAvatar replaces the avatar with an image (PUT Collections/{id}/Avatar).
	SetCollectionAvatar(ctx context.Context, args SetCollectionAvatarArgs) error
	// DeleteCollectionAvatar removes the avatar (DELETE Collections/{id}/Avatar).
	DeleteCollectionAvatar(ctx context.Context, args DeleteCollectionAvatarArgs) error

	// GetOrganizationLogo reads the logo of the account (GET Organizations/{id}/Logo).
	// The route answered 404 ("controller not found") to every GET read live, with the
	// account id and with "me", so the read path is unconfirmed.
	GetOrganizationLogo(ctx context.Context, args GetOrganizationLogoArgs) ([]byte, error)
	// SetOrganizationLogo replaces the logo with an image (PUT Organizations/{id}/Logo).
	SetOrganizationLogo(ctx context.Context, args SetOrganizationLogoArgs) error
	// DeleteOrganizationLogo removes the logo (DELETE Organizations/{id}/Logo).
	DeleteOrganizationLogo(ctx context.Context, args DeleteOrganizationLogoArgs) error
}

type ClientImpl struct {
	Client azuredevops.Client
	// Vssps is bound to the vssps host of the organisation and VsspsUrl is its base URL.
	Vssps    azuredevops.Client
	VsspsUrl string
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	vssps, vsspsUrl := connection.GetVsspsClient()
	return &ClientImpl{
		Client:   *client,
		Vssps:    *vssps,
		VsspsUrl: vsspsUrl,
	}
}

func (c ClientImpl) GetOrganization(ctx context.Context, organizationName string) (*Organization, error) {
	fullUrl := fmt.Sprintf(baseUrl, organizationName)
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, fullUrl, "", nil, "application/json", "", nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}

	var responseValue Organization
	err = c.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}
