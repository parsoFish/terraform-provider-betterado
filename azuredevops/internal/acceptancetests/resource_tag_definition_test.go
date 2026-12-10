//go:build (all || resource_tag_definition) && !exclude_resource_tag_definition

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func tagDefinitionDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

func hclTagDefinition(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_tag_definition" "test" {
  project_id = %q
  name       = %q
}
`, projectID, name)
}

func hclTagDefinitionWithActive(projectID, name string, active bool) string {
	return fmt.Sprintf(`
resource "betterado_tag_definition" "test" {
  project_id = %q
  name       = %q
  active     = %t
}
`, projectID, name, active)
}

// tagDefinitionIDs reads the scope and tag ids of a tag definition node from state.
func tagDefinitionIDs(s *terraform.State, tfNode string) (uuid.UUID, uuid.UUID, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return uuid.Nil, uuid.Nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	scope, err := uuid.Parse(rs.Primary.Attributes["project_id"])
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	tag, err := uuid.Parse(rs.Primary.ID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return scope, tag, nil
}

// tagDefinitionLive finds the tag definition in the scope's list. The list is read, not
// a GET by id: the service answers a GET from replicas that serve the definition as it was
// before the last write for many seconds.
func tagDefinitionLive(c *client.AggregatedClient, scope, tag uuid.UUID) (*core.WebApiTagDefinition, error) {
	tags, err := c.TaggingClient.ListTags(context.Background(), scope, true)
	if err != nil {
		return nil, err
	}
	for i := range tags {
		if tags[i].Id != nil && *tags[i].Id == tag {
			return &tags[i], nil
		}
	}
	return nil, nil
}

// checkTagDefinitionLive reads the tag definition straight from the Tagging
// service, waits for it to show the expected name and activity, and captures
// the live evidence.
func checkTagDefinitionLive(tfNode, wantName string, wantActive bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		scope, tag, err := tagDefinitionIDs(s, tfNode)
		if err != nil {
			return err
		}
		c, err := tagDefinitionDirectClient()
		if err != nil {
			return err
		}
		var got *core.WebApiTagDefinition
		// EventuallyGone retries until the check returns nil: the list can lag a write by a moment.
		if err := testutils.EventuallyGone(func() error {
			var listErr error
			got, listErr = tagDefinitionLive(c, scope, tag)
			if listErr != nil {
				return listErr
			}
			switch {
			case got == nil:
				return fmt.Errorf("tag definition %s is not listed", tag)
			case got.Name == nil || *got.Name != wantName:
				return fmt.Errorf("live tag definition name = %v, want %q", got.Name, wantName)
			case got.Active == nil || *got.Active != wantActive:
				return fmt.Errorf("live tag definition active = %v, want %t", got.Active, wantActive)
			}
			return nil
		}); err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/Tagging/scopes/%s/tags/%s", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), scope, tag)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-tag-definition", url, got)
		return nil
	}
}

func checkTagDefinitionDestroyed(s *terraform.State) error {
	c, err := tagDefinitionDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_tag_definition" {
			continue
		}
		scope, err := uuid.Parse(rs.Primary.Attributes["project_id"])
		if err != nil {
			return err
		}
		tag, err := uuid.Parse(rs.Primary.ID)
		if err != nil {
			return err
		}
		if err := testutils.EventuallyGone(func() error {
			got, listErr := tagDefinitionLive(c, scope, tag)
			if listErr != nil {
				return listErr
			}
			if got != nil {
				return fmt.Errorf("tag definition %s still exists", tag)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func tagDefinitionImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		scope, tag, err := tagDefinitionIDs(s, tfNode)
		if err != nil {
			return "", err
		}
		return scope.String() + "/" + tag.String(), nil
	}
}

// TestAccTagDefinition_basic creates a tag definition in the shared fixture
// project, renames and deactivates it, and imports it.
func TestAccTagDefinition_basic(t *testing.T) {
	projectID := ResolveFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	renamed := name + "-renamed"
	tfNode := "betterado_tag_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTagDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTagDefinition(projectID, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "project_id", projectID),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "active", "true"),
					checkTagDefinitionLive(tfNode, name, true),
				),
			},
			{
				Config: hclTagDefinition(projectID, name),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: hclTagDefinitionWithActive(projectID, renamed, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "active", "false"),
					checkTagDefinitionLive(tfNode, renamed, false),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: tagDefinitionImportID(tfNode),
			},
		},
	})
}

// TestAccTagDefinition_createInactive creates the definition inactive, then activates it.
func TestAccTagDefinition_createInactive(t *testing.T) {
	projectID := ResolveFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_tag_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTagDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTagDefinitionWithActive(projectID, name, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "active", "false"),
					checkTagDefinitionLive(tfNode, name, false),
				),
			},
			{
				Config: hclTagDefinitionWithActive(projectID, name, false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: hclTagDefinitionWithActive(projectID, name, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "active", "true"),
					checkTagDefinitionLive(tfNode, name, true),
				),
			},
		},
	})
}
