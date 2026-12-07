//go:build (all || resource_serviceendpoint_subversion) && !exclude_resource_serviceendpoint_subversion

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpSubversionEvidenceLabel = "acceptance-resource-serviceendpoint-subversion"

// TestAccServiceEndpointSubversion_complete covers the betterado_serviceendpoint_subversion
// resource end to end in the shared fixture project: every optional attribute
// at a non-default value, idempotency, an update of each of them, idempotency,
// then import by project ID and by project name (the password is write-only).
func TestAccServiceEndpointSubversion_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"
	resourceType := "betterado_serviceendpoint_subversion"
	node := resourceType + ".test"

	first := hclSvcEpSubversion(name, "svn://svn.example.com:3690/repositories/first", "first description", true, "First Realm", "first-user")
	updated := hclSvcEpSubversion(updatedName, "https://svn.example.com/second", "second description", false, "Second Realm", "second-user")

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
					resource.TestCheckResourceAttr(node, "url", "svn://svn.example.com:3690/repositories/first"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(node, "realm_name", "First Realm"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					checkSvcEpFeedRepoAPI(node, func(ep *serviceendpoint.ServiceEndpoint) error {
						for _, c := range [][3]string{
							{"type", svcEpFeedRepoType(ep), "subversion"},
							{"scheme", svcEpFeedRepoAuthScheme(ep), "UsernamePassword"},
							{"username", svcEpFeedRepoAuthParam(ep, "username"), "first-user"},
							{"url", *ep.Url, "svn://svn.example.com:3690/repositories/first"},
							{"realm name", svcEpFeedRepoData(ep, "realmName"), "First Realm"},
							{"accept untrusted certs", svcEpFeedRepoData(ep, "acceptUntrustedCerts"), "true"},
						} {
							if err := svcEpFeedRepoWant(c[0], c[1], c[2]); err != nil {
								return err
							}
						}
						return nil
					}),
					captureSvcEpEvidence(svcEpSubversionEvidenceLabel, node),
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
					resource.TestCheckResourceAttr(node, "url", "https://svn.example.com/second"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttr(node, "realm_name", "Second Realm"),
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					checkSvcEpFeedRepoAPI(node, func(ep *serviceendpoint.ServiceEndpoint) error {
						if err := svcEpFeedRepoWant("realm name", svcEpFeedRepoData(ep, "realmName"), "Second Realm"); err != nil {
							return err
						}
						if err := svcEpFeedRepoWant("accept untrusted certs", svcEpFeedRepoData(ep, "acceptUntrustedCerts"), "false"); err != nil {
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
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	})
}

// TestAccServiceEndpointSubversion_defaults checks the values the optional
// attributes take when they are left out: no untrusted certificates, no realm
// and the default description.
func TestAccServiceEndpointSubversion_defaults(t *testing.T) {
	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_subversion"
	node := resourceType + ".test"
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_subversion" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  url                   = "https://svn.example.com/repo"
  username              = "someone"
  password              = "not-a-real-password"
}
`, name, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttr(node, "realm_name", ""),
					resource.TestCheckResourceAttr(node, "description", "Managed by Terraform"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
