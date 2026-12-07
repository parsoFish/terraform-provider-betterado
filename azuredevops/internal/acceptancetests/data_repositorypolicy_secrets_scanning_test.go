//go:build (all || data_repository_policy_secrets_scanning) && !exclude_data_repository_policy_secrets_scanning

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccRepositoryPolicySecretsScanningDataSource_basic(t *testing.T) {
	secretsScanningAccDataBasic(t, "betterado_repository_policy_secrets_scanning", secretsScanningTypeID)
}

func TestAccRepositoryPolicySecretsScanningAltDataSource_basic(t *testing.T) {
	secretsScanningAccDataBasic(t, "betterado_repository_policy_secrets_scanning_alt", secretsScanningAltTypeID)
}

func TestAccRepositoryPolicySecretsScanningDataSource_wrongType(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()

	// The configuration is of the alt policy type; reading it as the primary type is refused.
	config := secretsScanningAccConfig("betterado_repository_policy_secrets_scanning_alt", projectID, repoName, "enabled = true") + fmt.Sprintf(`
data "betterado_repository_policy_secrets_scanning" "test" {
  project_id = %q
  id         = betterado_repository_policy_secrets_scanning_alt.test.id
}
`, projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             secretsScanningAccCheckDestroyed("betterado_repository_policy_secrets_scanning_alt"),
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)Unexpected policy type`),
			},
		},
	})
}

func TestAccRepositoryPolicySecretsScanningDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_repository_policy_secrets_scanning" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}

// secretsScanningAccDataBasic creates one policy of the given type and reads it back through the
// data source of the same type name.
func secretsScanningAccDataBasic(t *testing.T, typeName, typeID string) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "data." + typeName + ".test"
	res := typeName + ".test"

	config := secretsScanningAccConfig(typeName, projectID, repoName, "enabled = false\n  blocking = false") + fmt.Sprintf(`
data %[1]q "test" {
  project_id = %[2]q
  id         = %[1]s.test.id
}
`, typeName, projectID)

	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(node, "enabled", "false"),
		resource.TestCheckResourceAttr(node, "blocking", "false"),
		resource.TestCheckResourceAttr(node, "repository_ids.#", "1"),
		resource.TestCheckResourceAttrPair(node, "repository_ids.0", "betterado_git_repository.test", "id"),
		secretsScanningAccCheckAgainstAPI(res, typeID, false, false, false),
	}
	for _, attr := range []string{"id", "revision", "created_by", "created_date", "is_enterprise_managed"} {
		checks = append(checks, resource.TestCheckResourceAttrPair(node, attr, res, attr))
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             secretsScanningAccCheckDestroyed(typeName),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
