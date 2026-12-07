//go:build all || graph

package graphavatar

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func graphAvatarResponse(contentType, body string) *http.Response {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

func TestReadImage_ReturnsRawBytes(t *testing.T) {
	got, err := readImage(graphAvatarResponse("image/png; api-version=7.1", "\x89PNG-bytes"))
	require.NoError(t, err)
	assert.Equal(t, []byte("\x89PNG-bytes"), got)
}

func TestReadImage_RejectsNonImageContent(t *testing.T) {
	_, err := readImage(graphAvatarResponse("application/json; charset=utf-8", `{"value":"AAAA"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "application/json")

	_, err = readImage(graphAvatarResponse("", "x"))
	require.Error(t, err)
}

func TestReadImage_RejectsNilAndOversize(t *testing.T) {
	_, err := readImage(nil)
	require.Error(t, err)

	_, err = readImage(&http.Response{Header: http.Header{}})
	require.Error(t, err)

	_, err = readImage(graphAvatarResponse("image/png", string(bytes.Repeat([]byte{1}, maxImageBytes+1))))
	require.Error(t, err)
}

func TestGetAvatarImage_RequiresDescriptor(t *testing.T) {
	_, err := (&ClientImpl{}).GetAvatarImage(t.Context(), "", "small")
	require.Error(t, err)
}
