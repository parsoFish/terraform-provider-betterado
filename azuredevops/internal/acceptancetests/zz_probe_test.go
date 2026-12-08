//go:build all

package acceptancetests

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

func TestAccZZProbeTaskVersions(t *testing.T) {
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	impl := clients.PipelinesChecksClientExtras.(*pipelineschecksextras.ClientImpl)
	loc := uuid.MustParse("60aac929-f0cd-4301-9e52-2d04f9e1e13b")
	q := url.Values{}
	resp, err := impl.Client.Send(context.Background(), http.MethodGet, loc, "7.1-preview.1", map[string]string{"taskId": "f1e4b0e6-017e-4819-8a48-ef19ae96e289"}, q, nil, "", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if len(b) > 1500 {
		b = b[:1500]
	}
	t.Logf("PROBE %s", b)
}
