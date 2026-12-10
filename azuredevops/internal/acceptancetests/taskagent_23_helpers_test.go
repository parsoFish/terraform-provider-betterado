//go:build all || data_elastic_pools || data_elastic_nodes || data_environments || data_hub_license || data_resource_usage || resource_secure_file_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// taskagent23CaptureEvidence reads the object straight from the API with fetch and records the
// response once per resource type. Capturing is best effort and never fails the test.
func taskagent23CaptureEvidence(label, urlPath string, fetch func(*client.AggregatedClient) (interface{}, error)) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		response, err := fetch(clients)
		if err != nil || response == nil {
			return nil
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/" + strings.TrimLeft(urlPath, "/")
		_ = testutils.CaptureLiveEvidence(label, url, response)
		return nil
	}
}

// taskagent23ListHasItem checks that a list attribute of a data source holds an item whose idKey
// equals the id of the resource and whose nameKey equals the resource's name; it returns the
// item's index in the list.
func taskagent23ListHasItem(dsNode, list, idKey, nameKey, tfNode, nameAttr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, err := taskagent23FindListItem(s, dsNode, list, idKey, nameKey, tfNode, nameAttr)
		return err
	}
}

func taskagent23FindListItem(s *terraform.State, dsNode, list, idKey, nameKey, tfNode, nameAttr string) (int, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return 0, fmt.Errorf("resource %s not found in state", tfNode)
	}
	ds, ok := s.RootModule().Resources[dsNode]
	if !ok {
		return 0, fmt.Errorf("data source %s not found in state", dsNode)
	}
	count := ds.Primary.Attributes[list+".#"]
	var n int
	if _, err := fmt.Sscanf(count, "%d", &n); err != nil {
		return 0, fmt.Errorf("%s.#=%q is not a number", list, count)
	}
	for i := 0; i < n; i++ {
		if ds.Primary.Attributes[fmt.Sprintf("%s.%d.%s", list, i, idKey)] != res.Primary.ID {
			continue
		}
		if got, want := ds.Primary.Attributes[fmt.Sprintf("%s.%d.%s", list, i, nameKey)], res.Primary.Attributes[nameAttr]; got != want {
			return 0, fmt.Errorf("%s.%d.%s=%q, want %q", list, i, nameKey, got, want)
		}
		return i, nil
	}
	return 0, fmt.Errorf("%s of %s has no item with %s=%s", list, dsNode, idKey, res.Primary.ID)
}

// taskagent23ElasticPoolsMatchApi checks that the data source lists as many elastic pools as the API.
func taskagent23ElasticPoolsMatchApi(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		pools, err := clients.ElasticClient.GetElasticPools(context.Background(), elastic.GetElasticPoolsArgs{})
		if err != nil {
			return fmt.Errorf("listing elastic pools: %v", err)
		}
		want := 0
		if pools != nil {
			want = len(*pools)
		}
		return resource.TestCheckResourceAttr(dsNode, "elastic_pools.#", fmt.Sprintf("%d", want))(s)
	}
}
