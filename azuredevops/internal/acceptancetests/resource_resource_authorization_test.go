//go:build (all || resource_resource_authorization) && !exclude_resource_resource_authorization

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const resourceAuthorizationResourceType = "betterado_resource_authorization"

// TestAccResourceAuthorization_CRUD authorizes a service endpoint for use by every pipeline of the
// shared fixture project and revokes it again.
func TestAccResourceAuthorization_CRUD(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfAuthNode := "betterado_resource_authorization.auth"
	authed := hclResourceAuthorizationEndpoint(name, true)
	unAuthed := hclResourceAuthorizationEndpoint(name, false)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             resourceAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: authed,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfAuthNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfAuthNode, "resource_id"),
					resource.TestCheckResourceAttr(tfAuthNode, "type", "endpoint"),
					resource.TestCheckResourceAttr(tfAuthNode, "authorized", "true"),
					resourceAuthorizationLiveCheck(tfAuthNode, true),
				),
			},
			{Config: authed, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: unAuthed,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfAuthNode, "authorized", "false"),
					resourceAuthorizationLiveCheck(tfAuthNode, false),
				),
			},
			{Config: unAuthed, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccResourceAuthorization_Definition_CRUD authorizes a variable group for one build definition
// and revokes it again. The variable group does not allow access to every pipeline: that would
// authorize the definition whatever this resource says.
func TestAccResourceAuthorization_Definition_CRUD(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfAuthNode := "betterado_resource_authorization.auth"
	authed := hclResourceAuthorizationDefinition(name, true)
	unAuthed := hclResourceAuthorizationDefinition(name, false)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             resourceAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: authed,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfAuthNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfAuthNode, "definition_id"),
					resource.TestCheckResourceAttrSet(tfAuthNode, "resource_id"),
					resource.TestCheckResourceAttr(tfAuthNode, "type", "variablegroup"),
					resource.TestCheckResourceAttr(tfAuthNode, "authorized", "true"),
					resourceAuthorizationLiveCheck(tfAuthNode, true),
				),
			},
			{Config: authed, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: unAuthed,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfAuthNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfAuthNode, "definition_id"),
					resource.TestCheckResourceAttrSet(tfAuthNode, "resource_id"),
					resource.TestCheckResourceAttr(tfAuthNode, "authorized", "false"),
					resourceAuthorizationLiveCheck(tfAuthNode, false),
				),
			},
			{Config: unAuthed, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Authorized again: an update step the other way.
			{
				Config: authed,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfAuthNode, "authorized", "true"),
					resourceAuthorizationLiveCheck(tfAuthNode, true),
				),
			},
		},
	})
}

// resourceAuthorizationLive reports whether the service shows the resource of a state resource as
// authorized, for the build definition when definition_id is set and for the project otherwise.
func resourceAuthorizationLive(attrs map[string]string) (bool, error) {
	clients, err := getDirectClient()
	if err != nil {
		return false, err
	}
	project, resourceType, resourceID := attrs["project_id"], attrs["type"], attrs["resource_id"]
	var refs *[]build.DefinitionResourceReference
	if attrs["definition_id"] == "" {
		refs, err = clients.BuildClient.GetProjectResources(clients.Ctx, build.GetProjectResourcesArgs{Project: &project, Type: &resourceType, Id: &resourceID})
	} else {
		definitionID, convErr := strconv.Atoi(attrs["definition_id"])
		if convErr != nil {
			return false, convErr
		}
		refs, err = clients.BuildClient.GetDefinitionResources(clients.Ctx, build.GetDefinitionResourcesArgs{Project: &project, DefinitionId: &definitionID})
	}
	if err != nil {
		return false, err
	}
	if refs != nil {
		for _, ref := range *refs {
			if ref.Id != nil && *ref.Id == resourceID && ref.Authorized != nil && *ref.Authorized {
				return true, nil
			}
		}
	}
	return false, nil
}

func resourceAuthorizationLiveCheck(node string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		got, err := resourceAuthorizationLive(rs.Primary.Attributes)
		if err != nil {
			return fmt.Errorf("reading the live authorization of %s: %w", node, err)
		}
		if got != want {
			return fmt.Errorf("the service shows %s as authorized=%t, want %t", node, got, want)
		}
		return nil
	}
}

// resourceAuthorizationCheckDestroyed asserts no betterado_resource_authorization of the state is
// still authorized once the test has destroyed everything.
func resourceAuthorizationCheckDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != resourceAuthorizationResourceType {
				continue
			}
			authorized, err := resourceAuthorizationLive(rs.Primary.Attributes)
			if err != nil {
				// The authorized resource is destroyed with it, and the service then no longer knows it.
				if utils.ResponseWasNotFound(err) {
					continue
				}
				return fmt.Errorf("reading the live authorization of %s: %w", rs.Primary.ID, err)
			}
			if authorized {
				return fmt.Errorf("resource authorization %s still authorizes its resource after destroy", rs.Primary.ID)
			}
		}
		return nil
	})
}

func hclResourceAuthorizationEndpoint(name string, authorized bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  personal_access_token = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
}

resource "betterado_resource_authorization" "auth" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_serviceendpoint_github.test.id
  type        = "endpoint"
  authorized  = %[3]t
}
`, name, SharedFixtureProjectName, authorized)
}

func hclResourceAuthorizationDefinition(name string, authorized bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_variable_group" "vg" {
  project_id   = data.betterado_project.test.id
  name         = %[1]q
  allow_access = false

  variable = [{
    name  = "key1"
    value = "value1"
  }]
}

resource "betterado_build_definition" "build" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_resource_authorization" "auth" {
  project_id    = data.betterado_project.test.id
  resource_id   = betterado_variable_group.vg.id
  definition_id = betterado_build_definition.build.id
  type          = "variablegroup"
  authorized    = %[3]t
}
`, name, SharedFixtureProjectName, authorized)
}
