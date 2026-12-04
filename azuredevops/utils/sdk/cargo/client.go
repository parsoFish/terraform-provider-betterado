// Package cargo is a small client for the Cargo parts of the Azure Artifacts
// service that the vendored SDK does not cover: the per-package upstreaming
// behaviour (a packaging REST route) and the yank state of a published version
// (the Cargo registry web API plus the sparse index that serves it back).
package cargo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// ResourceAreaID is the resource area the Cargo routes are served from.
var ResourceAreaID = uuid.MustParse("71f96160-8701-4914-aed9-c44b89f20ccd")

// apiVersion is the preview version of the packaging routes.
const apiVersion = "7.1-preview.1"

// PackageRef names a crate in a feed.
type PackageRef struct {
	// Project is the project id or name; empty for an organisation-scoped feed.
	Project string
	// FeedID is the id or name of the feed.
	FeedID string
	// Name is the crate name.
	Name string
}

// VersionRef names one version of a crate.
type VersionRef struct {
	PackageRef
	Version string
}

// Client talks to the Cargo routes of a feed.
type Client interface {
	// GetUpstreamingBehavior returns versionsFromExternalUpstreams of the crate.
	GetUpstreamingBehavior(ctx context.Context, pkg PackageRef) (string, error)
	// SetUpstreamingBehavior sets versionsFromExternalUpstreams of the crate.
	SetUpstreamingBehavior(ctx context.Context, pkg PackageRef, behavior string) error
	// Yank marks a published version as yanked; Unyank reverses it.
	Yank(ctx context.Context, v VersionRef) error
	Unyank(ctx context.Context, v VersionRef) error
	// IsYanked reads the yank flag of a version from the sparse index. found is
	// false when the index does not list the version.
	IsYanked(ctx context.Context, v VersionRef) (yanked, found bool, err error)
}

// ClientImpl implements Client over an azuredevops.Connection. The address of
// the Cargo host is discovered once, on first use.
type ClientImpl struct {
	connection *azuredevops.Connection

	mu      sync.Mutex
	baseURL string
	client  *azuredevops.Client
}

// NewClient returns a Client for the organisation of the connection.
func NewClient(connection *azuredevops.Connection) *ClientImpl {
	return &ClientImpl{connection: connection}
}

// NewClientForURL returns a Client that talks to baseURL instead of discovering
// the Cargo host. It exists for tests that serve the routes locally.
func NewClientForURL(connection *azuredevops.Connection, baseURL string) *ClientImpl {
	base := strings.TrimRight(baseURL, "/")
	return &ClientImpl{connection: connection, baseURL: base, client: connection.GetClientByUrl(base)}
}

// BaseURL returns the address of the Cargo host of the organisation.
func (c *ClientImpl) BaseURL(ctx context.Context) (string, error) {
	_, base, err := c.endpoint(ctx)
	return base, err
}

// RegistryURL returns the address of a Cargo registry route of the crate's
// feed, for example "api/v1/crates/new".
func (c *ClientImpl) RegistryURL(ctx context.Context, pkg PackageRef, tail string) (string, error) {
	if strings.TrimSpace(pkg.FeedID) == "" {
		return "", errors.New("cargo: the feed must not be empty")
	}
	base, err := c.BaseURL(ctx)
	if err != nil {
		return "", err
	}
	return registryURL(base, pkg, tail), nil
}

func (c *ClientImpl) endpoint(ctx context.Context) (*azuredevops.Client, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		return c.client, c.baseURL, nil
	}
	areaClient, err := c.connection.GetClientByResourceAreaId(ctx, ResourceAreaID)
	if err != nil {
		return nil, "", fmt.Errorf("locating the Cargo service: %w", err)
	}
	areas, err := c.connection.GetClientByUrl(c.connection.BaseUrl).GetResourceAreas(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("listing resource areas: %w", err)
	}
	if areas != nil {
		for _, a := range *areas {
			if a.Id != nil && *a.Id == ResourceAreaID && a.LocationUrl != nil {
				c.baseURL = strings.TrimRight(*a.LocationUrl, "/")
				c.client = areaClient
				return c.client, c.baseURL, nil
			}
		}
	}
	return nil, "", errors.New("the organisation does not serve the Cargo resource area")
}

func (r PackageRef) validate() error {
	if strings.TrimSpace(r.FeedID) == "" {
		return errors.New("cargo: the feed must not be empty")
	}
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("cargo: the package name must not be empty")
	}
	return nil
}

func (r VersionRef) validate() error {
	if err := r.PackageRef.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.Version) == "" {
		return errors.New("cargo: the version must not be empty")
	}
	return nil
}

func projectPrefix(project string) string {
	if project == "" {
		return ""
	}
	return "/" + url.PathEscape(project)
}

// packagingURL is the packaging REST route of a crate under base.
func packagingURL(base string, pkg PackageRef, tail string) string {
	return fmt.Sprintf("%s%s/_apis/packaging/feeds/%s/cargo/packages/%s/%s",
		base, projectPrefix(pkg.Project), url.PathEscape(pkg.FeedID), url.PathEscape(pkg.Name), tail)
}

// registryURL is the Cargo registry route of a feed under base.
func registryURL(base string, pkg PackageRef, tail string) string {
	return fmt.Sprintf("%s%s/_packaging/%s/cargo/%s", base, projectPrefix(pkg.Project), url.PathEscape(pkg.FeedID), tail)
}

// indexPath is the sparse-index path of a crate.
func indexPath(name string) string {
	n := strings.ToLower(name)
	switch len(n) {
	case 0:
		return ""
	case 1:
		return "1/" + n
	case 2:
		return "2/" + n
	case 3:
		return "3/" + n[:1] + "/" + n
	default:
		return n[:2] + "/" + n[2:4] + "/" + n
	}
}

// StatusCode returns the HTTP status an error from this package carries, or 0.
func StatusCode(err error) int {
	var value azuredevops.WrappedError
	if errors.As(err, &value) && value.StatusCode != nil {
		return *value.StatusCode
	}
	var ptr *azuredevops.WrappedError
	if errors.As(err, &ptr) && ptr != nil && ptr.StatusCode != nil {
		return *ptr.StatusCode
	}
	return 0
}

// IsNotFound reports whether err is a 404 from the service.
func IsNotFound(err error) bool { return StatusCode(err) == http.StatusNotFound }

// do sends one request and returns the body of a 2xx reply.
func (c *ClientImpl) do(ctx context.Context, method, target, accept string, body []byte) ([]byte, error) {
	cl, _, err := c.endpoint(ctx)
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	mediaType := ""
	if body != nil {
		reader = bytes.NewReader(body)
		mediaType = "application/json"
	}
	req, err := cl.CreateRequestMessage(ctx, method, target, apiVersionFor(accept), reader, mediaType, accept, nil)
	if err != nil {
		return nil, err
	}
	resp, err := cl.SendRequest(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// apiVersionFor sends the preview api-version only with the REST (JSON) routes:
// the registry and index routes are not versioned.
func apiVersionFor(accept string) string {
	if accept == "application/json" {
		return apiVersion
	}
	return ""
}

type upstreamingBody struct {
	VersionsFromExternalUpstreams string `json:"versionsFromExternalUpstreams"`
}

func (c *ClientImpl) GetUpstreamingBehavior(ctx context.Context, pkg PackageRef) (string, error) {
	if err := pkg.validate(); err != nil {
		return "", err
	}
	_, base, err := c.endpoint(ctx)
	if err != nil {
		return "", err
	}
	raw, err := c.do(ctx, http.MethodGet, packagingURL(base, pkg, "upstreaming"), "application/json", nil)
	if err != nil {
		return "", err
	}
	var out upstreamingBody
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &out); err != nil {
		return "", fmt.Errorf("decoding the upstreaming behaviour of crate %s: %w", pkg.Name, err)
	}
	return out.VersionsFromExternalUpstreams, nil
}

func (c *ClientImpl) SetUpstreamingBehavior(ctx context.Context, pkg PackageRef, behavior string) error {
	if err := pkg.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(behavior) == "" {
		return errors.New("cargo: the upstreaming behaviour must not be empty")
	}
	_, base, err := c.endpoint(ctx)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(upstreamingBody{VersionsFromExternalUpstreams: behavior})
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodPatch, packagingURL(base, pkg, "upstreaming"), "application/json", payload)
	return err
}

func (c *ClientImpl) Yank(ctx context.Context, v VersionRef) error {
	return c.setYank(ctx, v, http.MethodDelete, "yank")
}

func (c *ClientImpl) Unyank(ctx context.Context, v VersionRef) error {
	return c.setYank(ctx, v, http.MethodPut, "unyank")
}

func (c *ClientImpl) setYank(ctx context.Context, v VersionRef, method, verb string) error {
	if err := v.validate(); err != nil {
		return err
	}
	_, base, err := c.endpoint(ctx)
	if err != nil {
		return err
	}
	tail := fmt.Sprintf("api/v1/crates/%s/%s/%s", url.PathEscape(v.Name), url.PathEscape(v.Version), verb)
	_, err = c.do(ctx, method, registryURL(base, v.PackageRef, tail), "application/json", nil)
	return err
}

// indexEntry is the part of a sparse-index line this package reads.
type indexEntry struct {
	Name   string `json:"name"`
	Vers   string `json:"vers"`
	Yanked bool   `json:"yanked"`
}

func (c *ClientImpl) IsYanked(ctx context.Context, v VersionRef) (bool, bool, error) {
	if err := v.validate(); err != nil {
		return false, false, err
	}
	_, base, err := c.endpoint(ctx)
	if err != nil {
		return false, false, err
	}
	raw, err := c.do(ctx, http.MethodGet, registryURL(base, v.PackageRef, "index/"+indexPath(v.Name)), "*/*", nil)
	if err != nil {
		if IsNotFound(err) {
			return false, false, nil
		}
		return false, false, err
	}
	return parseIndex(raw, v.Version)
}

// parseIndex reads the newline-delimited JSON of a sparse-index file.
func parseIndex(raw []byte, version string) (yanked, found bool, err error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e indexEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return false, false, fmt.Errorf("decoding a sparse-index line: %w", err)
		}
		if e.Vers == version {
			return e.Yanked, true, nil
		}
	}
	if err := sc.Err(); err != nil {
		return false, false, fmt.Errorf("reading the sparse index: %w", err)
	}
	return false, false, nil
}
