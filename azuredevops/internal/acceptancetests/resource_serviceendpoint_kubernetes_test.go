//go:build (all || resource_serviceendpoint_kubernetes) && !exclude_resource_serviceendpoint_kubernetes

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpKubernetesType = "betterado_serviceendpoint_kubernetes"
	svcEpKubernetesNode = svcEpKubernetesType + ".test"
	svcEpKubernetesByID = "data." + svcEpKubernetesType + ".by_id"
	svcEpKubernetesByNm = "data." + svcEpKubernetesType + ".by_name"
)

// TestAccServiceEndpointKubernetes_azureSubscription_failedOperationIsAnError
// sends a service principal the service cannot validate. The service stores the
// endpoint and then reports a failed operation status; the provider must fail
// the apply with the service's message (the endpoint is tainted, not
// orphaned), a second apply must replace the tainted endpoint, and when the
// test ends nothing may be left in the project.
func TestAccServiceEndpointKubernetes_azureSubscription_failedOperationIsAnError(t *testing.T) {
	name := testutils.GenerateResourceName()
	fake := svcEpKubernetesAzureConfig{
		apiURL:           "https://aks.example.com",
		subscriptionID:   "00000000-0000-0000-0000-0000000000b1",
		subscriptionName: "example subscription",
		tenantID:         "00000000-0000-0000-0000-0000000000c1",
		resourceGroup:    "example-rg",
		clusterName:      "example-cluster",
		spnID:            "00000000-0000-0000-0000-00000000000a",
		spnKey:           "not-a-real-key",
	}
	config := hclSvcEpKubernetesAzure(fake, name, "failed operation", "test-ns", true)
	failed := svcEpFailedOperationRegexp("Unable to extract Azure Service Principal Key.")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpNamedGoneEventually(name),
		Steps: []resource.TestStep{
			{Config: config, ExpectError: failed},
			{
				PreConfig: requireSvcEpListedAfterFailure(t, name),
				// the first apply stored the endpoint: it is tainted, so the plan replaces it
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(svcEpKubernetesNode, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				ExpectError: failed,
			},
		},
	})
}

// TestAccServiceEndpointKubernetes_azureSubscription is the lifecycle of the
// AzureSubscription authorization with a manual service principal: the service
// principal and namespace values, an in-place update of the name and
// description, a replacement when a value the service cannot update changes,
// the data source and import. The service validates the service principal
// against Azure when the endpoint is saved, so it needs the real AKS cluster
// and service principal of requireSvcEpKubernetesAKS and skips without them.
// The failure path is covered live by
// TestAccServiceEndpointKubernetes_azureSubscription_failedOperationIsAnError.
func TestAccServiceEndpointKubernetes_azureSubscription(t *testing.T) {
	azure := svcEpKubernetesAzureFromEnv(requireSvcEpKubernetesAKS(t))
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	first := hclSvcEpKubernetesAzure(azure, name, "first description", "test-ns", true)
	second := hclSvcEpKubernetesAzure(azure, updatedName, "second description", "test-ns", true)
	secondWithData := second + hclSvcEpKubernetesDataSourceByID()
	third := hclSvcEpKubernetesAzure(azure, updatedName, "second description", "other-ns", false)
	clusterID := "/subscriptions/" + azure.subscriptionID + "/resourcegroups/" + azure.resourceGroup +
		"/providers/Microsoft.ContainerService/managedClusters/" + azure.clusterName

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpKubernetesType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "authorization_type", "AzureSubscription"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "apiserver_url", azure.apiURL),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "authorization.scheme", "Kubernetes"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.#", "1"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.cluster_name", azure.clusterName),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.namespace", "test-ns"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.spn_id", azure.spnID),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.spn_creation_method", "Manual"),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{
						"data:authorizationType":     "AzureSubscription",
						"data:namespace":             "test-ns",
						"data:clusterAdmin":          "true",
						"data:azureSubscriptionId":   azure.subscriptionID,
						"param:spnId":                azure.spnID,
						"param:spnCreationMethod":    "Manual",
						"param:azureTenantId":        azure.tenantID,
						"data:clusterId":             clusterID,
						"data:azureSubscriptionName": azure.subscriptionName,
						"param:azureEnvironment":     "AzureCloud",
					}),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-kubernetes", svcEpKubernetesNode),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(svcEpKubernetesNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "description", "second description"),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{
						"param:spnId": azure.spnID,
					}),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: secondWithData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(svcEpKubernetesByID, "service_endpoint_id", svcEpKubernetesNode, "id"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "authorization_type", "AzureSubscription"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "apiserver_url", azure.apiURL),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "azure_subscription.0.namespace", "test-ns"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "azure_subscription.0.cluster_name", azure.clusterName),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "azure_subscription.0.spn_id", azure.spnID),
				),
			},
			{Config: secondWithData, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: third,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(svcEpKubernetesNode, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.namespace", "other-ns"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.cluster_admin", "false"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.spn_id", azure.spnID),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{
						"data:namespace":    "other-ns",
						"data:clusterAdmin": "false",
						"param:spnId":       azure.spnID,
					}),
				),
			},
			{Config: third, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            svcEpKubernetesNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(svcEpKubernetesNode),
				ImportStateVerifyIgnore: []string{"azure_subscription.0.spn_key"},
			},
			{
				ResourceName:            svcEpKubernetesNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(svcEpKubernetesNode),
				ImportStateVerifyIgnore: []string{"azure_subscription.0.spn_key"},
			},
		},
	})
}

func TestAccServiceEndpointKubernetes_serviceAccount(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	first := hclSvcEpKubernetesServiceAccount(name, "first", true, true)
	second := hclSvcEpKubernetesServiceAccount(updatedName, "second", false, false)
	secondWithData := second + hclSvcEpKubernetesDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpKubernetesType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "authorization_type", "ServiceAccount"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_account.#", "1"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_account.0.accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_account.0.is_created_from_secret_yaml", "true"),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{
						"data:authorizationType":        "ServiceAccount",
						"data:acceptUntrustedCerts":     "true",
						"param:isCreatedFromSecretYaml": "true",
					}),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-kubernetes-serviceaccount", svcEpKubernetesNode),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_account.0.accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_account.0.is_created_from_secret_yaml", "false"),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{
						"data:acceptUntrustedCerts":     "false",
						"param:isCreatedFromSecretYaml": "false",
					}),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: secondWithData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(svcEpKubernetesByID, "service_endpoint_id", svcEpKubernetesNode, "id"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "authorization_type", "ServiceAccount"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "service_account.0.accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttrPair(svcEpKubernetesByNm, "service_endpoint_id", svcEpKubernetesNode, "id"),
				),
			},
			{Config: secondWithData, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            svcEpKubernetesNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(svcEpKubernetesNode),
				ImportStateVerifyIgnore: []string{"service_account.0.token", "service_account.0.ca_cert"},
			},
		},
	})
}

func TestAccServiceEndpointKubernetes_kubeConfig(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	first := hclSvcEpKubernetesKubeConfig(name, "dev-frontend", true)
	second := hclSvcEpKubernetesKubeConfig(updatedName, "dev-backend", false)
	secondWithData := second + hclSvcEpKubernetesDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpKubernetesType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "authorization_type", "Kubeconfig"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "authorization.scheme", "Kubernetes"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "kubeconfig.#", "1"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "kubeconfig.0.cluster_context", "dev-frontend"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "kubeconfig.0.accept_untrusted_certs", "true"),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{
						"data:authorizationType":    "Kubeconfig",
						"data:acceptUntrustedCerts": "true",
						"param:clusterContext":      "dev-frontend",
					}),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "kubeconfig.0.cluster_context", "dev-backend"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "kubeconfig.0.accept_untrusted_certs", "false"),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{
						"data:acceptUntrustedCerts": "false",
						"param:clusterContext":      "dev-backend",
					}),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: secondWithData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(svcEpKubernetesByID, "service_endpoint_id", svcEpKubernetesNode, "id"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "authorization_type", "Kubeconfig"),
					resource.TestCheckResourceAttr(svcEpKubernetesByID, "kubeconfig.0.cluster_context", "dev-backend"),
					resource.TestCheckResourceAttrPair(svcEpKubernetesByNm, "service_endpoint_id", svcEpKubernetesNode, "id"),
				),
			},
			{Config: secondWithData, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            svcEpKubernetesNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(svcEpKubernetesNode),
				ImportStateVerifyIgnore: []string{"kubeconfig.0.kube_config"},
			},
		},
	})
}

// TestAccServiceEndpointKubernetes_authorizationTypeValidation checks that a
// typo in authorization_type and a block that does not match it fail at plan.
func TestAccServiceEndpointKubernetes_authorizationTypeValidation(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpKubernetesType),
		Steps: []resource.TestStep{
			{
				Config:      hclSvcEpKubernetesMismatch(name, "Kubeconfig"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Block does not match authorization_type|Missing or repeated block`),
			},
			{
				Config:      hclSvcEpKubernetesMismatch(name, "Token"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)must be one of`),
			},
		},
	})
}

// svcEpKubernetesAKSEnv names the variables of a real AKS cluster the service
// can reach, with a service principal that may manage it. The namespace flags
// and the names the server records when it provisions a service account only
// take effect against such a cluster, so the tests that need one skip without
// them.
var svcEpKubernetesAKSEnv = []string{
	"AZDO_TEST_AKS_SUBSCRIPTION_ID", "AZDO_TEST_AKS_SUBSCRIPTION_NAME", "AZDO_TEST_AKS_TENANT_ID",
	"AZDO_TEST_AKS_RESOURCE_GROUP", "AZDO_TEST_AKS_CLUSTER_NAME", "AZDO_TEST_AKS_API_URL",
	"AZDO_TEST_AKS_SPN_ID", "AZDO_TEST_AKS_SPN_KEY",
}

// requireSvcEpKubernetesAKS skips the test unless every AKS variable is set.
func requireSvcEpKubernetesAKS(t *testing.T) map[string]string {
	t.Helper()
	values := make(map[string]string, len(svcEpKubernetesAKSEnv))
	for _, name := range svcEpKubernetesAKSEnv {
		v := os.Getenv(name)
		if v == "" {
			t.Skipf("a reachable AKS cluster and its service principal are needed: %s not set", name)
		}
		values[name] = v
	}
	return values
}

// TestAccServiceEndpointKubernetes_createNamespace needs a real AKS cluster:
// the service creates the namespace and a service account in it when the
// endpoint is saved, and records the names it gave them.
func TestAccServiceEndpointKubernetes_createNamespace(t *testing.T) {
	aks := requireSvcEpKubernetesAKS(t)
	name := testutils.GenerateResourceName()
	config := hclSvcEpKubernetesProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_kubernetes" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  apiserver_url         = %[2]q
  authorization_type    = "AzureSubscription"

  azure_subscription {
    subscription_id           = %[3]q
    subscription_name         = %[4]q
    tenant_id                 = %[5]q
    resourcegroup_id          = %[6]q
    cluster_name              = %[7]q
    namespace                 = %[8]q
    spn_id                    = %[9]q
    spn_key                   = %[10]q
    spn_creation_method       = "Manual"
    create_or_reuse_namespace = true
    operation_type            = "createNamespace"
  }
}
`, name, aks["AZDO_TEST_AKS_API_URL"], aks["AZDO_TEST_AKS_SUBSCRIPTION_ID"], aks["AZDO_TEST_AKS_SUBSCRIPTION_NAME"],
		aks["AZDO_TEST_AKS_TENANT_ID"], aks["AZDO_TEST_AKS_RESOURCE_GROUP"], aks["AZDO_TEST_AKS_CLUSTER_NAME"],
		"tfacc"+name[len(name)-6:], aks["AZDO_TEST_AKS_SPN_ID"], aks["AZDO_TEST_AKS_SPN_KEY"])

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpKubernetesType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.create_or_reuse_namespace", "true"),
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.operation_type", "createNamespace"),
					resource.TestCheckResourceAttrSet(svcEpKubernetesNode, "service_account_name"),
					resource.TestCheckResourceAttrSet(svcEpKubernetesNode, "secret_name"),
					resource.TestCheckResourceAttrSet(svcEpKubernetesNode, "role_binding_name"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            svcEpKubernetesNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(svcEpKubernetesNode),
				ImportStateVerifyIgnore: []string{"azure_subscription.0.spn_key"},
			},
		},
	})
}

// TestAccServiceEndpointKubernetes_azureAccessToken needs an Entra tenant: the
// on-behalf-of access token flow stores an access token fetched for a signed-in
// user, so the token and how it is fetched come from the operator.
func TestAccServiceEndpointKubernetes_azureAccessToken(t *testing.T) {
	aks := requireSvcEpKubernetesAKS(t)
	token := os.Getenv("AZDO_TEST_AKS_ACCESS_TOKEN")
	if token == "" {
		t.Skip("an Entra access token is needed: AZDO_TEST_AKS_ACCESS_TOKEN not set")
	}
	name := testutils.GenerateResourceName()
	config := hclSvcEpKubernetesProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_kubernetes" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  apiserver_url         = %[2]q
  authorization_type    = "AzureSubscription"

  azure_subscription {
    subscription_id                    = %[3]q
    subscription_name                  = %[4]q
    tenant_id                          = %[5]q
    resourcegroup_id                   = %[6]q
    cluster_name                       = %[7]q
    azure_access_token                 = %[8]q
    azure_access_token_fetching_method = "OnBehalfOf"
  }
}
`, name, aks["AZDO_TEST_AKS_API_URL"], aks["AZDO_TEST_AKS_SUBSCRIPTION_ID"], aks["AZDO_TEST_AKS_SUBSCRIPTION_NAME"],
		aks["AZDO_TEST_AKS_TENANT_ID"], aks["AZDO_TEST_AKS_RESOURCE_GROUP"], aks["AZDO_TEST_AKS_CLUSTER_NAME"], token)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpKubernetesType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpKubernetesNode, "azure_subscription.0.azure_access_token_fetching_method", "OnBehalfOf"),
					checkSvcEpKubernetesAPI(svcEpKubernetesNode, map[string]string{"param:accessTokenFetchingMethod": "OnBehalfOf"}),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// checkSvcEpKubernetesAPI reads the endpoint from the API and asserts the
// listed values. Keys are "data:<key>" (endpoint data), "param:<key>"
// (authorization parameter).
func checkSvcEpKubernetesAPI(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("invalid service endpoint ID %q: %w", res.Primary.ID, err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(context.Background(),
			serviceendpoint.GetServiceEndpointDetailsArgs{EndpointId: &id, Project: &projectID})
		if err != nil {
			return fmt.Errorf("reading service endpoint %s: %w", id, err)
		}
		if ep == nil || ep.Type == nil || *ep.Type != "kubernetes" {
			return fmt.Errorf("service endpoint %s is not a kubernetes endpoint", id)
		}
		for key, expected := range want {
			var got string
			var found bool
			switch {
			case len(key) > 5 && key[:5] == "data:":
				if ep.Data != nil {
					got, found = (*ep.Data)[key[5:]]
				}
			case len(key) > 6 && key[:6] == "param:":
				if ep.Authorization != nil && ep.Authorization.Parameters != nil {
					got, found = (*ep.Authorization.Parameters)[key[6:]]
				}
			default:
				return fmt.Errorf("unknown check key %q", key)
			}
			if !found || got != expected {
				return fmt.Errorf("service endpoint %s: %s = %q (present %v), want %q", id, key, got, found, expected)
			}
		}
		return nil
	}
}

func hclSvcEpKubernetesProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// svcEpKubernetesAzureConfig are the cluster and service principal values of an
// AzureSubscription endpoint.
type svcEpKubernetesAzureConfig struct {
	apiURL, subscriptionID, subscriptionName, tenantID, resourceGroup, clusterName, spnID, spnKey string
}

// svcEpKubernetesAzureFromEnv takes the values from the AKS variables of
// requireSvcEpKubernetesAKS.
func svcEpKubernetesAzureFromEnv(aks map[string]string) svcEpKubernetesAzureConfig {
	return svcEpKubernetesAzureConfig{
		apiURL:           aks["AZDO_TEST_AKS_API_URL"],
		subscriptionID:   aks["AZDO_TEST_AKS_SUBSCRIPTION_ID"],
		subscriptionName: aks["AZDO_TEST_AKS_SUBSCRIPTION_NAME"],
		tenantID:         aks["AZDO_TEST_AKS_TENANT_ID"],
		resourceGroup:    aks["AZDO_TEST_AKS_RESOURCE_GROUP"],
		clusterName:      aks["AZDO_TEST_AKS_CLUSTER_NAME"],
		spnID:            aks["AZDO_TEST_AKS_SPN_ID"],
		spnKey:           aks["AZDO_TEST_AKS_SPN_KEY"],
	}
}

func hclSvcEpKubernetesAzure(c svcEpKubernetesAzureConfig, name, description, namespace string, clusterAdmin bool) string {
	return hclSvcEpKubernetesProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_kubernetes" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[5]q
  apiserver_url         = %[6]q
  authorization_type    = "AzureSubscription"

  azure_subscription {
    subscription_id     = %[7]q
    subscription_name   = %[8]q
    tenant_id           = %[9]q
    resourcegroup_id    = %[10]q
    cluster_name        = %[11]q
    namespace           = %[2]q
    cluster_admin       = %[3]t
    spn_id              = %[4]q
    spn_key             = %[12]q
    spn_creation_method = "Manual"
  }
}
`, name, namespace, clusterAdmin, c.spnID, description, c.apiURL, c.subscriptionID, c.subscriptionName,
		c.tenantID, c.resourceGroup, c.clusterName, c.spnKey)
}

func hclSvcEpKubernetesServiceAccount(name, prefix string, acceptUntrusted, fromSecretYaml bool) string {
	return hclSvcEpKubernetesProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_kubernetes" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  apiserver_url         = "https://%[2]s.cluster.example.com"
  authorization_type    = "ServiceAccount"

  service_account {
    accept_untrusted_certs      = %[3]t
    is_created_from_secret_yaml = %[4]t
    token                       = "%[2]s-not-a-real-token"
    ca_cert                     = "%[2]s-not-a-real-cert"
  }
}
`, name, prefix, acceptUntrusted, fromSecretYaml)
}

func hclSvcEpKubernetesKubeConfig(name, clusterContext string, acceptUntrusted bool) string {
	return hclSvcEpKubernetesProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_kubernetes" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  apiserver_url         = "https://sample-kubernetes-cluster.example.com"
  authorization_type    = "Kubeconfig"

  kubeconfig {
    accept_untrusted_certs = %[3]t
    cluster_context        = %[2]q
    kube_config            = <<-EOT
      apiVersion: v1
      clusters:
      - cluster:
          certificate-authority: fake-ca-file
          server: https://1.2.3.4
        name: development
      contexts:
      - context:
          cluster: development
          namespace: frontend
          user: developer
        name: %[2]s
      current-context: %[2]s
      kind: Config
      preferences: {}
      users:
      - name: developer
        user:
          client-certificate: fake-cert-file
          client-key: fake-key-file
    EOT
  }
}
`, name, clusterContext, acceptUntrusted)
}

func hclSvcEpKubernetesMismatch(name, authType string) string {
	return hclSvcEpKubernetesProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_kubernetes" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  apiserver_url         = "https://sample-kubernetes-cluster.example.com"
  authorization_type    = %[2]q

  service_account {
    token   = "not-a-real-token"
    ca_cert = "not-a-real-cert"
  }
}
`, name, authType)
}

func hclSvcEpKubernetesDataSources() string {
	return hclSvcEpKubernetesDataSourceByID() + `
data "betterado_serviceendpoint_kubernetes" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_kubernetes.test.service_endpoint_name
}
`
}

func hclSvcEpKubernetesDataSourceByID() string {
	return `
data "betterado_serviceendpoint_kubernetes" "by_id" {
  project_id          = betterado_serviceendpoint_kubernetes.test.project_id
  service_endpoint_id = betterado_serviceendpoint_kubernetes.test.id
}
`
}
