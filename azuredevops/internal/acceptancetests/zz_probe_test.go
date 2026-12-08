//go:build all

package acceptancetests

import (
	"context"
	"io"
	"net/http"
	"os"
	"encoding/json"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

func TestAccZZProbeTaskVersions(t *testing.T) {
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	impl := clients.PipelinesChecksClientExtras.(*pipelineschecksextras.ClientImpl)
	req, err := impl.Client.CreateRequestMessage(context.Background(), http.MethodGet, os.Getenv("AZDO_ORG_SERVICE_URL")+"/_apis/distributedtask/tasks", "7.1-preview.1", nil, "", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := impl.Client.SendRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Value []map[string]interface{} }
	raw, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	for _, d := range out.Value {
		if r, _ := d["runsOn"].([]interface{}); len(r) > 0 {
			for _, x := range r {
				if x == "ServerGate" || x == "Server" {
					if d["name"] == "AzurePolicyCheckGate" || d["name"] == "queryWorkItems" {
						t.Logf("PROBE %v %v %v inputs=%v", d["id"], d["name"], d["version"], d["inputs"])
					}
				}
			}
		}
	}
	return
}
