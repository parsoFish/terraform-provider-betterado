//go:build (all || resource_workitemtrackingprocess_inherited_workitemtype) && !exclude_resource_workitemtrackingprocess_inherited_workitemtype

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const inheritedWitAcceptanceRefName = "Microsoft.VSTS.WorkItemTypes.Bug"

// TestAccWorkitemtrackingprocessInheritedWorkItemType_Basic customizes the system Bug type of a
// process created in the test: a colour, a description, an icon and the enabled flag, then an
// update, an import, and finally removes the resource and checks the system type is back as it was.
func TestAccWorkitemtrackingprocessInheritedWorkItemType_Basic(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_inherited_workitemtype.test"
	processNode := "betterado_workitemtrackingprocess_process.test"

	var original *workitemtrackingprocess.ProcessWorkItemType

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             witp13CheckDestroyed,
		Steps: []resource.TestStep{
			{
				// The process alone: the inherited type as the service ships it.
				Config: process(processName),
				Check: inheritedWitReadWithAPI(processNode, "", func(_ string, w *workitemtrackingprocess.ProcessWorkItemType) error {
					if w.Customization == nil || *w.Customization != workitemtrackingprocess.CustomizationTypeValues.System {
						return fmt.Errorf("the type is not a system type before customization: %v", w.Customization)
					}
					original = w
					return nil
				}),
			},
			{
				Config: witp13HclInheritedWorkItemType(processName, "#123abc", "Customized by Terraform", "icon_star", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", processNode, "id"),
					resource.TestCheckResourceAttrWith(tfNode, "id", func(v string) error {
						if v == "" || v == inheritedWitAcceptanceRefName {
							return fmt.Errorf("id %q should be the process-specific reference name of the inherited type", v)
						}
						return nil
					}),
					resource.TestCheckResourceAttr(tfNode, "reference_name", inheritedWitAcceptanceRefName),
					resource.TestCheckResourceAttr(tfNode, "name", "Bug"),
					resource.TestCheckResourceAttr(tfNode, "color", "#123abc"),
					resource.TestCheckResourceAttr(tfNode, "description", "Customized by Terraform"),
					resource.TestCheckResourceAttr(tfNode, "icon", "icon_star"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "customization", "inherited"),
					resource.TestCheckResourceAttrSet(tfNode, "url"),
					inheritedWitReadWithAPI(processNode, tfNode, func(processID string, w *workitemtrackingprocess.ProcessWorkItemType) error {
						if w.IsDisabled == nil || !*w.IsDisabled {
							return fmt.Errorf("the API shows the type enabled, want disabled")
						}
						if w.Icon == nil || *w.Icon != "icon_star" {
							return fmt.Errorf("the API shows icon %v, want icon_star", w.Icon)
						}
						if w.Color == nil || !strings.EqualFold(*w.Color, "123abc") {
							return fmt.Errorf("the API shows color %v, want 123abc", w.Color)
						}
						_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-inherited-workitemtype",
							fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s?api-version=7.1",
								strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), processID, inheritedWitStrDeref(w.ReferenceName)), w)
						return nil
					}),
				),
			},
			{
				Config:             witp13HclInheritedWorkItemType(processName, "#123abc", "Customized by Terraform", "icon_star", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: witp13HclInheritedWorkItemType(processName, "#abc123", "Updated by Terraform", "icon_crown", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "color", "#abc123"),
					resource.TestCheckResourceAttr(tfNode, "description", "Updated by Terraform"),
					resource.TestCheckResourceAttr(tfNode, "icon", "icon_crown"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "customization", "inherited"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("%s not found in state", tfNode)
					}
					return fmt.Sprintf("%s/%s", res.Primary.Attributes["process_id"], res.Primary.ID), nil
				},
			},
			{
				// The resource removed from the configuration: the type is restored, not deleted.
				Config: process(processName),
				Check: inheritedWitReadWithAPI(processNode, "", func(_ string, w *workitemtrackingprocess.ProcessWorkItemType) error {
					if original == nil {
						return fmt.Errorf("no original values were recorded")
					}
					if w.Customization == nil || *w.Customization != workitemtrackingprocess.CustomizationTypeValues.System {
						return fmt.Errorf("the type is %v after the resource was removed, want system", w.Customization)
					}
					if !strings.EqualFold(inheritedWitStrDeref(w.Color), inheritedWitStrDeref(original.Color)) ||
						inheritedWitStrDeref(w.Icon) != inheritedWitStrDeref(original.Icon) ||
						inheritedWitStrDeref(w.Description) != inheritedWitStrDeref(original.Description) ||
						(w.IsDisabled != nil && *w.IsDisabled) {
						return fmt.Errorf("work item type not restored: color %s icon %s disabled %v description %q, want color %s icon %s description %q",
							inheritedWitStrDeref(w.Color), inheritedWitStrDeref(w.Icon), w.IsDisabled, inheritedWitStrDeref(w.Description),
							inheritedWitStrDeref(original.Color), inheritedWitStrDeref(original.Icon), inheritedWitStrDeref(original.Description))
					}
					return nil
				}),
			},
		},
	})
}

// inheritedWitReadWithAPI reads a Bug type of the process behind processNode straight from the API,
// retrying while the service has not caught up, and hands it to inspect: the type named by the
// `id` of resourceNode, or the system type when resourceNode is empty.
func inheritedWitReadWithAPI(processNode, resourceNode string, inspect func(processID string, w *workitemtrackingprocess.ProcessWorkItemType) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[processNode]
		if !ok {
			return fmt.Errorf("%s not found in state", processNode)
		}
		refName := inheritedWitAcceptanceRefName
		if resourceNode != "" {
			customized, ok := s.RootModule().Resources[resourceNode]
			if !ok {
				return fmt.Errorf("%s not found in state", resourceNode)
			}
			refName = customized.Primary.ID
		}
		c, err := witp13Client()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			wit, err := c.WorkItemTrackingProcessClient.GetProcessWorkItemType(context.Background(), workitemtrackingprocess.GetProcessWorkItemTypeArgs{
				ProcessId:  converter.UUID(res.Primary.ID),
				WitRefName: converter.String(refName),
			})
			if err != nil {
				return err
			}
			return inspect(res.Primary.ID, wit)
		})
	}
}

func inheritedWitStrDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func witp13HclInheritedWorkItemType(processName, color, description, icon string, enabled bool) string {
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_inherited_workitemtype" "test" {
  process_id     = betterado_workitemtrackingprocess_process.test.id
  reference_name = "%s"
  color          = "%s"
  description    = "%s"
  icon           = "%s"
  is_enabled     = %t
}
`, process(processName), inheritedWitAcceptanceRefName, color, description, icon, enabled)
}
