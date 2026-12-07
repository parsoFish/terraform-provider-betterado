package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointOpenshift_authorizationBasic_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.username", "username"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.password", "password"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_basic.#", "auth_basic.0.%", "auth_basic.0.username", "auth_basic.0.password"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_authorizationBasic_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationBasicComplete(serviceEndpointName, "https://ado.test", "/opt/tmp/file", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.username", "username2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.password", "password2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_basic.#", "auth_basic.0.%", "auth_basic.0.username", "auth_basic.0.password"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_authorizationBasic_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_basic.#", "auth_basic.0.%", "auth_basic.0.username", "auth_basic.0.password"},
			},
			{
				Config: hclServiceConnectionOpenshiftAuthorizationBasicComplete(serviceEndpointName, "https://ado.test", "/opt/tmp/file", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.username", "username2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.password", "password2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "certificate_authority_file", "/opt/tmp/file"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "accept_untrusted_certs", "true"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_basic.#", "auth_basic.0.%", "auth_basic.0.username", "auth_basic.0.password"},
			},
			{
				Config: hclServiceConnectionOpenshiftAuthorizationBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.username", "username"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_basic.0.password", "password"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_basic.#", "auth_basic.0.%", "auth_basic.0.username", "auth_basic.0.password"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_authorizationToken_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationTokenBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_token.0.token", "token"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_token.#", "auth_token.0.%", "auth_token.0.token"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_authorizationToken_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationTokenComplete(serviceEndpointName, "https://ado.test", "/opt/tmp/file", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_token.0.token", "token2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "certificate_authority_file", "/opt/tmp/file"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "accept_untrusted_certs", "true"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_token.#", "auth_token.0.%", "auth_token.0.token"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_authorizationToken_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationTokenBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_token.0.token", "token"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_token.#", "auth_token.0.%", "auth_token.0.token"},
			},
			{
				Config: hclServiceConnectionOpenshiftAuthorizationTokenComplete(serviceEndpointName, "https://ado.test", "/opt/tmp/file", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_token.0.token", "token2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "certificate_authority_file", "/opt/tmp/file"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "accept_untrusted_certs", "true"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_token.#", "auth_token.0.%", "auth_token.0.token"},
			},
			{
				Config: hclServiceConnectionOpenshiftAuthorizationTokenBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_token.0.token", "token"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_token.#", "auth_token.0.%", "auth_token.0.token"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_authorizationNone_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationNoneBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_none.0.%", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_none.0.kube_config", "config"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_none.#", "auth_none.0.%", "auth_none.0.kube_config"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_authorizationNone_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationNoneBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_none.0.%", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_none.0.kube_config", "config"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_none.#", "auth_none.0.%", "auth_none.0.kube_config"},
			},
			{
				Config: hclServiceConnectionOpenshiftAuthorizationNoneUpdate(serviceEndpointName, "https://ado.test2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_none.0.%", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_none.0.kube_config", "config2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test2"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_none.#", "auth_none.0.%", "auth_none.0.kube_config"},
			},
			{
				Config: hclServiceConnectionOpenshiftAuthorizationNoneBasic(serviceEndpointName, "https://ado.test2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "auth_none.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test2"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_none.#", "auth_none.0.%", "auth_none.0.kube_config"},
			},
		},
	})
}

func TestAccServiceEndpointOpenshift_requireImportError(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_openshift"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionOpenshiftAuthorizationBasic(serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclServiceConnectionOpenshiftRequireImport(serviceEndpointName, "https://ado.test"),
				ExpectError: regexp.MustCompile("already exists"),
			},
		},
	})
}

func hclServiceConnectionOpenshiftAuthorizationBasic(seName, url string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_openshift" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "%s"
  auth_basic {
    username = "username"
    password = "password"
  }
}`, hclSvcEndpointOpenshiftProject(), seName, url)
}

func hclServiceConnectionOpenshiftAuthorizationBasicComplete(seName, url, authFile string, untrustedCert bool) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_openshift" "test" {
  project_id                 = data.betterado_project.test.id
  service_endpoint_name      = "%s"
  server_url                 = "%s"
  certificate_authority_file = "%s"
  accept_untrusted_certs     = "%t"
  auth_basic {
    username = "username2"
    password = "password2"
  }
}`, hclSvcEndpointOpenshiftProject(), seName, url, authFile, untrustedCert)
}

func hclServiceConnectionOpenshiftAuthorizationTokenBasic(seName, url string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_openshift" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "%s"
  auth_token {
    token = "token"
  }
}`, hclSvcEndpointOpenshiftProject(), seName, url)
}

func hclServiceConnectionOpenshiftAuthorizationTokenComplete(seName, url, authFile string, untrustedCert bool) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_openshift" "test" {
  project_id                 = data.betterado_project.test.id
  service_endpoint_name      = "%s"
  server_url                 = "%s"
  certificate_authority_file = "%s"
  accept_untrusted_certs     = "%t"
  auth_token {
    token = "token2"
  }
}`, hclSvcEndpointOpenshiftProject(), seName, url, authFile, untrustedCert)
}

func hclServiceConnectionOpenshiftAuthorizationNoneBasic(seName, url string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_openshift" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "%s"
  auth_none {
    kube_config = "config"
  }
}`, hclSvcEndpointOpenshiftProject(), seName, url)
}

func hclServiceConnectionOpenshiftAuthorizationNoneUpdate(seName, url string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_openshift" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "%s"
  auth_none {
    kube_config = "config2"
  }
}`, hclSvcEndpointOpenshiftProject(), seName, url)
}

func hclServiceConnectionOpenshiftRequireImport(seName, url string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_openshift" "import" {
  project_id            = betterado_serviceendpoint_openshift.test.project_id
  service_endpoint_name = betterado_serviceendpoint_openshift.test.service_endpoint_name
  server_url            = betterado_serviceendpoint_openshift.test.server_url
  auth_basic {
    username = tolist(betterado_serviceendpoint_openshift.test.auth_basic)[0].username
    password = tolist(betterado_serviceendpoint_openshift.test.auth_basic)[0].password
  }
}`, hclServiceConnectionOpenshiftAuthorizationBasic(seName, url))
}

// svcEpOpenshiftExtensionEnv names the variable an operator sets when the
// marketplace extension that contributes the OpenShift endpoint type
// (openshift) is installed in the organisation under test.
const svcEpOpenshiftExtensionEnv = "AZDO_TEST_OPENSHIFT_EXTENSION"

// hclSvcEndpointOpenshiftProject looks up the shared fixture project the
// OpenShift tests create their endpoints in.
func hclSvcEndpointOpenshiftProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// hclSvcEndpointOpenshiftShared returns HCL for a basic-authorization OpenShift
// endpoint in the shared fixture project; prefix varies every value that can be
// updated and extra is appended as given.
func hclSvcEndpointOpenshiftShared(seName, prefix, extra string) string {
	return fmt.Sprintf(`
%[3]s

resource "betterado_serviceendpoint_openshift" "test" {
  project_id                 = data.betterado_project.test.id
  service_endpoint_name      = %[1]q
  description                = "%[2]s description"
  server_url                 = "https://%[2]s.openshift.example.com"
  certificate_authority_file = "/opt/%[2]s/ca.pem"
  accept_untrusted_certs     = true
  auth_basic {
    username = "%[2]s-user"
    password = "not-a-real-password"
  }
}
%[4]s`, seName, prefix, hclSvcEndpointOpenshiftProject(), extra)
}

func hclSvcEndpointOpenshiftDataSources() string {
	return `
data "betterado_serviceendpoint_openshift" "by_id" {
  project_id          = betterado_serviceendpoint_openshift.test.project_id
  service_endpoint_id = betterado_serviceendpoint_openshift.test.id
}

data "betterado_serviceendpoint_openshift" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_openshift.test.service_endpoint_name
}
`
}

// TestAccServiceEndpointOpenshift_importAndDataSource covers import and the
// betterado_serviceendpoint_openshift data source in the shared fixture
// project: apply, idempotency, update, the data source by ID and by name, then
// import by project ID and by project name (the credentials are write-only).
func TestAccServiceEndpointOpenshift_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOpenshiftExtensionEnv, "openshift")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_openshift"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointOpenshiftShared(name, "first", "")
	updated := hclSvcEndpointOpenshiftShared(updatedName, "second", hclSvcEndpointOpenshiftDataSources())
	ignore := []string{"auth_basic.#", "auth_basic.0.%", "auth_basic.0.username", "auth_basic.0.password"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "server_url", "https://first.openshift.example.com"),
					resource.TestCheckResourceAttr(node, "certificate_authority_file", "/opt/first/ca.pem"),
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					testutils.CheckServiceEndpointExistsWithName(node, name),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-openshift", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "server_url", "https://second.openshift.example.com"),
					resource.TestCheckResourceAttr(node, "certificate_authority_file", "/opt/second/ca.pem"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "server_url", "https://second.openshift.example.com"),
					resource.TestCheckResourceAttr(dsByID, "certificate_authority_file", "/opt/second/ca.pem"),
					resource.TestCheckResourceAttr(dsByID, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "server_url", "https://second.openshift.example.com"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: ignore,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: ignore,
			},
		},
	})
}
