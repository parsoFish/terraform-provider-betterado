//go:build (all || resource_serviceendpoint_envelope) && !exclude_resource_serviceendpoint_envelope

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// The envelope attributes (is_ready, owner, created_by, ...) are on every
// service endpoint resource and data source. These tests check them on a
// generic v2 endpoint (the type with a free data map) and on a typed one (AWS),
// against what the service itself returns.

// envelopeEndpoint reads the endpoint behind a resource node straight from the API.
func envelopeEndpoint(s *terraform.State, node string) (*serviceendpoint.ServiceEndpoint, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", node)
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("service endpoint ID %q is not a UUID: %w", res.Primary.ID, err)
	}
	projectID := res.Primary.Attributes["project_id"]
	clients := testutils.GetProvider().Meta().(*client.AggregatedClient)
	return clients.ServiceEndpointClient.GetServiceEndpointDetails(clients.Ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &id,
		Project:    &projectID,
	})
}

// envelopeCheckAgainstAPI compares the state of the node with the API's answer.
func envelopeCheckAgainstAPI(node string, wantDisabled bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ep, err := envelopeEndpoint(s, node)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[node].Primary.Attributes
		if ep.IsReady == nil || !*ep.IsReady {
			return fmt.Errorf("the API reports the endpoint as not ready: %v", ep.IsReady)
		}
		if ep.IsDisabled == nil || *ep.IsDisabled != wantDisabled {
			return fmt.Errorf("the API reports isDisabled=%v, want %v", ep.IsDisabled, wantDisabled)
		}
		if ep.Owner == nil || !strings.EqualFold(*ep.Owner, attrs["owner"]) {
			return fmt.Errorf("the API reports owner=%v, state has %q", ep.Owner, attrs["owner"])
		}
		if ep.CreatedBy == nil || ep.CreatedBy.Id == nil || *ep.CreatedBy.Id != attrs["created_by.id"] {
			return fmt.Errorf("the API reports createdBy=%+v, state has %q", ep.CreatedBy, attrs["created_by.id"])
		}
		if ep.CreationDate == nil || ep.CreationDate.Time.IsZero() {
			return fmt.Errorf("the API reports no creationDate")
		}
		if got := ep.CreationDate.Time.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"); got != attrs["creation_date"] {
			return fmt.Errorf("the API reports creationDate=%s, state has %q", got, attrs["creation_date"])
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/serviceendpoint/endpoints/%s?api-version=7.1", orgURL, attrs["project_id"], attrs["id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-serviceendpoint-envelope", url, ep)
		return nil
	}
}

// envelopeCheckDestroy waits until the service no longer serves the endpoints of the given type.
func envelopeCheckDestroy(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients := testutils.GetProvider().Meta().(*client.AggregatedClient)
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			id, err := uuid.Parse(res.Primary.ID)
			if err != nil {
				return fmt.Errorf("service endpoint ID %q is not a UUID: %w", res.Primary.ID, err)
			}
			projectID := res.Primary.Attributes["project_id"]
			err = testutils.EventuallyGone(func() error {
				ep, getErr := clients.ServiceEndpointClient.GetServiceEndpointDetails(clients.Ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
					EndpointId: &id,
					Project:    &projectID,
				})
				if getErr != nil {
					if utils.ResponseWasNotFound(getErr) {
						return nil
					}
					return fmt.Errorf("reading service endpoint %s: %w", id, getErr)
				}
				if ep != nil && ep.Id != nil {
					return fmt.Errorf("service endpoint %s still exists", id)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}

func hclEnvelopeGenericV2(projectName, name string, extra string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_generic_v2" "test" {
  project_id           = betterado_project.project.id
  name                 = "%s"
  type                 = "generic"
  server_url           = "https://example.com"
  authorization_scheme = "UsernamePassword"
  authorization_parameters = {
    username = "envelope-user"
    password = "envelope-secret"
  }
%s
}

data "betterado_serviceendpoint_generic_v2" "test" {
  project_id = betterado_project.project.id
  id         = betterado_serviceendpoint_generic_v2.test.id
}`, testutils.HclProjectResource(projectName), name, extra)
}

func TestAccServiceEndpointEnvelope_genericV2(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	name := testutils.GenerateResourceName()
	node := "betterado_serviceendpoint_generic_v2.test"
	dataNode := "data.betterado_serviceendpoint_generic_v2.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             envelopeCheckDestroy("betterado_serviceendpoint_generic_v2"),
		Steps: []resource.TestStep{
			{
				Config: hclEnvelopeGenericV2(projectName, name, `  owner       = "library"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_ready", "true"),
					resource.TestCheckResourceAttr(node, "is_shared", "false"),
					resource.TestCheckResourceAttr(node, "is_outdated", "false"),
					resource.TestCheckResourceAttr(node, "is_disabled", "false"),
					resource.TestCheckResourceAttr(node, "owner", "library"),
					resource.TestCheckResourceAttrSet(node, "created_by.id"),
					resource.TestCheckResourceAttrSet(node, "created_by.display_name"),
					resource.TestCheckResourceAttrSet(node, "creation_date"),
					resource.TestCheckResourceAttr(node, "service_endpoint_project_references.#", "1"),
					resource.TestCheckResourceAttrPair(node, "service_endpoint_project_references.0.project_id", "betterado_project.project", "id"),
					resource.TestCheckResourceAttr(node, "service_endpoint_project_references.0.name", name),
					resource.TestCheckResourceAttrSet(node, "data.%"),
					resource.TestCheckNoResourceAttr(node, "service_management_reference"),
					envelopeCheckAgainstAPI(node, false),

					resource.TestCheckResourceAttr(dataNode, "is_ready", "true"),
					resource.TestCheckResourceAttr(dataNode, "is_disabled", "false"),
					resource.TestCheckResourceAttr(dataNode, "owner", "library"),
					resource.TestCheckResourceAttrPair(dataNode, "created_by.id", node, "created_by.id"),
					resource.TestCheckResourceAttrPair(dataNode, "creation_date", node, "creation_date"),
					resource.TestCheckResourceAttr(dataNode, "service_endpoint_project_references.#", "1"),
				),
			},
			{
				// idempotency
				Config:             hclEnvelopeGenericV2(projectName, name, `  owner       = "library"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// update: disable the endpoint and set a Service Tree reference
				Config: hclEnvelopeGenericV2(projectName, name, "  is_disabled = true\n  service_management_reference = \"envelope-ref\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_disabled", "true"),
					resource.TestCheckResourceAttr(node, "service_management_reference", "envelope-ref"),
					resource.TestCheckResourceAttr(node, "owner", "library"),
					resource.TestCheckResourceAttrSet(node, "created_by.id"),
					envelopeCheckAgainstAPI(node, true),
					resource.TestCheckResourceAttr(dataNode, "is_disabled", "true"),
					resource.TestCheckResourceAttr(dataNode, "service_management_reference", "envelope-ref"),
				),
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"authorization_parameters"},
			},
		},
	})
}

func hclEnvelopeAws(projectName, name string, extra string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_aws" "test" {
  project_id            = betterado_project.project.id
  service_endpoint_name = "%s"
  access_key_id         = "0000"
  secret_access_key     = "secretkey"
%s
}`, testutils.HclProjectResource(projectName), name, extra)
}

// A typed resource gets the envelope without knowing about it, and the
// writable values reach the API through its own request.
func TestAccServiceEndpointEnvelope_typedAws(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	name := testutils.GenerateResourceName()
	node := "betterado_serviceendpoint_aws.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             envelopeCheckDestroy("betterado_serviceendpoint_aws"),
		Steps: []resource.TestStep{
			{
				Config: hclEnvelopeAws(projectName, name, "  is_disabled = true"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "is_disabled", "true"),
					resource.TestCheckResourceAttr(node, "is_ready", "true"),
					resource.TestCheckResourceAttr(node, "owner", "library"),
					resource.TestCheckResourceAttrSet(node, "created_by.id"),
					resource.TestCheckResourceAttrSet(node, "creation_date"),
					resource.TestCheckResourceAttr(node, "service_endpoint_project_references.#", "1"),
					envelopeCheckAgainstAPI(node, true),
				),
			},
			{
				Config:             hclEnvelopeAws(projectName, name, "  is_disabled = true"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclEnvelopeAws(projectName, name, "  is_disabled = false"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_disabled", "false"),
					envelopeCheckAgainstAPI(node, false),
				),
			},
		},
	})
}
