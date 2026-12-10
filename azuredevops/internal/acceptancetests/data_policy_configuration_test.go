//go:build (all || data_policy_configuration) && !exclude_data_policy_configuration

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	policyConfigurationAccResource = "betterado_repository_policy_secrets_scanning.test"
	policyConfigurationAccTypeName = "Secrets scanning restriction"
)

// policyConfigurationAccFixture is a secrets scanning policy on a new repository of the shared
// fixture project, with the given enabled flag.
func policyConfigurationAccFixture(projectID, repoName string, enabled bool) string {
	return secretsScanningAccConfig("betterado_repository_policy_secrets_scanning", projectID, repoName,
		fmt.Sprintf("enabled = %t\n  blocking = false", enabled))
}

// policyConfigurationAccReaders reads the policy through the three data sources.
func policyConfigurationAccReaders(projectID string) string {
	return fmt.Sprintf(`
data "betterado_policy_configuration" "test" {
  project_id = %[1]q
  id         = betterado_repository_policy_secrets_scanning.test.id
}

data "betterado_policy_configuration_revision" "first" {
  project_id       = %[1]q
  configuration_id = tonumber(betterado_repository_policy_secrets_scanning.test.id)
  revision         = 1
}

data "betterado_policy_configuration_revisions" "all" {
  project_id       = %[1]q
  configuration_id = tonumber(betterado_repository_policy_secrets_scanning.test.id)
}

data "betterado_policy_configuration_revisions" "newest" {
  project_id       = %[1]q
  configuration_id = tonumber(betterado_repository_policy_secrets_scanning.test.id)
  top              = 1
}
`, projectID)
}

// policyConfigurationAccCheckSettings asserts that a data source's settings JSON holds the scope of
// the fixture repository and compares it with the document the API serves.
func policyConfigurationAccCheckSettings(dataNode string, attr string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(dataNode, attr, func(value string) error {
		var doc map[string]interface{}
		if err := json.Unmarshal([]byte(value), &doc); err != nil {
			return fmt.Errorf("settings is not a JSON object: %w", err)
		}
		scope, ok := doc["scope"].([]interface{})
		if !ok || len(scope) != 1 {
			return fmt.Errorf("settings.scope = %v, want one entry", doc["scope"])
		}
		return nil
	})
}

// policyConfigurationAccCheckAgainstAPI reads the configuration and its revisions straight from the
// API and compares them with the data sources.
func policyConfigurationAccCheckAgainstAPI(wantRevisions int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[policyConfigurationAccResource]
		if !ok {
			return fmt.Errorf("resource %s not in state", policyConfigurationAccResource)
		}
		projectID := res.Primary.Attributes["project_id"]
		policyID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		clients, err := policyConfigurationAccClient()
		if err != nil {
			return err
		}
		cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{Project: &projectID, ConfigurationId: &policyID})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-policy_configuration",
			fmt.Sprintf("%s/%s/_apis/policy/configurations/%d?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, policyID), cfg)
		revisions, err := clients.PolicyClient.GetPolicyConfigurationRevisions(context.Background(), policy.GetPolicyConfigurationRevisionsArgs{Project: &projectID, ConfigurationId: &policyID})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-policy_configuration_revisions",
			fmt.Sprintf("%s/%s/_apis/policy/configurations/%d/revisions?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, policyID), revisions)
		if revisions == nil || len(*revisions) != wantRevisions {
			return fmt.Errorf("the API lists %d revisions, want %d", len(*revisions), wantRevisions)
		}

		data := s.RootModule().Resources["data.betterado_policy_configuration_revisions.all"].Primary.Attributes
		if data["revisions.#"] != strconv.Itoa(wantRevisions) {
			return fmt.Errorf("data source lists %s revisions, want %d", data["revisions.#"], wantRevisions)
		}
		for i, rev := range *revisions {
			prefix := fmt.Sprintf("revisions.%d.", i)
			if got := data[prefix+"revision"]; got != strconv.Itoa(*rev.Revision) {
				return fmt.Errorf("%srevision = %s, the API has %d at that position", prefix, got, *rev.Revision)
			}
			if got := data[prefix+"enabled"]; got != strconv.FormatBool(*rev.IsEnabled) {
				return fmt.Errorf("%senabled = %s, the API has %v", prefix, got, *rev.IsEnabled)
			}
			var want, got interface{}
			wantJSON, err := json.Marshal(rev.Settings)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(wantJSON, &want); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(data[prefix+"settings"]), &got); err != nil {
				return err
			}
			if !reflect.DeepEqual(want, got) {
				return fmt.Errorf("%ssettings = %v, the API has %v", prefix, got, want)
			}
		}
		return nil
	}
}

func TestAccPolicyConfigurationDataSources_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	created := policyConfigurationAccFixture(projectID, repoName, true)
	updated := policyConfigurationAccFixture(projectID, repoName, false)
	read := updated + policyConfigurationAccReaders(projectID)

	const single = "data.betterado_policy_configuration.test"
	const revision = "data.betterado_policy_configuration_revision.first"
	const all = "data.betterado_policy_configuration_revisions.all"
	const newest = "data.betterado_policy_configuration_revisions.newest"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             secretsScanningAccCheckDestroyed("betterado_repository_policy_secrets_scanning"),
		Steps: []resource.TestStep{
			// Revision 1, then revision 2 with a changed flag: a history to read. The data sources
			// are added in a later step so they read after the service has caught up with the writes.
			{Config: created},
			{Config: updated},
			{
				Config: read,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(single, "id", policyConfigurationAccResource, "id"),
					resource.TestCheckResourceAttr(single, "type_id", secretsScanningTypeID),
					resource.TestCheckResourceAttr(single, "type_display_name", policyConfigurationAccTypeName),
					resource.TestCheckResourceAttr(single, "enabled", "false"),
					resource.TestCheckResourceAttr(single, "blocking", "false"),
					resource.TestCheckResourceAttr(single, "is_deleted", "false"),
					resource.TestCheckResourceAttr(single, "revision", "2"),
					resource.TestCheckResourceAttrPair(single, "revision", policyConfigurationAccResource, "revision"),
					resource.TestCheckResourceAttrPair(single, "created_by", policyConfigurationAccResource, "created_by"),
					resource.TestCheckResourceAttrPair(single, "created_date", policyConfigurationAccResource, "created_date"),
					resource.TestCheckResourceAttrPair(single, "is_enterprise_managed", policyConfigurationAccResource, "is_enterprise_managed"),
					policyConfigurationAccCheckSettings(single, "settings"),

					resource.TestCheckResourceAttr(revision, "revision", "1"),
					resource.TestCheckResourceAttr(revision, "type_id", secretsScanningTypeID),
					resource.TestCheckResourceAttr(revision, "enabled", "true"),
					resource.TestCheckResourceAttr(revision, "blocking", "false"),
					resource.TestCheckResourceAttrSet(revision, "created_by"),
					resource.TestCheckResourceAttrSet(revision, "created_date"),
					policyConfigurationAccCheckSettings(revision, "settings"),

					resource.TestCheckResourceAttr(all, "revisions.#", "2"),
					resource.TestCheckResourceAttr(newest, "revisions.#", "1"),
					policyConfigurationAccCheckAgainstAPI(2),
				),
			},
			{
				Config:             read,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccPolicyConfigurationDataSources_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	for name, tc := range map[string]struct {
		config string
		expect string
	}{
		"configuration": {
			config: `data "betterado_policy_configuration" "test" {
  project_id = %q
  id         = "2147483000"
}`,
			expect: `(?s)Policy configuration not found`,
		},
		"revision": {
			config: `data "betterado_policy_configuration_revision" "test" {
  project_id       = %q
  configuration_id = 2147483000
  revision         = 1
}`,
			expect: `(?s)Policy configuration revision not found`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config:      fmt.Sprintf(tc.config, projectID),
						ExpectError: regexp.MustCompile(tc.expect),
					},
				},
			})
		})
	}
}

func policyConfigurationAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// The service answers the revision list of a configuration that does not exist with an empty list, not a 404.
func TestAccPolicyConfigurationDataSources_revisionsOfUnknownConfigurationIsEmpty(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	const node = "data.betterado_policy_configuration_revisions.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_policy_configuration_revisions" "test" {
  project_id       = %q
  configuration_id = 2147483000
}
`, projectID),
				Check: resource.TestCheckResourceAttr(node, "revisions.#", "0"),
			},
		},
	})
}
