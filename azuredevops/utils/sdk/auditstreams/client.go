// Package auditstreams is a small client for the audit stream routes
// (_apis/audit/streams on the auditservice host of the organisation). The
// vendored audit SDK decodes the status as a string and the timestamps as
// RFC 3339 only; the service documents a numeric status and the legacy
// "/Date(ms)/" timestamp form, so this client decodes either and reports the
// status by name. Requests go to an explicit URL, so no resource-area
// discovery is issued.
package auditstreams

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	apiVersion = "7.1-preview.1"
	// streamsPath is the route, relative to the auditservice host.
	streamsPath = "/_apis/audit/streams"
)

// Stream statuses by name, as the service reports them.
const (
	StatusUnknown          = "unknown"
	StatusEnabled          = "enabled"
	StatusDisabledByUser   = "disabledByUser"
	StatusDisabledBySystem = "disabledBySystem"
	StatusDeleted          = "deleted"
	StatusBackfilling      = "backfilling"
)

// statusByNumber maps the numeric form of the status enumeration.
var statusByNumber = map[int]string{
	0: StatusUnknown,
	1: StatusEnabled,
	2: StatusDisabledByUser,
	3: StatusDisabledBySystem,
	4: StatusDeleted,
	5: StatusBackfilling,
}

// Stream is an audit stream as the service holds it. Secret consumer inputs
// come back masked.
type Stream struct {
	ID             int
	ConsumerType   string
	ConsumerInputs map[string]string
	DisplayName    string
	Status         string
	StatusReason   string
	CreatedTime    string
	UpdatedTime    string
}

// StreamWrite is the writable part of a stream.
type StreamWrite struct {
	// ID is set for an update and zero for a create.
	ID             int
	ConsumerType   string
	ConsumerInputs map[string]string
	DisplayName    string
}

// Client creates, reads, updates and deletes audit streams.
type Client interface {
	CreateStream(ctx context.Context, write StreamWrite, daysToBackfill int) (*Stream, error)
	GetStream(ctx context.Context, id int) (*Stream, error)
	UpdateStream(ctx context.Context, write StreamWrite) (*Stream, error)
	UpdateStreamStatus(ctx context.Context, id int, status string) (*Stream, error)
	DeleteStream(ctx context.Context, id int) error
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client  azuredevops.Client
	BaseURL string
}

// NewClient builds a Client on a connection bound to the auditservice host of
// the organisation.
func NewClient(connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl), BaseURL: strings.TrimRight(connection.BaseUrl, "/")}
}

// UnavailableClient answers every call with Err. It stands in where the
// organisation has no auditservice host (Azure DevOps Server).
type UnavailableClient struct{ Err error }

func (u UnavailableClient) fail() error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("audit streams are not available")
}

// CreateStream implements Client.
func (u UnavailableClient) CreateStream(context.Context, StreamWrite, int) (*Stream, error) {
	return nil, u.fail()
}

// GetStream implements Client.
func (u UnavailableClient) GetStream(context.Context, int) (*Stream, error) { return nil, u.fail() }

// UpdateStream implements Client.
func (u UnavailableClient) UpdateStream(context.Context, StreamWrite) (*Stream, error) {
	return nil, u.fail()
}

// UpdateStreamStatus implements Client.
func (u UnavailableClient) UpdateStreamStatus(context.Context, int, string) (*Stream, error) {
	return nil, u.fail()
}

// DeleteStream implements Client.
func (u UnavailableClient) DeleteStream(context.Context, int) error { return u.fail() }

// wireStatus is the status as a name or as its number.
type wireStatus string

func (s *wireStatus) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*s = ""
		return nil
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err == nil {
		if number, convErr := strconv.Atoi(text); convErr == nil {
			text = statusName(number)
		}
		*s = wireStatus(text)
		return nil
	}
	var number int
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return fmt.Errorf("stream status: expected a name or a number, got %s", string(data))
	}
	*s = wireStatus(statusName(number))
	return nil
}

func statusName(number int) string {
	if name, ok := statusByNumber[number]; ok {
		return name
	}
	return StatusUnknown
}

// wireTime is a timestamp as RFC 3339 or as "/Date(milliseconds)/".
type wireTime string

var legacyDate = regexp.MustCompile(`^/Date\((-?\d+)(?:[+-]\d{4})?\)/$`)

func (t *wireTime) UnmarshalJSON(data []byte) error {
	var text *string
	if err := json.Unmarshal(data, &text); err != nil {
		return fmt.Errorf("stream timestamp: expected a string, got %s", string(data))
	}
	if text == nil || *text == "" {
		*t = ""
		return nil
	}
	if m := legacyDate.FindStringSubmatch(*text); m != nil {
		millis, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			return fmt.Errorf("stream timestamp %q: %w", *text, err)
		}
		*t = wireTime(time.UnixMilli(millis).UTC().Format(time.RFC3339))
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, *text)
	if err != nil {
		return fmt.Errorf("stream timestamp %q is neither RFC 3339 nor /Date(ms)/: %w", *text, err)
	}
	*t = wireTime(parsed.UTC().Format(time.RFC3339))
	return nil
}

type wireStream struct {
	ID             *int              `json:"id,omitempty"`
	ConsumerType   string            `json:"consumerType,omitempty"`
	ConsumerInputs map[string]string `json:"consumerInputs,omitempty"`
	DisplayName    string            `json:"displayName,omitempty"`
	Status         wireStatus        `json:"status,omitempty"`
	StatusReason   *string           `json:"statusReason,omitempty"`
	CreatedTime    wireTime          `json:"createdTime,omitempty"`
	UpdatedTime    wireTime          `json:"updatedTime,omitempty"`
}

func (w wireStream) stream() *Stream {
	out := &Stream{
		ConsumerType:   w.ConsumerType,
		ConsumerInputs: w.ConsumerInputs,
		DisplayName:    w.DisplayName,
		Status:         string(w.Status),
		CreatedTime:    string(w.CreatedTime),
		UpdatedTime:    string(w.UpdatedTime),
	}
	if w.ID != nil {
		out.ID = *w.ID
	}
	if w.StatusReason != nil {
		out.StatusReason = *w.StatusReason
	}
	return out
}

func (c *ClientImpl) streamURL(id int, query url.Values) string {
	target := c.BaseURL + streamsPath
	if id != 0 {
		target += "/" + strconv.Itoa(id)
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return target
}

// send issues one request and decodes the stream in the response; nil when the
// body is empty.
func (c *ClientImpl) send(ctx context.Context, method, target string, body any) (*Stream, error) {
	var reader io.Reader
	mediaType := ""
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encoding the audit stream: %w", err)
		}
		reader = bytes.NewReader(payload)
		mediaType = "application/json"
	}
	req, err := c.Client.CreateRequestMessage(ctx, method, target, apiVersion, reader, mediaType, "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the audit stream response: %w", err)
	}
	raw = bytes.TrimPrefix(bytes.TrimSpace(raw), []byte("\xef\xbb\xbf"))
	if len(raw) == 0 {
		return nil, nil
	}
	var wire wireStream
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decoding the audit stream: %w", err)
	}
	return wire.stream(), nil
}

func writeBody(write StreamWrite) wireStream {
	body := wireStream{
		ConsumerType:   write.ConsumerType,
		ConsumerInputs: write.ConsumerInputs,
		DisplayName:    write.DisplayName,
	}
	if write.ID != 0 {
		id := write.ID
		body.ID = &id
	}
	return body
}

// CreateStream creates a stream; daysToBackfill is the number of days of past
// audit data replayed into it (0: new events only). Secret inputs in the
// response are masked.
func (c *ClientImpl) CreateStream(ctx context.Context, write StreamWrite, daysToBackfill int) (*Stream, error) {
	if daysToBackfill < 0 {
		return nil, fmt.Errorf("daysToBackfill must not be negative, got %d", daysToBackfill)
	}
	query := url.Values{"daysToBackfill": {strconv.Itoa(daysToBackfill)}}
	return c.send(ctx, http.MethodPost, c.streamURL(0, query), writeBody(write))
}

// GetStream reads one stream. A missing stream is an azuredevops.WrappedError
// with status 404.
func (c *ClientImpl) GetStream(ctx context.Context, id int) (*Stream, error) {
	if id <= 0 {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "id"}
	}
	return c.send(ctx, http.MethodGet, c.streamURL(id, nil), nil)
}

// UpdateStream replaces the writable fields of the stream write.ID.
func (c *ClientImpl) UpdateStream(ctx context.Context, write StreamWrite) (*Stream, error) {
	if write.ID <= 0 {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "write.ID"}
	}
	return c.send(ctx, http.MethodPut, c.streamURL(0, nil), writeBody(write))
}

// UpdateStreamStatus sets the status of a stream: StatusEnabled or StatusDisabledByUser.
func (c *ClientImpl) UpdateStreamStatus(ctx context.Context, id int, status string) (*Stream, error) {
	if id <= 0 {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "id"}
	}
	if status != StatusEnabled && status != StatusDisabledByUser {
		return nil, fmt.Errorf("a stream status can be set to %q or %q, got %q", StatusEnabled, StatusDisabledByUser, status)
	}
	return c.send(ctx, http.MethodPut, c.streamURL(id, url.Values{"status": {status}}), nil)
}

// DeleteStream deletes a stream.
func (c *ClientImpl) DeleteStream(ctx context.Context, id int) error {
	if id <= 0 {
		return &azuredevops.ArgumentNilError{ArgumentName: "id"}
	}
	_, err := c.send(ctx, http.MethodDelete, c.streamURL(id, nil), nil)
	return err
}
