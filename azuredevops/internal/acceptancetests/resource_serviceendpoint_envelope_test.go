//go:build (all || resource_serviceendpoint_envelope) && !exclude_resource_serviceendpoint_envelope

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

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
		if got := ep.CreationDate.Time.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano); got != attrs["creation_date"] {
			return fmt.Errorf("the API reports creationDate=%s, state has %q", got, attrs["creation_date"])
		}
		if ep.ModificationDate != nil && !ep.ModificationDate.Time.IsZero() {
			if got := ep.ModificationDate.Time.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano); got != attrs["modification_date"] {
				return fmt.Errorf("the API reports modificationDate=%s, state has %q", got, attrs["modification_date"])
			}
		} else if attrs["modification_date"] != "" {
			return fmt.Errorf("state has modification_date=%q, the API reports none", attrs["modification_date"])
		}
		if ep.ModifiedBy != nil && ep.ModifiedBy.Id != nil && *ep.ModifiedBy.Id != attrs["modified_by.id"] {
			return fmt.Errorf("the API reports modifiedBy=%+v, state has %q", ep.ModifiedBy, attrs["modified_by.id"])
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/serviceendpoint/endpoints/%s?api-version=7.1", orgURL, attrs["project_id"], attrs["id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-serviceendpoint-envelope", url, ep)
		return nil
	}
}

// envelopeNoIDPlaceholder is the ID the test framework gives a resource whose state has no id attribute.
const envelopeNoIDPlaceholder = "id-attribute-not-set"

// envelopeCheckDestroy waits until the service no longer serves the endpoints of the given type.
func envelopeCheckDestroy(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients := testutils.GetProvider().Meta().(*client.AggregatedClient)
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			if res.Primary.ID == envelopeNoIDPlaceholder {
				continue // the state an import step leaves behind holds no endpoint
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

// envelopeSteps are the steps every envelope test shares: the read-back
// assertions of the first apply, the idempotency step and an update that
// changes the writable values.
type envelopeCase struct {
	resourceType string
	node         string
	dataNode     string // empty when the type has no data source here
	hcl          func(extra string) string
	// firstExtra and updateExtra are the writable values of step 1 and of the update.
	firstExtra, updateExtra string
	// service_management_reference is not exercised: the service echoes the value
	// of a write but does not store it on this organisation (a read returns null).
	importIgnore []string
	withImport   bool
}

func (c envelopeCase) steps() []resource.TestStep {
	first := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(c.node, "is_ready", "true"),
		resource.TestCheckResourceAttr(c.node, "is_shared", "false"),
		resource.TestCheckResourceAttr(c.node, "is_outdated", "false"),
		resource.TestCheckResourceAttr(c.node, "is_disabled", "false"),
		resource.TestCheckResourceAttr(c.node, "owner", "library"),
		resource.TestCheckResourceAttrSet(c.node, "created_by.id"),
		resource.TestCheckResourceAttrSet(c.node, "created_by.display_name"),
		resource.TestCheckResourceAttrSet(c.node, "creation_date"),
		resource.TestCheckResourceAttr(c.node, "service_endpoint_project_references.#", "1"),
		resource.TestCheckResourceAttrPair(c.node, "service_endpoint_project_references.0.project_id", c.node, "project_id"),
		resource.TestCheckResourceAttrSet(c.node, "data.%"),
		// the service reports no readers group or operation status for a healthy endpoint here
		resource.TestCheckNoResourceAttr(c.node, "operation_status.state"),
		resource.TestCheckNoResourceAttr(c.node, "service_management_reference"),
		envelopeCheckAgainstAPI(c.node, false),
	}
	if c.dataNode != "" {
		first = append(
			first,
			resource.TestCheckResourceAttr(c.dataNode, "is_ready", "true"),
			resource.TestCheckResourceAttr(c.dataNode, "is_disabled", "false"),
			resource.TestCheckResourceAttr(c.dataNode, "owner", "library"),
			resource.TestCheckResourceAttrPair(c.dataNode, "created_by.id", c.node, "created_by.id"),
			resource.TestCheckResourceAttrPair(c.dataNode, "creation_date", c.node, "creation_date"),
			resource.TestCheckResourceAttr(c.dataNode, "service_endpoint_project_references.#", "1"),
		)
	}
	update := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(c.node, "is_disabled", "true"),
		resource.TestCheckResourceAttr(c.node, "owner", "library"),
		resource.TestCheckResourceAttrSet(c.node, "created_by.id"),
		resource.TestCheckResourceAttrSet(c.node, "creation_date"),
		resource.TestCheckResourceAttrSet(c.node, "modification_date"),
		resource.TestCheckResourceAttrSet(c.node, "modified_by.id"),
		envelopeCheckAgainstAPI(c.node, true),
	}
	if c.dataNode != "" {
		update = append(update, resource.TestCheckResourceAttr(c.dataNode, "is_disabled", "true"))
	}
	steps := []resource.TestStep{
		{Config: c.hcl(c.firstExtra), Check: resource.ComposeTestCheckFunc(first...)},
		{Config: c.hcl(c.firstExtra), PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			Config: c.hcl(c.updateExtra),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.node, plancheck.ResourceActionUpdate)},
			},
			Check: resource.ComposeTestCheckFunc(update...),
		},
		{Config: c.hcl(c.updateExtra), PlanOnly: true, ExpectNonEmptyPlan: false},
	}
	if c.withImport {
		steps = append(steps, resource.TestStep{
			ResourceName:            c.node,
			ImportState:             true,
			ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(c.node),
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: c.importIgnore,
		})
	}
	return steps
}

func (c envelopeCase) run(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             envelopeCheckDestroy(c.resourceType),
		Steps:                    c.steps(),
	})
}

// generic: a typed resource with a data source, in the shared fixture project.
func TestAccServiceEndpointEnvelope_generic(t *testing.T) {
	name := testutils.GenerateResourceName()
	envelopeCase{
		resourceType: "betterado_serviceendpoint_generic",
		node:         "betterado_serviceendpoint_generic.test",
		dataNode:     "data.betterado_serviceendpoint_generic.test",
		hcl: func(extra string) string {
			return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}

resource "betterado_serviceendpoint_generic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  server_url            = "https://some-server.example.com"
%s
}

data "betterado_serviceendpoint_generic" "test" {
  project_id          = betterado_serviceendpoint_generic.test.project_id
  service_endpoint_id = betterado_serviceendpoint_generic.test.id
  depends_on          = [betterado_serviceendpoint_generic.test]
}`, SharedFixtureProjectName, name, extra)
		},
		firstExtra:   `  owner = "library"`,
		updateExtra:  "  is_disabled = true",
		importIgnore: []string{"password"},
		withImport:   true,
	}.run(t)
}

// generic v2: the type whose data map the envelope's data attribute mirrors.
func TestAccServiceEndpointEnvelope_genericV2(t *testing.T) {
	name := testutils.GenerateResourceName()
	envelopeCase{
		resourceType: "betterado_serviceendpoint_generic_v2",
		node:         "betterado_serviceendpoint_generic_v2.test",
		dataNode:     "data.betterado_serviceendpoint_generic_v2.test",
		hcl: func(extra string) string {
			return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}

resource "betterado_serviceendpoint_generic_v2" "test" {
  project_id           = data.betterado_project.test.id
  name                 = %q
  type                 = "generic"
  server_url           = "https://example.com"
  authorization_scheme = "UsernamePassword"
  authorization_parameters = {
    username = "envelope-user"
    password = "envelope-secret"
  }
  parameters = {}
%s
}

data "betterado_serviceendpoint_generic_v2" "test" {
  project_id = betterado_serviceendpoint_generic_v2.test.project_id
  id         = betterado_serviceendpoint_generic_v2.test.id
  depends_on = [betterado_serviceendpoint_generic_v2.test]
}`, SharedFixtureProjectName, name, extra)
		},
		// generic_v2 declares owner itself, read-only: the first step sets no owner.
		firstExtra:  "",
		updateExtra: "  is_disabled = true",
	}.run(t)
}

// aws: a typed resource without a data source; the writable values reach the API through its own request.
func TestAccServiceEndpointEnvelope_typedAws(t *testing.T) {
	name := testutils.GenerateResourceName()
	envelopeCase{
		resourceType: "betterado_serviceendpoint_aws",
		node:         "betterado_serviceendpoint_aws.test",
		hcl: func(extra string) string {
			return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}

resource "betterado_serviceendpoint_aws" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  access_key_id         = "0000"
  secret_access_key     = "secretkey"
%s
}`, SharedFixtureProjectName, name, extra)
		},
		firstExtra:  "  is_disabled = false",
		updateExtra: "  is_disabled = true",
	}.run(t)
}
