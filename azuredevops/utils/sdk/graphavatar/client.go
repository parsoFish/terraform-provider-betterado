// Package graphavatar is a minimal client for the raw-image form of the Graph
// avatar route (GET _apis/graph/Subjects/{subjectDescriptor}/Avatars?format=png),
// which the vendored graph SDK cannot read: with format=png the service answers
// with image/png bytes, not the JSON document the SDK unmarshals.
package graphavatar

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
)

const (
	locationID = "801eaf9c-0585-4be8-9cdb-b0efa074de91"
	apiVersion = "7.1-preview.1"
	// formatPNG is the only value of the format query parameter that changes the
	// response: any other value yields the JSON form.
	formatPNG = "png"
	// maxImageBytes bounds what is read from the response; the largest
	// rendition (220 x 220) is a few kilobytes.
	maxImageBytes = 4 << 20
)

// Client reads the raw PNG rendition of a subject's avatar.
type Client interface {
	// GetAvatarImage returns the PNG bytes of the subject's avatar. An empty
	// size selects the service default (medium).
	GetAvatarImage(ctx context.Context, subjectDescriptor, size string) ([]byte, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the Graph resource area of the connection.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	c, err := connection.GetClientByResourceAreaId(ctx, graph.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *c}, nil
}

func (c *ClientImpl) GetAvatarImage(ctx context.Context, subjectDescriptor, size string) ([]byte, error) {
	if subjectDescriptor == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "subjectDescriptor"}
	}
	query := url.Values{"format": {formatPNG}}
	if size != "" {
		query.Set("size", size)
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(locationID), apiVersion,
		map[string]string{"subjectDescriptor": subjectDescriptor}, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	return readImage(resp)
}

// readImage returns the body of an image response and closes it. A response of
// any other content type is an error rather than data: the caller asked for an
// image, and a JSON document read as one would be silently wrong.
func readImage(resp *http.Response) ([]byte, error) {
	if resp == nil || resp.Body == nil {
		return nil, fmt.Errorf("avatar response has no body")
	}
	defer resp.Body.Close()
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") {
		return nil, fmt.Errorf("avatar response has content type %q, want an image", contentType)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading avatar image: %w", err)
	}
	if len(body) > maxImageBytes {
		return nil, fmt.Errorf("avatar image is larger than %d bytes", maxImageBytes)
	}
	return body, nil
}
