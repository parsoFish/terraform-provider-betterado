//go:build (all || resource_tfvc_file) && !exclude_resource_tfvc_file

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// tfvcFileProjectEnvVar opts a run in to the TFVC file test. The test needs a project of its own that uses
// TFVC, and an organisation at its project limit cannot create one (the project pool serves Git and Agile only).
const tfvcFileProjectEnvVar = "AZDO_TEST_TFVC_PROJECT_CREATE"

const tfvcFileNode = "betterado_tfvc_file.test"

// TestAccResourceTfvcFile_basic checks a file in, edits it, imports it and destroys it. Changesets are permanent
// history: the test works in a project of its own, and destroying the project is what removes the history.
//
// Requires: AZDO_TEST_TFVC_PROJECT_CREATE=1, an organisation that can still create a TFVC project.
func TestAccResourceTfvcFile_basic(t *testing.T) {
	if os.Getenv(tfvcFileProjectEnvVar) != "1" {
		t.Skip("Skip test: " + tfvcFileProjectEnvVar + " not set (needs a free project slot for a TFVC project)")
	}
	projectName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{tfvcFileProjectEnvVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTfvcFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTfvcFile(projectName, "first", "Add the file"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfvcFileNode, "content", "first"),
					resource.TestCheckResourceAttr(tfvcFileNode, "encoding", "65001"),
					resource.TestCheckResourceAttr(tfvcFileNode, "path", fmt.Sprintf("$/%s/docs/readme.txt", projectName)),
					resource.TestCheckResourceAttrSet(tfvcFileNode, "changeset_id"),
					checkTfvcFileOnTheService("first"),
				),
			},
			{
				Config:             hclTfvcFile(projectName, "first", "Add the file"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTfvcFile(projectName, "second", "Edit the file"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfvcFileNode, "content", "second"),
					checkTfvcFileOnTheService("second"),
				),
			},
			{
				ResourceName:            tfvcFileNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"comment", "overwrite_on_create"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tfvcFileNode]
					if !ok {
						return "", fmt.Errorf("%s not found in the state", tfvcFileNode)
					}
					return res.Primary.ID, nil
				},
			},
		},
	})
}

// tfvcFileOnTheService reads the file from the API, with its text.
func tfvcFileOnTheService(s *terraform.State) (*tfvc.GetItemArgs, error) {
	res, ok := s.RootModule().Resources[tfvcFileNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in the state", tfvcFileNode)
	}
	return &tfvc.GetItemArgs{
		Project:        converter.String(res.Primary.Attributes["project_id"]),
		Path:           converter.String(res.Primary.Attributes["path"]),
		IncludeContent: converter.Bool(true),
	}, nil
}

// checkTfvcFileOnTheService reads the file straight from the API and compares its text.
func checkTfvcFileOnTheService(want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		args, err := tfvcFileOnTheService(s)
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		item, err := clients.TfvcClient.GetItem(context.Background(), *args)
		if err != nil {
			return fmt.Errorf("reading %s: %w", *args.Path, err)
		}
		if item == nil || item.Content == nil || *item.Content != want {
			return fmt.Errorf("the service holds %v for %s, want %q", item, *args.Path, want)
		}
		url := fmt.Sprintf("%s/%s/_apis/tfvc/items?path=%s&includeContent=true&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), *args.Project, *args.Path)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-tfvc_file", url, item)
		return nil
	}
}

// checkTfvcFileDestroyed asks the service for the file after the destroy: it is gone, or deleted, or the project
// that held it is.
func checkTfvcFileDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_tfvc_file" {
			continue
		}
		project, filePath := res.Primary.Attributes["project_id"], res.Primary.Attributes["path"]
		err := testutils.EventuallyGone(func() error {
			item, err := clients.TfvcClient.GetItem(context.Background(), tfvc.GetItemArgs{Project: &project, Path: &filePath})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if item != nil && item.DeletionId != nil && *item.DeletionId > 0 {
				return nil
			}
			return fmt.Errorf("the file %s still exists", filePath)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func hclTfvcFile(projectName, content, comment string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = %[1]q
  version_control    = "Tfvc"
  work_item_template = "Agile"
}

resource "betterado_tfvc_file" "test" {
  project_id = betterado_project.test.id
  path       = "$/${betterado_project.test.name}/docs/readme.txt"
  content    = %[2]q
  comment    = %[3]q
}
`, projectName, content, comment)
}
