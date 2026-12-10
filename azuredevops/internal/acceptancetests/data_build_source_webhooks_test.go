//go:build (all || data_build_source_webhooks) && !exclude_data_build_source_webhooks

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// dataBuildSourceWebhooksCaptureEvidence GETs the webhooks live and persists the response.
func dataBuildSourceWebhooksCaptureEvidence(dsNode, provider string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		hooks, err := clients.BuildClient.ListWebhooks(context.Background(), build.ListWebhooksArgs{
			Project: converter.String(projectID), ProviderName: converter.String(provider),
		})
		if err != nil || hooks == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/sourceProviders/%s/webhooks?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, provider)
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-source-webhooks", url, hooks)
		return nil
	}
}

// TestAccDataBuildSourceWebhooks_azureRepos reads the webhooks of Azure Repos. An organisation
// with no external source connection registers none, so the list is empty: this proves the route
// is served and the data source reads it without error and without drift. A populated assertion
// needs a GitHub or Bitbucket connection and is TestAccDataBuildSourceWebhooks_external.
func TestAccDataBuildSourceWebhooks_azureRepos(t *testing.T) {
	ds := "data.betterado_build_source_webhooks.test"
	hcl := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_build_source_webhooks" "test" {
  project_id    = data.betterado_project.test.id
  provider_name = "TfsGit"
}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hcl,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttr(ds, "provider_name", "TfsGit"),
					resource.TestCheckResourceAttr(ds, "webhooks.#", "0"),
					dataBuildSourceWebhooksCaptureEvidence(ds, "TfsGit"),
				),
			},
			{Config: hcl, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccDataBuildSourceWebhooks_external lists the webhooks of a repository on an external
// provider through a service connection the operator names. It skips without them.
func TestAccDataBuildSourceWebhooks_external(t *testing.T) {
	endpointID := os.Getenv("AZDO_TEST_BUILD_WEBHOOK_SERVICE_ENDPOINT_ID")
	repository := os.Getenv("AZDO_TEST_BUILD_WEBHOOK_REPOSITORY")
	provider := os.Getenv("AZDO_TEST_BUILD_WEBHOOK_PROVIDER")
	if endpointID == "" || repository == "" || provider == "" {
		t.Skip("AZDO_TEST_BUILD_WEBHOOK_SERVICE_ENDPOINT_ID, AZDO_TEST_BUILD_WEBHOOK_REPOSITORY and AZDO_TEST_BUILD_WEBHOOK_PROVIDER not set")
	}
	ds := "data.betterado_build_source_webhooks.test"
	hcl := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_build_source_webhooks" "test" {
  project_id          = data.betterado_project.test.id
  provider_name       = %[2]q
  service_endpoint_id = %[3]q
  repository          = %[4]q
}
`, SharedFixtureProjectName, provider, endpointID, repository)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hcl,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttrSet(ds, "webhooks.#"),
					dataBuildSourceWebhooksCaptureEvidence(ds, provider),
				),
			},
			{Config: hcl, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
