//go:build (all || resource_repository_policy_secrets_scanning) && !exclude_resource_repository_policy_secrets_scanning

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	secretsScanningTypeID    = "ec003f37-8db0-4e10-992a-a2895045752c"
	secretsScanningAltTypeID = "90f9629b-664b-4804-a560-dd79b0c628f8"
)

func TestAccRepositoryPolicySecretsScanning_basic(t *testing.T) {
	secretsScanningAccBasic(t, "betterado_repository_policy_secrets_scanning", secretsScanningTypeID)
}

func TestAccRepositoryPolicySecretsScanningAlt_basic(t *testing.T) {
	secretsScanningAccBasic(t, "betterado_repository_policy_secrets_scanning_alt", secretsScanningAltTypeID)
}

// secretsScanningAccBasic runs the create, idempotency, update and import cycle of one of the
// two secrets scanning policy types against a repository of the shared fixture project.
func secretsScanningAccBasic(t *testing.T, typeName, typeID string) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := typeName + ".test"
	first := secretsScanningAccConfig(typeName, projectID, repoName, "enabled = true\n  blocking = false")
	second := secretsScanningAccConfig(typeName, projectID, repoName, "enabled = false\n  blocking = true\n  is_enterprise_managed = true")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             secretsScanningAccCheckDestroyed(typeName),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "repository_ids.#", "1"),
					resource.TestCheckResourceAttrPair(node, "repository_ids.0", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					secretsScanningAccCheckAgainstAPI(node, typeID, true, false, false),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enabled", "false"),
					resource.TestCheckResourceAttr(node, "blocking", "true"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
					secretsScanningAccCheckAgainstAPI(node, typeID, false, true, true),
				),
			},
			{
				Config:             second,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func secretsScanningAccConfig(typeName, projectID, repoName, attrs string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "%[3]s" "test" {
  project_id     = %[1]q
  repository_ids = [betterado_git_repository.test.id]
  %[4]s
}
`, projectID, repoName, typeName, attrs)
}

func secretsScanningAccGetConfiguration(projectID, id string) (*policy.PolicyConfiguration, error) {
	policyID, err := strconv.Atoi(id)
	if err != nil {
		return nil, err
	}
	clients, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return nil, err
	}
	return clients.PolicyClient.GetPolicyConfiguration(clients.Ctx, policy.GetPolicyConfigurationArgs{
		Project: &projectID, ConfigurationId: &policyID,
	})
}

// secretsScanningAccCheckAgainstAPI reads the configuration straight from the API and compares its type,
// flags and revision with what the state holds.
func secretsScanningAccCheckAgainstAPI(node, typeID string, enabled, blocking, enterprise bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not in state", node)
		}
		cfg, err := secretsScanningAccGetConfiguration(res.Primary.Attributes["project_id"], res.Primary.ID)
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/policy/configurations/%s?api-version=7.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), res.Primary.Attributes["project_id"], res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-repository_policy_secrets_scanning", url, cfg)

		if cfg.Type == nil || cfg.Type.Id == nil || cfg.Type.Id.String() != typeID {
			return fmt.Errorf("policy type is %v, want %s", cfg.Type, typeID)
		}
		if cfg.IsEnabled == nil || *cfg.IsEnabled != enabled {
			return fmt.Errorf("isEnabled is %v, want %v", cfg.IsEnabled, enabled)
		}
		if cfg.IsBlocking == nil || *cfg.IsBlocking != blocking {
			return fmt.Errorf("isBlocking is %v, want %v", cfg.IsBlocking, blocking)
		}
		if cfg.IsEnterpriseManaged == nil || *cfg.IsEnterpriseManaged != enterprise {
			return fmt.Errorf("isEnterpriseManaged is %v, want %v", cfg.IsEnterpriseManaged, enterprise)
		}
		if cfg.Revision == nil || strconv.Itoa(*cfg.Revision) != res.Primary.Attributes["revision"] {
			return fmt.Errorf("revision is %v, state holds %s", cfg.Revision, res.Primary.Attributes["revision"])
		}
		return nil
	}
}

// secretsScanningAccCheckDestroyed fails while any policy of the given type in the state is still
// served by the API; the service can return a deleted object for a few seconds.
func secretsScanningAccCheckDestroyed(typeName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != typeName {
				continue
			}
			projectID := res.Primary.Attributes["project_id"]
			if err := testutils.EventuallyGone(func() error {
				cfg, err := secretsScanningAccGetConfiguration(projectID, res.Primary.ID)
				if utils.ResponseWasNotFound(err) || (err == nil && cfg != nil && cfg.IsDeleted != nil && *cfg.IsDeleted) {
					return nil
				}
				if err != nil {
					return err
				}
				return fmt.Errorf("%s policy %s still exists in project %s", typeName, res.Primary.ID, projectID)
			}); err != nil {
				return err
			}
		}
		return nil
	}
}
