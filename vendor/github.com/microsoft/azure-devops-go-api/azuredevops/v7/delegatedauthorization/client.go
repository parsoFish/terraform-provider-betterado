// The client of the DelegatedAuth routes of the organisation's vssps host: OAuth
// application registrations, the authorizations users granted to them, and the
// link that authorizes a registered application for the organisation's host.
//
// What was read live, on the test organisation: Registration (the list) and
// Authorizations/{userId} answer 200 under 7.1; Registration/{id} of an unknown id
// answers 404 (RegistrationNotFoundException); HostAuthorization is served under
// 7.1-preview.1 only and answers 405 to a GET without a hostId; EntraAppInfo
// answers 404 ("No HTTP resource") on the organisation under test at 7.1 and 7.2.
//
// Not confirmed against a live organisation: the writes (a registration's POST,
// PUT and DELETE, and the host authorization's POST and DELETE: the query names
// follow the service's own client), the shape of an Entra app info answer (no
// model exists, so it is untyped), and the successful read of a host
// authorization. A write of a registration governs which applications can get
// into the organisation.
//
// RegistrationSecret is not wrapped: it mints and rotates a client secret.
package delegatedauthorization

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// apiVersion is the version the registration and authorization routes are served under.
	apiVersion = "7.1"
	// hostAuthorizationApiVersion is the version the host authorization route is served under (preview only).
	hostAuthorizationApiVersion = "7.1-preview.1"
	// entraAppInfoApiVersion is the version the Entra app info route is documented under.
	entraAppInfoApiVersion = "7.2-preview.1"

	registrationPath      = "/_apis/DelegatedAuth/Registration"
	authorizationsPath    = "/_apis/DelegatedAuth/Authorizations/"
	hostAuthorizationPath = "/_apis/DelegatedAuth/HostAuthorization"
	entraAppInfoPath      = "/_apis/DelegatedAuth/EntraAppInfo"
)

// EntraAppInfo is what the service answers about the Microsoft Entra application
// used for delegated authorization. The answer has never been seen on a live
// organisation, so it is not typed.
type EntraAppInfo map[string]interface{}

type Client interface {
	// Lists the OAuth application registrations of the organisation.
	GetRegistrations(context.Context) (*[]Registration, error)
	// Reads one registration. An unknown id is a 404 error.
	GetRegistration(context.Context, GetRegistrationArgs) (*Registration, error)
	// Creates a registration and returns it as the service answers.
	CreateRegistration(context.Context, CreateRegistrationArgs) (*Registration, error)
	// Replaces a registration (matched by its registrationId) and returns it as the service answers.
	UpdateRegistration(context.Context, UpdateRegistrationArgs) (*Registration, error)
	// Deletes a registration.
	DeleteRegistration(context.Context, DeleteRegistrationArgs) error
	// Lists the authorizations a user granted.
	GetAuthorizations(context.Context, GetAuthorizationsArgs) (*[]AuthorizationDetails, error)
	// Reads the link that authorizes an application for a host. It answers nil, with no error, when the service answers with no body.
	GetHostAuthorization(context.Context, GetHostAuthorizationArgs) (*HostAuthorization, error)
	// Authorizes a registered application for a host.
	AuthorizeHost(context.Context, AuthorizeHostArgs) (*HostAuthorizationDecision, error)
	// Removes the link that authorizes an application for a host.
	DeleteHostAuthorization(context.Context, DeleteHostAuthorizationArgs) error
	// Reads what the service says about the Entra application used for delegated authorization.
	GetEntraAppInfo(context.Context) (*EntraAppInfo, error)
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

func (client *ClientImpl) GetRegistrations(ctx context.Context) (*[]Registration, error) {
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+registrationPath, apiVersion, nil)
	if err != nil {
		return nil, err
	}
	registrations := []Registration{}
	if len(raw) > 0 {
		if err := client.Client.UnmarshalCollectionJson(raw, &registrations); err != nil {
			return nil, fmt.Errorf("decoding the registrations: %w", err)
		}
	}
	return &registrations, nil
}

// Arguments for the GetRegistration function
type GetRegistrationArgs struct {
	// (required) The registration id.
	RegistrationId *uuid.UUID
}

func (client *ClientImpl) GetRegistration(ctx context.Context, args GetRegistrationArgs) (*Registration, error) {
	if args.RegistrationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.RegistrationId"}
	}
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+registrationPath+"/"+args.RegistrationId.String(), apiVersion, nil)
	if err != nil {
		return nil, err
	}
	return decodeRegistration(raw)
}

// Arguments for the CreateRegistration function
type CreateRegistrationArgs struct {
	// (required) The registration to create.
	Registration *Registration
}

func (client *ClientImpl) CreateRegistration(ctx context.Context, args CreateRegistrationArgs) (*Registration, error) {
	if args.Registration == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Registration"}
	}
	raw, err := client.Client.SendJson(ctx, http.MethodPost, client.BaseUrl+registrationPath, apiVersion, args.Registration)
	if err != nil {
		return nil, err
	}
	return decodeRegistration(raw)
}

// Arguments for the UpdateRegistration function
type UpdateRegistrationArgs struct {
	// (required) The registration to write, with its registrationId set.
	Registration *Registration
}

func (client *ClientImpl) UpdateRegistration(ctx context.Context, args UpdateRegistrationArgs) (*Registration, error) {
	if args.Registration == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Registration"}
	}
	if args.Registration.RegistrationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Registration.RegistrationId"}
	}
	raw, err := client.Client.SendJson(ctx, http.MethodPut, client.BaseUrl+registrationPath, apiVersion, args.Registration)
	if err != nil {
		return nil, err
	}
	return decodeRegistration(raw)
}

// Arguments for the DeleteRegistration function
type DeleteRegistrationArgs struct {
	// (required) The registration id.
	RegistrationId *uuid.UUID
}

func (client *ClientImpl) DeleteRegistration(ctx context.Context, args DeleteRegistrationArgs) error {
	if args.RegistrationId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.RegistrationId"}
	}
	_, err := client.Client.SendJson(ctx, http.MethodDelete, client.BaseUrl+registrationPath+"/"+args.RegistrationId.String(), apiVersion, nil)
	return err
}

// Arguments for the GetAuthorizations function
type GetAuthorizationsArgs struct {
	// (required) The id of the user whose authorizations are listed.
	UserId *uuid.UUID
}

func (client *ClientImpl) GetAuthorizations(ctx context.Context, args GetAuthorizationsArgs) (*[]AuthorizationDetails, error) {
	if args.UserId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.UserId"}
	}
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+authorizationsPath+args.UserId.String(), apiVersion, nil)
	if err != nil {
		return nil, err
	}
	authorizations := []AuthorizationDetails{}
	if len(raw) > 0 {
		if err := client.Client.UnmarshalCollectionJson(raw, &authorizations); err != nil {
			return nil, fmt.Errorf("decoding the authorizations: %w", err)
		}
	}
	return &authorizations, nil
}

// Arguments for the GetHostAuthorization function
type GetHostAuthorizationArgs struct {
	// (required) The id of the host (the organisation's collection id).
	HostId *uuid.UUID
	// (optional) Narrows the answer to one registration.
	RegistrationId *uuid.UUID
}

func (client *ClientImpl) GetHostAuthorization(ctx context.Context, args GetHostAuthorizationArgs) (*HostAuthorization, error) {
	if args.HostId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.HostId"}
	}
	query := url.Values{"hostId": {args.HostId.String()}}
	if args.RegistrationId != nil {
		query.Set("registrationId", args.RegistrationId.String())
	}
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+hostAuthorizationPath+"?"+query.Encode(), hostAuthorizationApiVersion, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var authorization HostAuthorization
	if err := json.Unmarshal(raw, &authorization); err != nil {
		return nil, fmt.Errorf("decoding the host authorization: %w", err)
	}
	return &authorization, nil
}

// Arguments for the AuthorizeHost function
type AuthorizeHostArgs struct {
	// (required) The registered application (its client id).
	RegistrationId *uuid.UUID
	// (required) The id of the host (the organisation's collection id).
	HostId *uuid.UUID
}

func (client *ClientImpl) AuthorizeHost(ctx context.Context, args AuthorizeHostArgs) (*HostAuthorizationDecision, error) {
	if args.RegistrationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.RegistrationId"}
	}
	if args.HostId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.HostId"}
	}
	query := url.Values{"clientId": {args.RegistrationId.String()}, "hostId": {args.HostId.String()}}
	raw, err := client.Client.SendJson(ctx, http.MethodPost, client.BaseUrl+hostAuthorizationPath+"?"+query.Encode(), hostAuthorizationApiVersion, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var decision HostAuthorizationDecision
	if err := json.Unmarshal(raw, &decision); err != nil {
		return nil, fmt.Errorf("decoding the host authorization decision: %w", err)
	}
	return &decision, nil
}

// Arguments for the DeleteHostAuthorization function
type DeleteHostAuthorizationArgs struct {
	// (required) The registered application (its client id).
	RegistrationId *uuid.UUID
	// (required) The id of the host (the organisation's collection id).
	HostId *uuid.UUID
}

func (client *ClientImpl) DeleteHostAuthorization(ctx context.Context, args DeleteHostAuthorizationArgs) error {
	if args.RegistrationId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.RegistrationId"}
	}
	if args.HostId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.HostId"}
	}
	query := url.Values{"clientId": {args.RegistrationId.String()}, "hostId": {args.HostId.String()}}
	_, err := client.Client.SendJson(ctx, http.MethodDelete, client.BaseUrl+hostAuthorizationPath+"?"+query.Encode(), hostAuthorizationApiVersion, nil)
	return err
}

func (client *ClientImpl) GetEntraAppInfo(ctx context.Context) (*EntraAppInfo, error) {
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+entraAppInfoPath, entraAppInfoApiVersion, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var info EntraAppInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, fmt.Errorf("decoding the Entra app info: %w", err)
	}
	return &info, nil
}

func decodeRegistration(raw []byte) (*Registration, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var registration Registration
	if err := json.Unmarshal(raw, &registration); err != nil {
		return nil, fmt.Errorf("decoding the registration: %w", err)
	}
	return &registration, nil
}
