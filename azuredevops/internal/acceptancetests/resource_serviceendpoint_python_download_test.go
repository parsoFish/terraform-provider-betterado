//go:build (all || resource_serviceendpoint_python_download) && !exclude_resource_serviceendpoint_python_download

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpPythonDownloadEvidenceLabel = "acceptance-resource-serviceendpoint-python-download"

// TestAccServiceEndpointPythonDownload_complete covers the betterado_serviceendpoint_python_download
// resource end to end in the shared fixture project: a username and password
// endpoint with a non-default description, idempotency, an update that renames
// it, changes the URL and switches to a personal access token, idempotency,
// then import by project ID and by project name.
func TestAccServiceEndpointPythonDownload_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"
	resourceType := "betterado_serviceendpoint_python_download"
	node := resourceType + ".test"

	first := hclSvcEpPythonDownload(name, "https://pypi.example.com/simple", "first description",
		`username = "first-user"
  password = "not-a-real-password"`)
	updated := hclSvcEpPythonDownload(updatedName, "https://pypi.example.com/other/simple", "second description",
		`personal_access_token = "not-a-real-token"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://pypi.example.com/simple"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					checkSvcEpFeedRepoAPI(node, func(ep *serviceendpoint.ServiceEndpoint) error {
						for _, c := range [][3]string{
							{"type", svcEpFeedRepoType(ep), "externalPythonDownloadFeed"},
							{"scheme", svcEpFeedRepoAuthScheme(ep), "UsernamePassword"},
							{"username", svcEpFeedRepoAuthParam(ep, "username"), "first-user"},
							{"url", *ep.Url, "https://pypi.example.com/simple"},
						} {
							if err := svcEpFeedRepoWant(c[0], c[1], c[2]); err != nil {
								return err
							}
						}
						return nil
					}),
					captureSvcEpEvidence(svcEpPythonDownloadEvidenceLabel, node),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://pypi.example.com/other/simple"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckNoResourceAttr(node, "username"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					checkSvcEpFeedRepoAPI(node, func(ep *serviceendpoint.ServiceEndpoint) error {
						if err := svcEpFeedRepoWant("scheme", svcEpFeedRepoAuthScheme(ep), "Token"); err != nil {
							return err
						}
						return svcEpFeedRepoWant("name", *ep.Name, updatedName)
					}),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"password", "personal_access_token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"password", "personal_access_token"},
			},
		},
	})
}

// TestAccServiceEndpointPythonDownload_credentialRules checks that the
// plan fails, without any API call, for a configuration without credentials
// and for one that mixes the two forms.
func TestAccServiceEndpointPythonDownload_credentialRules(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclSvcEpPythonDownload(name, "https://pypi.example.com/simple", "d", ""),
				ExpectError: regexpSvcEpCredentialRule,
				PlanOnly:    true,
			},
			{
				Config: hclSvcEpPythonDownload(name, "https://pypi.example.com/simple", "d", `username = "u"
  password = "p"
  personal_access_token = "t"`),
				ExpectError: regexpSvcEpCredentialRule,
				PlanOnly:    true,
			},
		},
	})
}
