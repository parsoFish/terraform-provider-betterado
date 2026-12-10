//go:build (all || resource_agent_pool_maintenance_definition || data_agent_pool_maintenance_definition) && !exclude_resource_agent_pool_maintenance_definition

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/poolmaintenance"
)

func TestAccAgentPoolMaintenanceDefinition_basic(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool_maintenance_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolMaintenanceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAgentPoolMaintenanceDefinition(poolName, agentPoolMaintenanceFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "pool_id", "betterado_agent_pool.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "definition_id"),
					resource.TestCheckResourceAttrSet(tfNode, "schedule_job_id"),
					resource.TestCheckResourceAttr(tfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "job_timeout_in_minutes", "45"),
					resource.TestCheckResourceAttr(tfNode, "max_concurrent_agents_percentage", "25"),
					resource.TestCheckResourceAttr(tfNode, "working_directory_expiration_in_days", "7"),
					resource.TestCheckResourceAttr(tfNode, "number_of_history_records_to_keep", "5"),
					resource.TestCheckResourceAttr(tfNode, "days_to_build.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "days_to_build.*", "monday"),
					resource.TestCheckTypeSetElemAttr(tfNode, "days_to_build.*", "friday"),
					resource.TestCheckResourceAttr(tfNode, "start_hours", "3"),
					resource.TestCheckResourceAttr(tfNode, "start_minutes", "30"),
					resource.TestCheckResourceAttr(tfNode, "time_zone_id", "UTC"),
					checkAgentPoolMaintenanceDefinitionAPI(tfNode, agentPoolMaintenanceFirst),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:   hclAgentPoolMaintenanceDefinition(poolName, agentPoolMaintenanceFirst),
				PlanOnly: true,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Every writable attribute changes.
			{
				Config: hclAgentPoolMaintenanceDefinition(poolName, agentPoolMaintenanceSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "job_timeout_in_minutes", "90"),
					resource.TestCheckResourceAttr(tfNode, "max_concurrent_agents_percentage", "50"),
					resource.TestCheckResourceAttr(tfNode, "working_directory_expiration_in_days", "14"),
					resource.TestCheckResourceAttr(tfNode, "number_of_history_records_to_keep", "8"),
					resource.TestCheckResourceAttr(tfNode, "days_to_build.#", "3"),
					resource.TestCheckTypeSetElemAttr(tfNode, "days_to_build.*", "tuesday"),
					resource.TestCheckTypeSetElemAttr(tfNode, "days_to_build.*", "thursday"),
					resource.TestCheckTypeSetElemAttr(tfNode, "days_to_build.*", "sunday"),
					resource.TestCheckResourceAttr(tfNode, "start_hours", "22"),
					resource.TestCheckResourceAttr(tfNode, "start_minutes", "15"),
					resource.TestCheckResourceAttr(tfNode, "time_zone_id", "Pacific Standard Time"),
					checkAgentPoolMaintenanceDefinitionAPI(tfNode, agentPoolMaintenanceSecond),
				),
			},
			{
				Config:   hclAgentPoolMaintenanceDefinition(poolName, agentPoolMaintenanceSecond),
				PlanOnly: true,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccAgentPoolMaintenanceDefinition_serviceDefaults sets only the pool: the
// service fills every other attribute (time_zone_id stays unset: the service
// does not default it), and the result is stable.
func TestAccAgentPoolMaintenanceDefinition_serviceDefaults(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool_maintenance_definition.test"
	config := fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name = "%s"
}

resource "betterado_agent_pool_maintenance_definition" "test" {
  pool_id = betterado_agent_pool.test.id
}
`, poolName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolMaintenanceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "definition_id"),
					resource.TestCheckResourceAttrSet(tfNode, "enabled"),
					resource.TestCheckResourceAttrSet(tfNode, "job_timeout_in_minutes"),
					resource.TestCheckResourceAttrSet(tfNode, "max_concurrent_agents_percentage"),
					resource.TestCheckResourceAttrSet(tfNode, "working_directory_expiration_in_days"),
					resource.TestCheckResourceAttrSet(tfNode, "number_of_history_records_to_keep"),
					resource.TestCheckResourceAttrSet(tfNode, "days_to_build.#"),
					resource.TestCheckResourceAttrSet(tfNode, "start_hours"),
					resource.TestCheckResourceAttrSet(tfNode, "start_minutes"),
					resource.TestCheckResourceAttrSet(tfNode, "schedule_job_id"),
				),
			},
			{Config: config, PlanOnly: true},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true},
		},
	})
}

// TestAccAgentPoolMaintenanceDefinition_disappears deletes the definition behind
// Terraform's back: the next plan sees it gone and plans to create it again.
func TestAccAgentPoolMaintenanceDefinition_disappears(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_pool_maintenance_definition.test"
	config := hclAgentPoolMaintenanceDefinition(poolName, agentPoolMaintenanceFirst)
	var poolID, definitionID int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolMaintenanceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) (err error) {
					poolID, definitionID, err = agentPoolMaintenanceIDs(s, tfNode)
					return err
				},
			},
			{
				PreConfig: func() {
					clients, err := getDirectClient()
					if err != nil {
						t.Fatalf("building direct client: %v", err)
					}
					if err := clients.PoolMaintenanceClient.DeleteMaintenanceDefinition(context.Background(), poolID, definitionID); err != nil {
						t.Fatalf("deleting definition %d of pool %d: %v", definitionID, poolID, err)
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet(tfNode, "definition_id"),
			},
		},
	})
}

// agentPoolMaintenanceValues is one full set of the attributes the tests set.
type agentPoolMaintenanceValues struct {
	enabled          bool
	jobTimeout       int
	maxConcurrentPct int
	expirationDays   int
	historyToKeep    int
	days             []string
	startHours       int
	startMinutes     int
	timeZone         string
}

var (
	agentPoolMaintenanceFirst = agentPoolMaintenanceValues{
		enabled: true, jobTimeout: 45, maxConcurrentPct: 25, expirationDays: 7, historyToKeep: 5,
		days: []string{"monday", "friday"}, startHours: 3, startMinutes: 30, timeZone: "UTC",
	}
	agentPoolMaintenanceSecond = agentPoolMaintenanceValues{
		enabled: false, jobTimeout: 90, maxConcurrentPct: 50, expirationDays: 14, historyToKeep: 8,
		days: []string{"tuesday", "thursday", "sunday"}, startHours: 22, startMinutes: 15, timeZone: "Pacific Standard Time",
	}
)

func hclAgentPoolMaintenanceDefinition(poolName string, v agentPoolMaintenanceValues) string {
	days := make([]string, 0, len(v.days))
	for _, day := range v.days {
		days = append(days, strconv.Quote(day))
	}
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name = "%s"
}

resource "betterado_agent_pool_maintenance_definition" "test" {
  pool_id                              = betterado_agent_pool.test.id
  enabled                              = %t
  job_timeout_in_minutes               = %d
  max_concurrent_agents_percentage     = %d
  working_directory_expiration_in_days = %d
  number_of_history_records_to_keep    = %d
  days_to_build                        = [%s]
  start_hours                          = %d
  start_minutes                        = %d
  time_zone_id                         = "%s"
}
`, poolName, v.enabled, v.jobTimeout, v.maxConcurrentPct, v.expirationDays, v.historyToKeep,
		strings.Join(days, ", "), v.startHours, v.startMinutes, v.timeZone)
}

// agentPoolMaintenanceIDs reads the pool and definition ids of a resource node.
func agentPoolMaintenanceIDs(s *terraform.State, tfNode string) (poolID, definitionID int, err error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return 0, 0, fmt.Errorf("%s not found in state", tfNode)
	}
	poolID, err = strconv.Atoi(res.Primary.Attributes["pool_id"])
	if err != nil {
		return 0, 0, fmt.Errorf("pool_id %q: %v", res.Primary.Attributes["pool_id"], err)
	}
	definitionID, err = strconv.Atoi(res.Primary.Attributes["definition_id"])
	if err != nil {
		return 0, 0, fmt.Errorf("definition_id %q: %v", res.Primary.Attributes["definition_id"], err)
	}
	return poolID, definitionID, nil
}

// checkAgentPoolMaintenanceDefinitionAPI reads the definition straight from the
// API and compares it with the values the test set.
func checkAgentPoolMaintenanceDefinitionAPI(tfNode string, want agentPoolMaintenanceValues) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		poolID, definitionID, err := agentPoolMaintenanceIDs(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		got, err := clients.PoolMaintenanceClient.GetMaintenanceDefinition(context.Background(), poolID, definitionID)
		if err != nil {
			return fmt.Errorf("reading definition %d of pool %d: %v", definitionID, poolID, err)
		}
		if got.Enabled == nil || *got.Enabled != want.enabled {
			return fmt.Errorf("API enabled = %v, want %v", got.Enabled, want.enabled)
		}
		if got.JobTimeoutInMinutes == nil || *got.JobTimeoutInMinutes != want.jobTimeout {
			return fmt.Errorf("API jobTimeoutInMinutes = %v, want %d", got.JobTimeoutInMinutes, want.jobTimeout)
		}
		if got.MaxConcurrentAgentsPercentage == nil || *got.MaxConcurrentAgentsPercentage != want.maxConcurrentPct {
			return fmt.Errorf("API maxConcurrentAgentsPercentage = %v, want %d", got.MaxConcurrentAgentsPercentage, want.maxConcurrentPct)
		}
		if got.Options == nil || got.Options.WorkingDirectoryExpirationInDays == nil || *got.Options.WorkingDirectoryExpirationInDays != want.expirationDays {
			return fmt.Errorf("API options = %+v, want working directory expiration %d", got.Options, want.expirationDays)
		}
		if got.RetentionPolicy == nil || got.RetentionPolicy.NumberOfHistoryRecordsToKeep == nil || *got.RetentionPolicy.NumberOfHistoryRecordsToKeep != want.historyToKeep {
			return fmt.Errorf("API retentionPolicy = %+v, want %d records", got.RetentionPolicy, want.historyToKeep)
		}
		schedule := got.ScheduleSetting
		if schedule == nil || schedule.DaysToBuild == nil || schedule.StartHours == nil || schedule.StartMinutes == nil || schedule.TimeZoneId == nil {
			return fmt.Errorf("API scheduleSetting is incomplete: %+v", schedule)
		}
		if gotDays := schedule.DaysToBuild.Names(); strings.Join(gotDays, ",") != strings.Join(want.days, ",") {
			return fmt.Errorf("API daysToBuild = %v, want %v", gotDays, want.days)
		}
		if *schedule.StartHours != want.startHours || *schedule.StartMinutes != want.startMinutes {
			return fmt.Errorf("API start = %d:%d, want %d:%d", *schedule.StartHours, *schedule.StartMinutes, want.startHours, want.startMinutes)
		}
		if *schedule.TimeZoneId != want.timeZone {
			return fmt.Errorf("API timeZoneId = %q, want %q", *schedule.TimeZoneId, want.timeZone)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/distributedtask/pools/%d/maintenancedefinitions/%d?api-version=7.1-preview.1", orgURL, poolID, definitionID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-agent-pool-maintenance-definition", url, got)
		return nil
	}
}

// checkAgentPoolMaintenanceDefinitionDestroyed asks the API for every definition
// the test created and fails while one is still served.
func checkAgentPoolMaintenanceDefinitionDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_agent_pool_maintenance_definition" {
			continue
		}
		poolID, poolErr := strconv.Atoi(res.Primary.Attributes["pool_id"])
		definitionID, defErr := strconv.Atoi(res.Primary.Attributes["definition_id"])
		if poolErr != nil || defErr != nil {
			return fmt.Errorf("unreadable ids in state: %v %v", poolErr, defErr)
		}
		err := testutils.EventuallyGone(func() error {
			_, err := clients.PoolMaintenanceClient.GetMaintenanceDefinition(context.Background(), poolID, definitionID)
			if err == nil {
				return fmt.Errorf("maintenance definition %d of pool %d still exists", definitionID, poolID)
			}
			if poolmaintenance.IsNotFound(err) {
				return nil
			}
			return fmt.Errorf("looking up maintenance definition %d of pool %d: %v", definitionID, poolID, err)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
