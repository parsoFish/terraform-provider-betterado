//go:build (all || resource_workitemtrackingprocess_process) && !exclude_resource_workitemtrackingprocess_process

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessProcess_Basic(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_process.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: process(processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", processName),
					resource.TestCheckResourceAttrSet(tfNode, "reference_name"),
					resource.TestCheckResourceAttr(tfNode, "is_default", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "customization_type"),
					resource.TestCheckResourceAttr(tfNode, "parent_process_type_id", "adcc42ab-9882-485e-a3ed-7678f01f66bc"),
					// A fresh process is used by no project.
					resource.TestCheckResourceAttr(tfNode, "projects.#", "0"),
				),
			},
			{
				Config:             process(processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getProcessStateIdFunc(tfNode),
			},
		},
	})
}

// TestAccWorkitemtrackingprocessProcess_Projects proves projects lists the
// projects that adopt the process after it was created: the project is created
// from the process, so the list is only populated by the refresh that follows.
func TestAccWorkitemtrackingprocessProcess_Projects(t *testing.T) {
	// This test proves real creation of a project from a custom process, which the
	// project pool cannot lease; it runs with the pool off, in an organisation that is
	// not the live one.
	testutils.SkipIfProjectPoolCannotServe(t, "a project made from a custom work item process")

	processName := testutils.GenerateResourceName()
	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_process.test"
	config := processWithProject(processName, projectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				if err := testutils.CheckProjectDestroyed(s); err != nil {
					return err
				}
				return testutils.CheckProcessDestroyed(s)
			})
		},
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("betterado_project.test", "work_item_template", processName),
					resource.TestCheckResourceAttr(tfNode, "name", processName),
				),
			},
			{
				// Refresh: the process now reports the project that adopted it.
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "projects.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "projects.0.name", projectName),
					resource.TestCheckResourceAttrPair(tfNode, "projects.0.id", "betterado_project.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "projects.0.url"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getProcessStateIdFunc(tfNode),
			},
		},
	})
}

func processWithProject(processName, projectName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_project" "test" {
  name               = "%s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = betterado_workitemtrackingprocess_process.test.name
}
`, process(processName), projectName)
}

func TestAccWorkitemtrackingprocessProcess_CreateDisabled(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_process.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: disabledProcess(processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", processName),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "false"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getProcessStateIdFunc(tfNode),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessProcess_CreateAndUpdate(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_process.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: process(processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", processName),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getProcessStateIdFunc(tfNode),
			},
			{
				Config: disabledProcess(processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "projects.#", "0"),
				),
			},
			{
				Config:             disabledProcess(processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getProcessStateIdFunc(tfNode),
			},
		},
	})
}

// process() and disabledProcess() are defined in workitemtrackingprocess_shared_test.go
// (no build tag) so they are available to all workitemtrackingprocess acceptance tests.

func getProcessStateIdFunc(tfNode string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		res := state.RootModule().Resources[tfNode]
		return res.Primary.Attributes["id"], nil
	}
}

// agileSystemProcessTypeId is defined in workitemtrackingprocess_shared_test.go
// so it is available to all workitemtrackingprocess acceptance tests regardless of build tags.
