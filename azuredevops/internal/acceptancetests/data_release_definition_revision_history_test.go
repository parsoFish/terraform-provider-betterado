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
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccDataReleaseDefinitionRevision_Basic creates a minimal release definition
// and reads back a specific revision via data.betterado_release_definition_revision.
// Verifies that json_content is non-empty and that a re-plan produces no diff.
func TestAccDataReleaseDefinitionRevision_Basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := SharedReleaseFixture(t)
	tfDataNode := "data.betterado_release_definition_revision.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionRevision(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfDataNode, "json_content"),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDefinitionRevision(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataReleaseDefinitionHistory_Basic creates a minimal release definition
// and reads the full revision history via data.betterado_release_definition_history.
// Verifies the first revision carries the api-version and the identity (id and unique
// name) of the user who made the change, and that a re-plan produces no diff.
func TestAccDataReleaseDefinitionHistory_Basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := SharedReleaseFixture(t)
	tfDataNode := "data.betterado_release_definition_history.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionHistoryDefinitionGone,
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionHistory(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					// At least one revision entry must exist after creation.
					resource.TestCheckResourceAttrSet(tfDataNode, "revisions.#"),
					resource.TestCheckResourceAttrSet(tfDataNode, "revisions.0.revision"),
					resource.TestCheckResourceAttrSet(tfDataNode, "revisions.0.api_version"),
					resource.TestCheckResourceAttrSet(tfDataNode, "revisions.0.changed_by"),
					resource.TestCheckResourceAttrSet(tfDataNode, "revisions.0.changed_by_id"),
					resource.TestCheckResourceAttrSet(tfDataNode, "revisions.0.changed_by_unique_name"),
					checkReleaseDefinitionHistoryMatchesAPI(tfDataNode),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDefinitionHistory(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkReleaseDefinitionHistoryMatchesAPI compares the first revision the data source
// reports with the revision the service returns for the definition.
func checkReleaseDefinitionHistoryMatchesAPI(tfDataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := ds.Primary.Attributes["project_id"]
		defID, err := strconv.Atoi(ds.Primary.Attributes["release_definition_id"])
		if err != nil {
			return fmt.Errorf("release_definition_id: %w", err)
		}
		revisions, err := clients.ReleaseClient.GetReleaseDefinitionHistory(context.Background(), releaseapi.GetReleaseDefinitionHistoryArgs{
			Project:      &projectID,
			DefinitionId: &defID,
		})
		if err != nil {
			return err
		}
		if revisions == nil || len(*revisions) == 0 {
			return fmt.Errorf("the API reports no revision for definition %d", defID)
		}
		first := (*revisions)[0]
		if first.ChangedBy == nil || first.ChangedBy.Id == nil || first.ChangedBy.UniqueName == nil || first.ApiVersion == nil {
			return fmt.Errorf("the API revision lacks changedBy id, unique name or apiVersion: %+v", first)
		}
		for attr, want := range map[string]string{
			"revisions.0.changed_by_id":          *first.ChangedBy.Id,
			"revisions.0.changed_by_unique_name": *first.ChangedBy.UniqueName,
			"revisions.0.api_version":            *first.ApiVersion,
		} {
			if got := ds.Primary.Attributes[attr]; got != want {
				return fmt.Errorf("%s = %q, the API says %q", attr, got, want)
			}
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d/revisions?api-version=7.1", strings.Replace(orgURL, "//dev.azure.com", "//vsrm.dev.azure.com", 1), projectID, defID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-definition-history", url, revisions)
		return nil
	}
}

// checkReleaseDefinitionHistoryDefinitionGone asserts the release definition behind the data
// source has been deleted. The service can still answer for a few seconds, and answers an
// empty body for a deleted definition in places, so the check asserts on the object.
func checkReleaseDefinitionHistoryDefinitionGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_definition" {
			continue
		}
		defID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			def, err := clients.ReleaseClient.GetReleaseDefinition(context.Background(), releaseapi.GetReleaseDefinitionArgs{Project: &projectID, DefinitionId: &defID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if def == nil || def.Id == nil {
				return nil // an empty body is the deleted definition
			}
			return fmt.Errorf("release definition %d still exists after destroy", defID)
		}); err != nil {
			return err
		}
	}
	return nil
}

func hclDataReleaseDefinitionRevision(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
%s

data "betterado_release_definition_revision" "test" {
  project_id            = betterado_release_definition.test.project_id
  release_definition_id = tonumber(betterado_release_definition.test.id)
  revision              = betterado_release_definition.test.revision
}
`, hclReleaseDefinitionBasic(name, fixture))
}

func hclDataReleaseDefinitionHistory(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
%s

data "betterado_release_definition_history" "test" {
  project_id            = betterado_release_definition.test.project_id
  release_definition_id = tonumber(betterado_release_definition.test.id)
}
`, hclReleaseDefinitionBasic(name, fixture))
}
