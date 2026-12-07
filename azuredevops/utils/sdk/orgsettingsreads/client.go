// Package orgsettingsreads is a small read-only client for five organisation
// level routes the vendored SDK has no method for: the audit stream list
// (auditservice host), the OAuth application registration list and the Entra
// app info (vssps host), and the organisation and tenant policy information
// (organisation and vssps host). Requests go to an explicit URL, so no
// resource-area discovery is issued. Nothing here writes.
//
// What was read live, on the test organisation (MSA-owned): the audit stream
// list and the registration list answer 200 with an empty list; the
// organisation policy information answers 200 {name, description,
// moreInfoLink} (for a name it does not know, only {name}); the tenant policy
// information answers 400 TenantPolicyBadRequestException for every name (the
// organisation has no Entra tenant); the Entra app info answers 404.
package orgsettingsreads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	auditStreamsPath         = "/_apis/audit/streams"
	oauthRegistrationsPath   = "/_apis/DelegatedAuth/Registration"
	entraAppInfoPath         = "/_apis/DelegatedAuth/EntraAppInfo"
	organizationPolicyPath   = "/_apis/OrganizationPolicy/PolicyInformation/"
	tenantPolicyPath         = "/_apis/TenantPolicy/PolicyInformation/"
	auditStreamsVersion      = "7.1-preview.1"
	oauthRegistrationsVer    = "7.1"
	entraAppInfoVersion      = "7.2-preview.1"
	policyInformationVersion = "7.1-preview.1"
)

// AuditStream is an audit stream as the list reports it. The consumer inputs
// are never part of it: they hold the credentials of the sink.
type AuditStream struct {
	ID           int
	ConsumerType string
	DisplayName  string
	Status       string
	StatusReason string
	CreatedTime  string
	UpdatedTime  string
}

// OAuthAppRegistration is an OAuth application registration as the list
// reports it. The client secret is never part of it.
type OAuthAppRegistration struct {
	RegistrationID                       string
	RegistrationName                     string
	RegistrationDescription              string
	RegistrationLocation                 string
	RegistrationLogoSecureLocation       string
	RegistrationPrivacyStatementLocation string
	RegistrationTermsOfServiceLocation   string
	OrganizationName                     string
	OrganizationLocation                 string
	RedirectURIs                         []string
	Scopes                               string
	ResponseTypes                        string
	ClientType                           string
	PublicKey                            string
	Issuer                               string
	SetupURI                             string
	TenantIDs                            []string
	IdentityID                           string
	IsValid                              bool
	IsWellKnown                          bool
	AccessHash                           string
	ValidFrom                            string
	SecretValidTo                        string
	SecretVersionID                      string
}

// EntraAppInfo is what the service says about the Entra application used for
// delegated authorization. The answer has never been seen on a live
// organisation, so it is kept as the raw JSON plus its scalar top-level
// members as text.
type EntraAppInfo struct {
	JSON       string
	Properties map[string]string
}

// PolicyInformation is the description the service holds for a policy name.
type PolicyInformation struct {
	Name         string
	Description  string
	MoreInfoLink string
}

// Client reads the organisation level information.
type Client interface {
	ListAuditStreams(ctx context.Context) ([]AuditStream, error)
	ListOAuthAppRegistrations(ctx context.Context) ([]OAuthAppRegistration, error)
	GetEntraAppInfo(ctx context.Context) (*EntraAppInfo, error)
	GetOrganizationPolicyInformation(ctx context.Context, policyName string) (*PolicyInformation, error)
	GetTenantPolicyInformation(ctx context.Context, policyName string) (*PolicyInformation, error)
}

// target is one host the client talks to.
type target struct {
	client  azuredevops.Client
	baseURL string
}

func newTarget(connection *azuredevops.Connection) target {
	return target{client: *connection.GetClientByUrl(connection.BaseUrl), baseURL: strings.TrimRight(connection.BaseUrl, "/")}
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	audit        target
	vssps        target
	organization target
}

// NewClient builds a Client on connections bound to the auditservice host, the
// vssps host and the organisation itself.
func NewClient(audit, vssps, organization *azuredevops.Connection) Client {
	return &ClientImpl{audit: newTarget(audit), vssps: newTarget(vssps), organization: newTarget(organization)}
}

// UnavailableClient answers every call with Err. It stands in where the
// organisation has no service hosts (Azure DevOps Server).
type UnavailableClient struct{ Err error }

func (u UnavailableClient) fail() error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("organization settings reads are not available")
}

// ListAuditStreams implements Client.
func (u UnavailableClient) ListAuditStreams(context.Context) ([]AuditStream, error) {
	return nil, u.fail()
}

// ListOAuthAppRegistrations implements Client.
func (u UnavailableClient) ListOAuthAppRegistrations(context.Context) ([]OAuthAppRegistration, error) {
	return nil, u.fail()
}

// GetEntraAppInfo implements Client.
func (u UnavailableClient) GetEntraAppInfo(context.Context) (*EntraAppInfo, error) {
	return nil, u.fail()
}

// GetOrganizationPolicyInformation implements Client.
func (u UnavailableClient) GetOrganizationPolicyInformation(context.Context, string) (*PolicyInformation, error) {
	return nil, u.fail()
}

// GetTenantPolicyInformation implements Client.
func (u UnavailableClient) GetTenantPolicyInformation(context.Context, string) (*PolicyInformation, error) {
	return nil, u.fail()
}

// get issues one GET and returns the body without a byte order mark.
func (t target) get(ctx context.Context, path, apiVersion string) ([]byte, error) {
	req, err := t.client.CreateRequestMessage(ctx, http.MethodGet, t.baseURL+path, apiVersion, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := t.client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the response of %s: %w", path, err)
	}
	return bytes.TrimPrefix(bytes.TrimSpace(raw), []byte("\xef\xbb\xbf")), nil
}

// collection decodes {"count":n,"value":[...]} (or a bare array) into items.
func collection(raw []byte, what string) ([]json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("decoding the %s: %w", what, err)
		}
		return items, nil
	}
	var wrapper struct {
		Value []json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, fmt.Errorf("decoding the %s: %w", what, err)
	}
	return wrapper.Value, nil
}

// scalar is a JSON string, number or bool kept as its text; null and absent
// are "".
type scalar string

func (s *scalar) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*s = ""
		return nil
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err == nil {
		*s = scalar(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err == nil {
		*s = scalar(number.String())
		return nil
	}
	var flag bool
	if err := json.Unmarshal(trimmed, &flag); err == nil {
		*s = scalar(strconv.FormatBool(flag))
		return nil
	}
	return fmt.Errorf("expected a string, a number or a bool, got %s", string(data))
}

// ListAuditStreams implements Client.
func (c *ClientImpl) ListAuditStreams(ctx context.Context) ([]AuditStream, error) {
	raw, err := c.audit.get(ctx, auditStreamsPath, auditStreamsVersion)
	if err != nil {
		return nil, err
	}
	items, err := collection(raw, "audit streams")
	if err != nil {
		return nil, err
	}
	streams := make([]AuditStream, 0, len(items))
	for _, item := range items {
		var wire struct {
			ID           *int   `json:"id"`
			ConsumerType scalar `json:"consumerType"`
			DisplayName  scalar `json:"displayName"`
			Status       scalar `json:"status"`
			StatusReason scalar `json:"statusReason"`
			CreatedTime  scalar `json:"createdTime"`
			UpdatedTime  scalar `json:"updatedTime"`
		}
		if err := json.Unmarshal(item, &wire); err != nil {
			return nil, fmt.Errorf("decoding an audit stream: %w", err)
		}
		stream := AuditStream{
			ConsumerType: string(wire.ConsumerType),
			DisplayName:  string(wire.DisplayName),
			Status:       auditStreamStatusName(string(wire.Status)),
			StatusReason: string(wire.StatusReason),
			CreatedTime:  string(wire.CreatedTime),
			UpdatedTime:  string(wire.UpdatedTime),
		}
		if wire.ID != nil {
			stream.ID = *wire.ID
		}
		streams = append(streams, stream)
	}
	return streams, nil
}

// auditStreamStatusNames maps the numeric form of the status enumeration.
var auditStreamStatusNames = map[string]string{
	"0": "unknown", "1": "enabled", "2": "disabledByUser", "3": "disabledBySystem", "4": "deleted", "5": "backfilling",
}

func auditStreamStatusName(status string) string {
	if name, ok := auditStreamStatusNames[status]; ok {
		return name
	}
	return status
}

type wireRegistration struct {
	AccessHash                           scalar   `json:"accessHash"`
	ClientType                           scalar   `json:"clientType"`
	IdentityID                           scalar   `json:"identityId"`
	Issuer                               scalar   `json:"issuer"`
	IsValid                              scalar   `json:"isValid"`
	IsWellKnown                          scalar   `json:"isWellKnown"`
	OrganizationLocation                 scalar   `json:"organizationLocation"`
	OrganizationName                     scalar   `json:"organizationName"`
	PublicKey                            scalar   `json:"publicKey"`
	RedirectURIs                         []scalar `json:"redirectUris"`
	RegistrationDescription              scalar   `json:"registrationDescription"`
	RegistrationID                       scalar   `json:"registrationId"`
	RegistrationLocation                 scalar   `json:"registrationLocation"`
	RegistrationLogoSecureLocation       scalar   `json:"registrationLogoSecureLocation"`
	RegistrationName                     scalar   `json:"registrationName"`
	RegistrationPrivacyStatementLocation scalar   `json:"registrationPrivacyStatementLocation"`
	RegistrationTermsOfServiceLocation   scalar   `json:"registrationTermsOfServiceLocation"`
	ResponseTypes                        scalar   `json:"responseTypes"`
	Scopes                               scalar   `json:"scopes"`
	SecretValidTo                        scalar   `json:"secretValidTo"`
	SecretVersionID                      scalar   `json:"secretVersionId"`
	SetupURI                             scalar   `json:"setupUri"`
	TenantIDs                            []scalar `json:"tenantIds"`
	ValidFrom                            scalar   `json:"validFrom"`
}

func scalarsToStrings(in []scalar) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, string(s))
	}
	sort.Strings(out)
	return out
}

func (w wireRegistration) registration() OAuthAppRegistration {
	return OAuthAppRegistration{
		RegistrationID:                       string(w.RegistrationID),
		RegistrationName:                     string(w.RegistrationName),
		RegistrationDescription:              string(w.RegistrationDescription),
		RegistrationLocation:                 string(w.RegistrationLocation),
		RegistrationLogoSecureLocation:       string(w.RegistrationLogoSecureLocation),
		RegistrationPrivacyStatementLocation: string(w.RegistrationPrivacyStatementLocation),
		RegistrationTermsOfServiceLocation:   string(w.RegistrationTermsOfServiceLocation),
		OrganizationName:                     string(w.OrganizationName),
		OrganizationLocation:                 string(w.OrganizationLocation),
		RedirectURIs:                         scalarsToStrings(w.RedirectURIs),
		Scopes:                               string(w.Scopes),
		ResponseTypes:                        string(w.ResponseTypes),
		ClientType:                           string(w.ClientType),
		PublicKey:                            string(w.PublicKey),
		Issuer:                               string(w.Issuer),
		SetupURI:                             string(w.SetupURI),
		TenantIDs:                            scalarsToStrings(w.TenantIDs),
		IdentityID:                           string(w.IdentityID),
		IsValid:                              w.IsValid == "true",
		IsWellKnown:                          w.IsWellKnown == "true",
		AccessHash:                           string(w.AccessHash),
		ValidFrom:                            string(w.ValidFrom),
		SecretValidTo:                        string(w.SecretValidTo),
		SecretVersionID:                      string(w.SecretVersionID),
	}
}

// ListOAuthAppRegistrations implements Client.
func (c *ClientImpl) ListOAuthAppRegistrations(ctx context.Context) ([]OAuthAppRegistration, error) {
	raw, err := c.vssps.get(ctx, oauthRegistrationsPath, oauthRegistrationsVer)
	if err != nil {
		return nil, err
	}
	items, err := collection(raw, "OAuth application registrations")
	if err != nil {
		return nil, err
	}
	registrations := make([]OAuthAppRegistration, 0, len(items))
	for _, item := range items {
		var wire wireRegistration
		if err := json.Unmarshal(item, &wire); err != nil {
			return nil, fmt.Errorf("decoding an OAuth application registration: %w", err)
		}
		registrations = append(registrations, wire.registration())
	}
	return registrations, nil
}

// GetEntraAppInfo implements Client. An answer with no body is nil, no error.
func (c *ClientImpl) GetEntraAppInfo(ctx context.Context) (*EntraAppInfo, error) {
	raw, err := c.vssps.get(ctx, entraAppInfoPath, entraAppInfoVersion)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return nil, fmt.Errorf("decoding the Entra app info: %w", err)
	}
	properties := map[string]string{}
	for name, value := range members {
		var text scalar
		if err := json.Unmarshal(value, &text); err == nil {
			properties[name] = string(text)
		}
	}
	return &EntraAppInfo{JSON: string(raw), Properties: properties}, nil
}

// GetOrganizationPolicyInformation implements Client. The service answers a
// name it does not know with a description-less {name}.
func (c *ClientImpl) GetOrganizationPolicyInformation(ctx context.Context, policyName string) (*PolicyInformation, error) {
	return c.organization.policyInformation(ctx, organizationPolicyPath, policyName)
}

// GetTenantPolicyInformation implements Client. The service answers a name it
// does not know (and every name of an organisation without an Entra tenant)
// with a 400.
func (c *ClientImpl) GetTenantPolicyInformation(ctx context.Context, policyName string) (*PolicyInformation, error) {
	return c.vssps.policyInformation(ctx, tenantPolicyPath, policyName)
}

func (t target) policyInformation(ctx context.Context, path, policyName string) (*PolicyInformation, error) {
	if strings.TrimSpace(policyName) == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "policyName"}
	}
	raw, err := t.get(ctx, path+url.PathEscape(policyName), policyInformationVersion)
	if err != nil {
		return nil, err
	}
	var wire struct {
		Name         scalar `json:"name"`
		Description  scalar `json:"description"`
		MoreInfoLink scalar `json:"moreInfoLink"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return nil, fmt.Errorf("decoding the policy information of %q: %w", policyName, err)
		}
	}
	info := &PolicyInformation{Name: string(wire.Name), Description: string(wire.Description), MoreInfoLink: string(wire.MoreInfoLink)}
	if info.Name == "" {
		info.Name = policyName
	}
	return info, nil
}

// HasStatus reports whether err is a service error with the HTTP status code.
func HasStatus(err error, code int) bool {
	var byPointer *azuredevops.WrappedError
	if errors.As(err, &byPointer) && byPointer != nil && byPointer.StatusCode != nil {
		return *byPointer.StatusCode == code
	}
	var byValue azuredevops.WrappedError
	if errors.As(err, &byValue) && byValue.StatusCode != nil {
		return *byValue.StatusCode == code
	}
	return false
}
