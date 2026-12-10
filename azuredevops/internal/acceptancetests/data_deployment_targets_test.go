//go:build (all || data_deployment_targets) && !exclude_data_deployment_targets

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// deploymentTargetsGroupIDEnv names a deployment group of the shared fixture
// project that already holds a registered target (self-hosted agent software
// is needed to register one; the API has no create call for a target).
const deploymentTargetsGroupIDEnv = "AZDO_TEST_DEPLOYMENT_TARGET_GROUP_ID"

// deploymentTargetsRequireClassicPipelines skips the test when classic
// deployment pipelines cannot be created in the shared project. It creates and
// removes a throwaway deployment group and changes no project setting.
func deploymentTargetsRequireClassicPipelines(t *testing.T) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building direct client: %v", err)
	}
	canaryName := testutils.GenerateResourceName()
	canary, err := clients.TaskAgentClient.AddDeploymentGroup(context.Background(), taskagent.AddDeploymentGroupArgs{
		Project:         converter.String(SharedFixtureProjectName),
		DeploymentGroup: &taskagent.DeploymentGroupCreateParameter{Name: &canaryName},
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "classic pipelines are disabled") {
			t.Skip("org policy blocks classic deployment pipelines in the shared project")
		}
		t.Fatalf("canary deployment group: %v", err)
	}
	if canary != nil && canary.Id != nil {
		if err := clients.TaskAgentClient.DeleteDeploymentGroup(context.Background(), taskagent.DeleteDeploymentGroupArgs{
			Project:           converter.String(SharedFixtureProjectName),
			DeploymentGroupId: canary.Id,
		}); err != nil {
			t.Logf("deleting canary deployment group %d: %v", *canary.Id, err)
		}
	}
}

func checkDeploymentTargetsGroupDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_deployment_group" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("deployment group ID %q is not a number: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, getErr := clients.TaskAgentClient.GetDeploymentGroup(context.Background(), taskagent.GetDeploymentGroupArgs{
				Project: &projectID, DeploymentGroupId: &id,
			})
			if getErr == nil {
				return fmt.Errorf("deployment group %d still exists", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkDeploymentTargetsEvidence records the live GET behind the data source.
func checkDeploymentTargetsEvidence(groupNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[groupNode]
		if !ok {
			return nil
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return nil //nolint:nilerr // best-effort: evidence capture never fails a test
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		targets, err := clients.TaskAgentClient.GetDeploymentTargets(context.Background(), taskagent.GetDeploymentTargetsArgs{
			Project: &projectID, DeploymentGroupId: &id,
		})
		if err != nil || targets == nil {
			return nil //nolint:nilerr // best-effort
		}
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/deploymentgroups/%d/targets?api-version=7.1-preview.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-data-deployment-targets", url, targets)
		return nil
	}
}

// TestAccDeploymentTargetsDataSource_emptyGroupWithFilters lists the targets of a
// fresh deployment group (none) with every filter set: the service must accept
// the query and the data source must round-trip the filters it was given.
func TestAccDeploymentTargetsDataSource_emptyGroupWithFilters(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	groupNode := "betterado_deployment_group.test"
	dataNode := "data.betterado_deployment_targets.test"
	config := hclDeploymentTargetsEmptyGroup(groupName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			deploymentTargetsRequireClassicPipelines(t)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDeploymentTargetsGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "deployment_group_id", groupNode, "id"),
					resource.TestCheckResourceAttrPair(dataNode, "project_id", groupNode, "project_id"),
					resource.TestCheckResourceAttrSet(dataNode, "id"),
					resource.TestCheckResourceAttr(dataNode, "targets.#", "0"),
					resource.TestCheckResourceAttr(dataNode, "name", "web-*"),
					resource.TestCheckResourceAttr(dataNode, "partial_name_match", "true"),
					resource.TestCheckResourceAttr(dataNode, "agent_status", "online"),
					resource.TestCheckResourceAttr(dataNode, "agent_job_result", "neverDeployed"),
					resource.TestCheckResourceAttr(dataNode, "enabled", "true"),
					resource.TestCheckResourceAttr(dataNode, "expand", "capabilities"),
					resource.TestCheckResourceAttr(dataNode, "tags.#", "2"),
					resource.TestCheckResourceAttr(dataNode, "property_filters.#", "1"),
					checkDeploymentTargetsEvidence(groupNode),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// deploymentTargetsAbsentGroupID is a deployment group ID no project holds: the
// service answers a target query for it with an empty list, not an error, so the
// data source's request and response handling run live without a group (creating
// one needs classic deployment pipelines, which a project or the organisation may
// disallow).
const deploymentTargetsAbsentGroupID = 2147000000

// TestAccDeploymentTargetsDataSource_absentGroup runs the data source with every
// filter set against a group ID the service holds no targets for.
func TestAccDeploymentTargetsDataSource_absentGroup(t *testing.T) {
	dataNode := "data.betterado_deployment_targets.test"
	config := hclDeploymentTargetsAbsentGroup()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataNode, "deployment_group_id", strconv.Itoa(deploymentTargetsAbsentGroupID)),
					resource.TestCheckResourceAttrSet(dataNode, "id"),
					resource.TestCheckResourceAttr(dataNode, "targets.#", "0"),
					resource.TestCheckResourceAttr(dataNode, "name", "web-*"),
					resource.TestCheckResourceAttr(dataNode, "partial_name_match", "true"),
					resource.TestCheckResourceAttr(dataNode, "agent_status", "online"),
					resource.TestCheckResourceAttr(dataNode, "agent_job_result", "neverDeployed"),
					resource.TestCheckResourceAttr(dataNode, "enabled", "true"),
					resource.TestCheckResourceAttr(dataNode, "expand", "capabilities"),
					resource.TestCheckResourceAttr(dataNode, "tags.#", "2"),
					resource.TestCheckResourceAttr(dataNode, "property_filters.#", "1"),
					checkDeploymentTargetsAbsentGroupEvidence(),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDeploymentTargetsDataSource_registeredTarget reads a group that holds a
// registered target. Registering one needs agent software on a host, so the
// test runs only when AZDO_TEST_DEPLOYMENT_TARGET_GROUP_ID names such a group.
func TestAccDeploymentTargetsDataSource_registeredTarget(t *testing.T) {
	groupID := os.Getenv(deploymentTargetsGroupIDEnv)
	if groupID == "" {
		t.Skip("Skip test due to " + deploymentTargetsGroupIDEnv + " not set")
	}
	dataNode := "data.betterado_deployment_targets.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDeploymentTargetsRegistered(groupID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(dataNode, "targets.0.id"),
					resource.TestCheckResourceAttrSet(dataNode, "targets.0.name"),
					resource.TestCheckResourceAttrSet(dataNode, "targets.0.status"),
					resource.TestCheckResourceAttrSet(dataNode, "targets.0.agent_id"),
				),
			},
			{
				Config:             hclDeploymentTargetsRegistered(groupID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDeploymentTargetsEmptyGroup(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_deployment_group" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

data "betterado_deployment_targets" "test" {
  project_id          = data.betterado_project.fixture.id
  deployment_group_id = betterado_deployment_group.test.id
  name                = "web-*"
  partial_name_match  = true
  agent_status        = "online"
  agent_job_result    = "neverDeployed"
  enabled             = true
  expand              = "capabilities"
  tags                = ["web", "prod"]
  property_filters    = ["Role"]
}
`, groupName, SharedFixtureProjectName)
}

func hclDeploymentTargetsRegistered(groupID string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

data "betterado_deployment_targets" "test" {
  project_id          = data.betterado_project.fixture.id
  deployment_group_id = %[1]s
}
`, groupID, SharedFixtureProjectName)
}

func hclDeploymentTargetsAbsentGroup() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

data "betterado_deployment_targets" "test" {
  project_id          = data.betterado_project.fixture.id
  deployment_group_id = %[1]d
  name                = "web-*"
  partial_name_match  = true
  agent_status        = "online"
  agent_job_result    = "neverDeployed"
  enabled             = true
  expand              = "capabilities"
  tags                = ["web", "prod"]
  property_filters    = ["Role"]
}
`, deploymentTargetsAbsentGroupID, SharedFixtureProjectName)
}

// checkDeploymentTargetsAbsentGroupEvidence records the live GET behind the data source.
func checkDeploymentTargetsAbsentGroupEvidence() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort: evidence capture never fails a test
		}
		project := SharedFixtureProjectName
		group := deploymentTargetsAbsentGroupID
		targets, err := clients.TaskAgentClient.GetDeploymentTargets(context.Background(), taskagent.GetDeploymentTargetsArgs{
			Project: &project, DeploymentGroupId: &group,
		})
		if err != nil || targets == nil {
			return nil //nolint:nilerr // best-effort
		}
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/deploymentgroups/%d/targets?api-version=7.1-preview.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), project, group)
		_ = testutils.CaptureLiveEvidence("acceptance-data-deployment-targets", url, targets)
		return nil
	}
}
