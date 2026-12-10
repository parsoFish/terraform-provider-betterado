//go:build (all || resource_workitemtrackingprocess_behavior) && !exclude_resource_workitemtrackingprocess_behavior

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const behaviorAccParent = "System.PortfolioBacklogBehavior"

const (
	// behaviorAccReadLagTimeout bounds the wait for the service to serve a behavior it has just created.
	behaviorAccReadLagTimeout  = 2 * time.Minute
	behaviorAccReadLagInterval = 2 * time.Second
	// behaviorAccNotServedCode is the service's answer for a behavior its replica does not hold yet.
	behaviorAccNotServedCode = "VS403192"
)

// behaviorAccNotYetServed reports the service answering that the behavior does not exist.
func behaviorAccNotYetServed(err error) bool {
	return utils.ResponseWasNotFound(err) || strings.Contains(err.Error(), behaviorAccNotServedCode)
}

func TestAccWorkitemtrackingprocessBehavior_Basic(t *testing.T) {
	processName := testutils.GenerateResourceName()
	behaviorName := testutils.GenerateWorkItemTypeName()
	renamed := behaviorName + "renamed"
	tfNode := "betterado_workitemtrackingprocess_behavior.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             behaviorAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: behaviorAccConfig(processName, behaviorName, "#ff8800", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "name", behaviorName),
					resource.TestCheckResourceAttr(tfNode, "color", "#ff8800"),
					resource.TestCheckResourceAttr(tfNode, "inherits_behavior_ref_name", behaviorAccParent),
					resource.TestCheckResourceAttr(tfNode, "customization", "custom"),
					resource.TestCheckResourceAttrSet(tfNode, "reference_name"),
					resource.TestCheckResourceAttrSet(tfNode, "rank"),
					resource.TestCheckResourceAttr(tfNode, "fields.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "fields.0.name", "Stack Rank"),
					resource.TestCheckResourceAttr(tfNode, "fields.0.reference_name", "Microsoft.VSTS.Common.StackRank"),
					behaviorAccCaptureEvidence(tfNode),
					behaviorAccCheckRemote(tfNode, behaviorName, "FF8800"),
				),
			},
			{
				Config:             behaviorAccConfig(processName, behaviorName, "#ff8800", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: behaviorAccConfig(processName, renamed, "112233", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "color", "112233"),
					behaviorAccCheckRemote(tfNode, renamed, "112233"),
				),
			},
			{
				Config:             behaviorAccConfig(processName, renamed, "112233", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// A behavior created with an explicit reference name and no colour: the
// reference name is kept, the colour is whatever the service defaults to.
func TestAccWorkitemtrackingprocessBehavior_ReferenceName(t *testing.T) {
	processName := testutils.GenerateResourceName()
	behaviorName := testutils.GenerateWorkItemTypeName()
	refName := "Custom.Behavior" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	tfNode := "betterado_workitemtrackingprocess_behavior.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             behaviorAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: behaviorAccConfig(processName, behaviorName, "", refName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "reference_name", refName),
					resource.TestCheckResourceAttrSet(tfNode, "color"),
				),
			},
			{
				Config:             behaviorAccConfig(processName, behaviorName, "", refName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func behaviorAccConfig(processName, behaviorName, color, refName string) string {
	extra := ""
	if color != "" {
		extra += fmt.Sprintf("color = \"%s\"\n", color)
	}
	if refName != "" {
		extra += fmt.Sprintf("reference_name = \"%s\"\n", refName)
	}
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_behavior" "test" {
  process_id                 = betterado_workitemtrackingprocess_process.test.id
  name                       = "%s"
  inherits_behavior_ref_name = "%s"
  %s
}
`, process(processName), behaviorName, behaviorAccParent, extra)
}

func behaviorAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// behaviorAccCheckRemote reads the behavior back from the service and compares
// the name and colour with what the test expects.
func behaviorAccCheckRemote(tfNode, name, color string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		processID, err := uuid.Parse(res.Primary.Attributes["process_id"])
		if err != nil {
			return err
		}
		agg, err := behaviorAccClient()
		if err != nil {
			return err
		}
		ref := res.Primary.Attributes["reference_name"]
		// The service is eventually consistent after a write: wait for it to show the change.
		return testutils.EventuallyGone(func() error {
			got, err := agg.WorkItemTrackingProcessClient.GetProcessBehavior(context.Background(), workitemtrackingprocess.GetProcessBehaviorArgs{
				ProcessId: &processID, BehaviorRefName: &ref,
			})
			if err != nil {
				return err
			}
			if got.Name == nil || *got.Name != name {
				return fmt.Errorf("remote behavior name = %v, want %q", behaviorAccStr(got.Name), name)
			}
			if got.Color == nil || !strings.EqualFold(*got.Color, color) {
				return fmt.Errorf("remote behavior colour = %v, want %q", behaviorAccStr(got.Color), color)
			}
			return nil
		})
	}
}

func behaviorAccCaptureEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		processID, err := uuid.Parse(res.Primary.Attributes["process_id"])
		if err != nil {
			return err
		}
		agg, err := behaviorAccClient()
		if err != nil {
			return err
		}
		ref := res.Primary.Attributes["reference_name"]
		// The provider built its state from the create's own response, and the data sources in the same apply
		// read the behavior. This direct read is the test's own and goes to whichever replica answers: for a
		// moment after the create the service can still answer VS403192 "behavior does not exist". Wait for it,
		// bounded; any other error is final.
		apiResponse, err := retry.UntilValue(context.Background(), retry.Options{
			What:      fmt.Sprintf("the service to serve the behavior %s it created", ref),
			Timeout:   behaviorAccReadLagTimeout,
			Interval:  behaviorAccReadLagInterval,
			Retryable: behaviorAccNotYetServed,
		}, func(ctx context.Context) (*workitemtrackingprocess.ProcessBehavior, bool, error) {
			got, err := agg.WorkItemTrackingProcessClient.GetProcessBehavior(ctx, workitemtrackingprocess.GetProcessBehaviorArgs{
				ProcessId: &processID, BehaviorRefName: &ref,
			})
			return got, err == nil, err
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/behaviors/%s?api-version=7.1-preview.2", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), processID, ref)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-behavior", url, apiResponse)
		return nil
	}
}

// behaviorAccCheckDestroyed asserts the service no longer has the behavior: a
// 404 for the behavior, or for its process, counts as gone.
func behaviorAccCheckDestroyed(s *terraform.State) error {
	agg, err := behaviorAccClient()
	if err != nil {
		return fmt.Errorf("behaviorAccCheckDestroyed: building client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitemtrackingprocess_behavior" {
			continue
		}
		processID, err := uuid.Parse(res.Primary.Attributes["process_id"])
		if err != nil {
			return err
		}
		ref := res.Primary.Attributes["reference_name"]
		err = testutils.EventuallyGone(func() error {
			_, getErr := agg.WorkItemTrackingProcessClient.GetProcessBehavior(context.Background(), workitemtrackingprocess.GetProcessBehaviorArgs{
				ProcessId: &processID, BehaviorRefName: &ref,
			})
			if getErr == nil {
				return fmt.Errorf("behavior %s of process %s should not exist", ref, processID)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return getErr
		})
		if err != nil {
			return err
		}
	}
	return testutils.CheckProcessDestroyed(s)
}

// behaviorAccStr renders an optional API string for an error message.
func behaviorAccStr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
