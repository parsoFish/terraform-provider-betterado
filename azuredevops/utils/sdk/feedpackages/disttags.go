package feedpackages

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
)

// maxDistTagBody bounds how much of a dist-tag reply is read.
const maxDistTagBody = 1 << 20

// distTagTransport sends the npm registry requests. The production transport
// signs them with the connection's credentials and sends them to the npm area
// of the organisation; tests inject a fake.
type distTagTransport interface {
	// areaURL is the root of the npm area (for example https://pkgs.example/org/).
	areaURL(ctx context.Context) (string, error)
	// do sends the request and returns the response body of a 2xx reply, or an
	// azuredevops.WrappedError (a value, as utils.ResponseWasNotFound expects) carrying the status code of any other reply.
	do(ctx context.Context, method, fullURL string, body []byte) ([]byte, error)
}

// GetNpmDistTags implements Client.
func (c *ClientImpl) GetNpmDistTags(ctx context.Context, args DistTagArgs) (map[string]string, error) {
	path, err := registryPath(args, false)
	if err != nil {
		return nil, err
	}
	payload, err := c.sendDistTag(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	tags := map[string]string{}
	if len(bytes.TrimSpace(payload)) == 0 {
		return tags, nil
	}
	if err := json.Unmarshal(payload, &tags); err != nil {
		return nil, fmt.Errorf("decoding the dist-tags of %q: %w", args.PackageName, err)
	}
	return tags, nil
}

// SetNpmDistTag implements Client.
func (c *ClientImpl) SetNpmDistTag(ctx context.Context, args DistTagArgs, version string) error {
	if strings.TrimSpace(version) == "" {
		return errors.New("the version must not be empty")
	}
	path, err := registryPath(args, true)
	if err != nil {
		return err
	}
	// The npm registry protocol sends the version as a bare JSON string.
	body, err := json.Marshal(version)
	if err != nil {
		return fmt.Errorf("encoding the version: %w", err)
	}
	_, err = c.sendDistTag(ctx, http.MethodPut, path, body)
	return err
}

// DeleteNpmDistTag implements Client.
func (c *ClientImpl) DeleteNpmDistTag(ctx context.Context, args DistTagArgs) error {
	path, err := registryPath(args, true)
	if err != nil {
		return err
	}
	_, err = c.sendDistTag(ctx, http.MethodDelete, path, nil)
	return err
}

func (c *ClientImpl) sendDistTag(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	t, err := c.distTagTransport(ctx)
	if err != nil {
		return nil, err
	}
	root, err := t.areaURL(ctx)
	if err != nil {
		return nil, err
	}
	return t.do(ctx, method, strings.TrimRight(root, "/")+"/"+path, body)
}

func (c *ClientImpl) distTagTransport(ctx context.Context) (distTagTransport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.distTags != nil {
		return c.distTags, nil
	}
	cl, err := c.connection.GetClientByResourceAreaId(ctx, npm.ResourceAreaId)
	if err != nil {
		return nil, fmt.Errorf("creating npm registry client: %w", err)
	}
	c.distTags = &sdkDistTagTransport{connection: c.connection, client: cl}
	return c.distTags, nil
}

// sdkDistTagTransport signs requests with the SDK client of the npm area.
type sdkDistTagTransport struct {
	connection *azuredevops.Connection
	client     *azuredevops.Client

	mu   sync.Mutex
	root string
}

func (t *sdkDistTagTransport) areaURL(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.root != "" {
		return t.root, nil
	}
	areas, err := t.connection.GetClientByUrl(t.connection.BaseUrl).GetResourceAreas(ctx)
	if err != nil {
		return "", fmt.Errorf("listing the resource areas: %w", err)
	}
	if areas != nil {
		for _, a := range *areas {
			if a.Id != nil && *a.Id == npm.ResourceAreaId && a.LocationUrl != nil && *a.LocationUrl != "" {
				t.root = *a.LocationUrl
				return t.root, nil
			}
		}
	}
	// On-premises servers report no areas: the organisation URL serves npm too.
	t.root = t.connection.BaseUrl
	return t.root, nil
}

func (t *sdkDistTagTransport) do(ctx context.Context, method, fullURL string, body []byte) ([]byte, error) {
	var reader io.Reader
	mediaType := ""
	if body != nil {
		reader = bytes.NewReader(body)
		mediaType = "application/json"
	}
	req, err := t.client.CreateRequestMessage(ctx, method, fullURL, "", reader, mediaType, "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := t.client.SendRequest(req)
	if err != nil {
		err = asWrappedErrorValue(err)
		var wrapped azuredevops.WrappedError
		if resp != nil && !errors.As(err, &wrapped) {
			// The reply was not an Azure DevOps error document: keep its status.
			status := resp.StatusCode
			message := fmt.Sprintf("%s %s: %v", method, fullURL, err)
			return nil, azuredevops.WrappedError{Message: &message, StatusCode: &status}
		}
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxDistTagBody))
	if err != nil {
		return nil, fmt.Errorf("reading the reply of %s %s: %w", method, fullURL, err)
	}
	return payload, nil
}

// asWrappedErrorValue turns the *WrappedError the SDK returns for an empty-body
// reply into the WrappedError value it returns for every other failure, so
// utils.ResponseWasNotFound (which matches the value only) sees both.
func asWrappedErrorValue(err error) error {
	var p *azuredevops.WrappedError
	if errors.As(err, &p) && p != nil {
		return *p
	}
	return err
}
