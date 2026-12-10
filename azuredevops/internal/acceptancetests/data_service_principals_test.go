//go:build (all || data_service_principals) && !exclude_data_service_principals

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const servicePrincipalsListObjectIDEnv = "AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID"

// TestAccServicePrincipalsDataSource_list lists the service principals of the
// organisation and of the shared project, and compares the counts with the
// service. The service answers "only supported for Microsoft Entra backed
// organizations" on any other organisation, so the test needs an Entra-backed
// organisation and the object id of a service principal already added to it
// (the test adds none).
func TestAccServicePrincipalsDataSource_list(t *testing.T) {
	objectID := os.Getenv(servicePrincipalsListObjectIDEnv)
	if objectID == "" {
		t.Skip("Skip test due to " + servicePrincipalsListObjectIDEnv + " not set (needs an Entra-backed organisation)")
	}
	org := "data.betterado_service_principals.org"
	scoped := "data.betterado_service_principals.scoped"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{servicePrincipalsListObjectIDEnv}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclServicePrincipalsList(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(org, "id"),
					resource.TestCheckResourceAttrSet(org, "service_principals.#"),
					resource.TestCheckTypeSetElemNestedAttrs(org, "service_principals.*", map[string]string{
						"origin_id": objectID,
						"origin":    "aad",
					}),
					resource.TestCheckResourceAttrPair(scoped, "scope_descriptor", "data.betterado_descriptor.project", "descriptor"),
					resource.TestCheckResourceAttrSet(scoped, "service_principals.#"),
					checkServicePrincipalsReadBack(org),
				),
			},
			{
				Config:             hclServicePrincipalsList(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclServicePrincipalsList() string {
	return hclGroupSharedProject() + `
data "betterado_descriptor" "project" {
  storage_key = data.betterado_project.shared.id
}

data "betterado_service_principals" "org" {}

data "betterado_service_principals" "scoped" {
  scope_descriptor = data.betterado_descriptor.project.descriptor
}
`
}

// checkServicePrincipalsReadBack lists the organisation's service principals
// through the service and compares the count with the data source.
func checkServicePrincipalsReadBack(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		count := 0
		args := graph.ListServicePrincipalsArgs{}
		for {
			page, err := clients.GraphClient.ListServicePrincipals(context.Background(), args)
			if err != nil || page == nil {
				return fmt.Errorf("listing service principals: %v", err)
			}
			if page.GraphServicePrincipals != nil {
				count += len(*page.GraphServicePrincipals)
			}
			if page.ContinuationToken == nil || len(*page.ContinuationToken) == 0 || (*page.ContinuationToken)[0] == "" {
				break
			}
			args.ContinuationToken = &(*page.ContinuationToken)[0]
		}
		inState, err := strconv.Atoi(res.Primary.Attributes["service_principals.#"])
		if err != nil {
			return fmt.Errorf("service_principals.# of %s: %w", tfNode, err)
		}
		if inState != count {
			return fmt.Errorf("%s holds %d service principals, the service lists %d", tfNode, inState, count)
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/graph/serviceprincipals?api-version=7.1-preview.1"
		_ = testutils.CaptureLiveEvidence("acceptance-data-service-principals", url, count)
		return nil
	}
}
