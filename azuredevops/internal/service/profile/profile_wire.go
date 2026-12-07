package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// profileAPIVersion is the Profiles route version served on Azure DevOps Services.
	profileAPIVersion = "7.1-preview.3"
	// profileDefaultCoreAttributes is the coreAttributes selector sent when the
	// configuration does not set core_attributes_filter.
	profileDefaultCoreAttributes = "Email,Avatar,DisplayName,ContactWithOffers"
	// profileRequestTimeout bounds one profile request.
	profileRequestTimeout = 60 * time.Second
	// profileMaxBodyBytes bounds the response body that is read into memory.
	profileMaxBodyBytes = 8 << 20
	// profileErrorSnippetBytes bounds how much of an unparsable error body is quoted.
	profileErrorSnippetBytes = 200
	// profileNotFoundTypeKey is the typeKey the Profiles service returns (with
	// HTTP 500) for a well-formed id that names no identity.
	profileNotFoundTypeKey = "IdentityNotFoundException"
)

// vspsProfile is the wire-format response from the VSSPS profile REST endpoint.
type vspsProfile struct {
	ID                   string                     `json:"id"`
	DisplayName          string                     `json:"displayName"`
	EmailAddress         string                     `json:"emailAddress"`
	PublicAlias          string                     `json:"publicAlias"`
	CoreRevision         *int64                     `json:"coreRevision"`
	Revision             *int64                     `json:"revision"`
	TimeStamp            *string                    `json:"timeStamp"`
	ProfileState         *string                    `json:"profileState"`
	CoreAttributes       map[string]vspsProfileAttr `json:"coreAttributes"`
	ApplicationContainer *vspsAttrContainer         `json:"applicationContainer"`
}

// vspsDescriptor identifies an attribute by name and container. The service
// sends it as an object, not a string.
type vspsDescriptor struct {
	AttributeName *string `json:"attributeName"`
	ContainerName *string `json:"containerName"`
}

// vspsProfileAttr is one entry of coreAttributes or of an attributes container.
// The value is kept raw because its JSON type differs per attribute (string,
// number, bool or object).
type vspsProfileAttr struct {
	Descriptor *vspsDescriptor `json:"descriptor"`
	Revision   *int64          `json:"revision"`
	TimeStamp  *string         `json:"timeStamp"`
	Value      json.RawMessage `json:"value"`
}

// vspsAttrContainer is the application attribute container of a profile.
type vspsAttrContainer struct {
	ContainerName *string                    `json:"containerName"`
	Revision      *int64                     `json:"revision"`
	Attributes    map[string]vspsProfileAttr `json:"attributes"`
}

// profileAPIError is a non-2xx answer from the Profiles service.
type profileAPIError struct {
	Status  int
	TypeKey string
	Message string
}

func (e *profileAPIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message)
}

// notFound reports whether the service answered that the profile does not
// exist: a plain 404, or the identity-not-found fault it returns with a 500.
func (e *profileAPIError) notFound() bool {
	return e.Status == http.StatusNotFound || e.TypeKey == profileNotFoundTypeKey
}

// isProfileNotFound reports whether err is a profileAPIError for a missing profile.
func isProfileNotFound(err error) bool {
	var apiErr *profileAPIError
	return errors.As(err, &apiErr) && apiErr.notFound()
}

// profileVsspsBaseURL derives the organisation-scoped VSSPS base URL from the
// organisation service URL. Organisation-scoped tokens are only accepted by the
// organisation's own VSSPS host.
func profileVsspsBaseURL(orgURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(orgURL))
	if err != nil {
		return "", fmt.Errorf("parsing organization URL: %w", err)
	}
	host := strings.ToLower(u.Hostname())
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	org := segments[0]

	switch {
	case u.Scheme != "https":
		return "", fmt.Errorf("organization URL %q must use https", orgURL)
	case host == "dev.azure.com" || host == "vssps.dev.azure.com":
		if org == "" {
			return "", fmt.Errorf("organization URL %q does not name an organization", orgURL)
		}
		return "https://vssps.dev.azure.com/" + url.PathEscape(org), nil
	case strings.HasSuffix(host, ".vssps.visualstudio.com"):
		return "https://" + host, nil
	case strings.HasSuffix(host, ".visualstudio.com"):
		return "https://" + strings.TrimSuffix(host, ".visualstudio.com") + ".vssps.visualstudio.com", nil
	}
	return "", fmt.Errorf("organization URL %q is not an Azure DevOps Services URL (dev.azure.com or <org>.visualstudio.com); the Profile API is only served there", orgURL)
}

// profileRequestOptions are the query parameters of a profile read.
type profileRequestOptions struct {
	Details        bool
	CoreAttributes string
	// ForceRefresh, Partition and WithAttributes are sent only when set.
	ForceRefresh   *bool
	Partition      string
	WithAttributes *bool
}

// profileRequestURL builds the profile URL for id under the VSSPS base URL.
func profileRequestURL(baseURL, id string, opts profileRequestOptions) string {
	q := url.Values{}
	q.Set("api-version", profileAPIVersion)
	q.Set("details", strconv.FormatBool(opts.Details))
	if opts.CoreAttributes != "" {
		q.Set("coreAttributes", opts.CoreAttributes)
	}
	if opts.ForceRefresh != nil {
		q.Set("forceRefresh", strconv.FormatBool(*opts.ForceRefresh))
	}
	if opts.Partition != "" {
		q.Set("partition", opts.Partition)
	}
	if opts.WithAttributes != nil {
		q.Set("withAttributes", strconv.FormatBool(*opts.WithAttributes))
	}
	return strings.TrimRight(baseURL, "/") + "/_apis/profile/profiles/" + url.PathEscape(id) + "?" + q.Encode()
}

// newProfileHTTPClient returns the HTTP client used for profile requests.
func newProfileHTTPClient() *http.Client {
	return &http.Client{Timeout: profileRequestTimeout}
}

// profileDo sends one request to the VSSPS profile endpoint and returns the
// response body of a 2xx answer; any other status is a profileAPIError. It
// authenticates with the supplied Authorization header value, bypassing the
// SDK's location-service discovery (an OPTIONS /_apis probe that answers 401
// for organisation-scoped tokens on VSSPS hosts).
func profileDo(ctx context.Context, httpClient *http.Client, method, endpointURL, authHeader string, payload []byte) ([]byte, error) {
	var reqBody io.Reader
	if payload != nil {
		reqBody = bytes.NewReader(payload)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, endpointURL, reqBody)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Authorization", authHeader)
	httpReq.Header.Set("Accept", "application/json")
	if payload != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	httpResp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer httpResp.Body.Close() //nolint:errcheck

	body, err := io.ReadAll(io.LimitReader(httpResp.Body, profileMaxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("reading response body: %w", err)
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return nil, newProfileAPIError(httpResp.StatusCode, body)
	}
	return body, nil
}

// fetchProfile reads the profile at endpointURL.
func fetchProfile(ctx context.Context, httpClient *http.Client, endpointURL, authHeader string) (*vspsProfile, error) {
	body, err := profileDo(ctx, httpClient, http.MethodGet, endpointURL, authHeader, nil)
	if err != nil {
		return nil, err
	}
	var p vspsProfile
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return &p, nil
}

// newProfileAPIError builds a profileAPIError from an error response body,
// reading the service's typeKey and message when the body is its error JSON.
func newProfileAPIError(status int, body []byte) *profileAPIError {
	apiErr := &profileAPIError{Status: status}
	var fault struct {
		Message string `json:"message"`
		TypeKey string `json:"typeKey"`
	}
	if err := json.Unmarshal(body, &fault); err == nil && (fault.Message != "" || fault.TypeKey != "") {
		apiErr.TypeKey = fault.TypeKey
		apiErr.Message = fault.Message
		return apiErr
	}
	snippet := string(bytes.TrimSpace(body))
	if len(snippet) > profileErrorSnippetBytes {
		snippet = snippet[:profileErrorSnippetBytes]
	}
	apiErr.Message = snippet
	return apiErr
}

// profileResolveBaseURL returns override when set (unit tests), otherwise the
// VSSPS base URL of the organisation.
func profileResolveBaseURL(override, orgURL string) (string, error) {
	if override != "" {
		return override, nil
	}
	return profileVsspsBaseURL(orgURL)
}
