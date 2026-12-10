//go:build (all || resource_release_folder) && !exclude_resource_release_folder

package acceptancetests

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// releaseFolderTimestampPattern matches the RFC 3339 UTC timestamps the folder exposes.
var releaseFolderTimestampPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z$`)

// TestAccReleaseFolderFramework exercises betterado_release_folder end to end:
//
//  1. apply — creates the folder and asserts every attribute by read-back,
//     including the server-computed created_by / created_on
//  2. idempotency — re-plan produces no diff
//  3. update — changes the description (and force_destroy); the folder's
//     last_changed_by / last_changed_date, empty until now, are set by the service
//  4. idempotency again, then import by "<project_id>/<path>" with state verified
//  5. destroy — CheckDestroy asks the API for the exact folder path
//
// Live evidence is captured during the read-back step via CaptureLiveEvidence.
// It uses the shared fixture project so no project is created or leased.
func TestAccReleaseFolderFramework(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_release_folder.fw_test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseFolderFrameworkDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create + assert read-back + capture evidence
			{
				Config: hclReleaseFolderFramework(name, fixture.ProjectID, "Acceptance test framework folder", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "path", `\AccTestFW-`+name),
					resource.TestCheckResourceAttr(tfNode, "description", "Acceptance test framework folder"),
					resource.TestCheckResourceAttr(tfNode, "force_destroy", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestMatchResourceAttr(tfNode, "created_on", releaseFolderTimestampPattern),
					captureReleaseFolderFrameworkEvidence(tfNode),
				),
			},
			// Step 2: idempotency — no perpetual diff
			{
				Config:             hclReleaseFolderFramework(name, fixture.ProjectID, "Acceptance test framework folder", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: update the description (and opt in to force_destroy); the
			// last-changed pair is filled in by the service.
			{
				Config: hclReleaseFolderFramework(name, fixture.ProjectID, "Acceptance test framework folder, updated", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "Acceptance test framework folder, updated"),
					resource.TestCheckResourceAttr(tfNode, "force_destroy", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfNode, "last_changed_by"),
					resource.TestMatchResourceAttr(tfNode, "last_changed_date", releaseFolderTimestampPattern),
				),
			},
			// Step 4: idempotency after the update
			{
				Config:             hclReleaseFolderFramework(name, fixture.ProjectID, "Acceptance test framework folder, updated", true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 5: import by "<project_id>/<path>"; force_destroy is configuration only.
			{
				ResourceName:            tfNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_destroy"},
			},
		},
	})
}

// TestAccReleaseFolder_withDefinitionInside creates a release definition inside
// a folder that keeps force_destroy at its default (false). Terraform destroys
// the definition first, so the delete guard finds the folder empty and the
// destroy completes.
func TestAccReleaseFolder_withDefinitionInside(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_release_folder.guard"
	defNode := "betterado_release_definition.guard"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseFolderFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseFolderWithDefinition(name, fixture.ProjectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "force_destroy", "false"),
					resource.TestCheckResourceAttrPair(defNode, "path", tfNode, "path"),
				),
			},
			{
				Config:             hclReleaseFolderWithDefinition(name, fixture.ProjectID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclReleaseFolderFramework(name, projectID, description string, forceDestroy bool) string {
	return fmt.Sprintf(`
resource "betterado_release_folder" "fw_test" {
  project_id    = %[2]q
  path          = "\\AccTestFW-%[1]s"
  description   = %[3]q
  force_destroy = %[4]t
}
`, name, projectID, description, forceDestroy)
}

func hclReleaseFolderWithDefinition(name, projectID string) string {
	return fmt.Sprintf(`
resource "betterado_release_folder" "guard" {
  project_id  = %[2]q
  path        = "\\AccTestGuard-%[1]s"
  description = "Folder holding a release definition"
}

resource "betterado_release_definition" "guard" {
  name       = "test-acc-guard-%[1]s"
  project_id = %[2]q
  path       = betterado_release_folder.guard.path

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, projectID)
}

// releaseFolderAccExists asks the API whether a folder exists at exactly path.
// GetFolders is a prefix query that answers 200 with an empty list for a missing
// folder, so a listing that holds only other paths means the folder is gone.
func releaseFolderAccExists(projectID, path string) (bool, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return false, fmt.Errorf("build client: %w", err)
	}
	folders, err := clients.ReleaseClient.GetFolders(context.Background(),
		releaseapi.GetFoldersArgs{Project: &projectID, Path: &path})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return false, nil
		}
		return false, err
	}
	if folders == nil {
		return false, nil
	}
	for _, f := range *folders {
		if f.Path != nil && strings.EqualFold(strings.TrimRight(*f.Path, `\`), strings.TrimRight(path, `\`)) {
			return true, nil
		}
	}
	return false, nil
}

func checkReleaseFolderFrameworkDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_folder" {
			continue
		}
		path := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			exists, err := releaseFolderAccExists(projectID, path)
			if err != nil {
				return fmt.Errorf("looking up release folder %q: %w", path, err)
			}
			if exists {
				return fmt.Errorf("release folder %q still exists after destroy", path)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// captureReleaseFolderFrameworkEvidence performs a real live API GET of the
// created release folder and persists the response as forge demo live-evidence.
// Best-effort: a capture failure never fails the test.
func captureReleaseFolderFrameworkEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		path := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return nil // best-effort; do not fail the test on evidence capture
		}
		folders, err := clients.ReleaseClient.GetFolders(context.Background(),
			releaseapi.GetFoldersArgs{Project: &projectID, Path: &path})
		if err != nil || folders == nil || len(*folders) == 0 {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrmHost := strings.Replace(orgURL, "dev.azure.com", "vsrm.dev.azure.com", 1)
		encodedPath := url.PathEscape(path)
		apiURL := fmt.Sprintf("%s/%s/_apis/release/folders%s?api-version=7.1",
			vsrmHost, projectID, encodedPath)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-release_folder", apiURL, (*folders)[0])
		return nil
	}
}
