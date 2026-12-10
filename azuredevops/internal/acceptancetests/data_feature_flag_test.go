//go:build (all || data_feature_flag) && !exclude_data_feature_flag

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// featureFlagDataTestFeatureID is a project-scoped feature nothing else in the
// suite touches (the resource test owns ms.vss-work.agile), so the two run in
// parallel safely. It also lists an organization scope, which the data source
// reads without writing anything.
const featureFlagDataTestFeatureID = "ms.vss-releaseManagement-web.selective-artifacts-download-feature"

// TestAccFeatureFlagDataSource_basic reads the effective state of a feature at
// project scope after the resource set it, and at organization scope (scope_name
// and scope_value omitted).
func TestAccFeatureFlagDataSource_basic(t *testing.T) {
	const (
		projectNode = "data.betterado_feature_flag.project"
		orgNode     = "data.betterado_feature_flag.organization"
	)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	// The resource in the config adopts the feature; destroy must put its state back.
	prior := featureFlagAccProjectPrior(t, featureFlagDataTestFeatureID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeatureFlagDestroyed(prior),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureFlagDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(projectNode, "feature_id", featureFlagDataTestFeatureID),
					resource.TestCheckResourceAttr(projectNode, "scope_name", "project"),
					resource.TestCheckResourceAttrPair(projectNode, "scope_value", "data.betterado_project.demo", "id"),
					resource.TestCheckResourceAttr(projectNode, "state", "enabled"),
					resource.TestCheckResourceAttr(projectNode, "overridden", "false"),
					resource.TestCheckResourceAttrPair(projectNode, "reason", featureFlagTFNode, "reason"),
					resource.TestCheckResourceAttr(orgNode, "feature_id", featureFlagDataTestFeatureID),
					resource.TestCheckNoResourceAttr(orgNode, "scope_name"),
					resource.TestCheckResourceAttrSet(orgNode, "state"),
					resource.TestCheckResourceAttrSet(orgNode, "overridden"),
					checkFeatureFlagDataSourceReadBack(projectNode),
				),
			},
		},
	})
}

func hclFeatureFlagDataSource() string {
	return fmt.Sprintf(`
data "betterado_project" "demo" {
  name = %[1]q
}

resource "betterado_feature_flag" "test" {
  feature_id  = %[2]q
  scope_name  = "project"
  scope_value = data.betterado_project.demo.id
  state       = "enabled"
}

data "betterado_feature_flag" "project" {
  feature_id  = betterado_feature_flag.test.feature_id
  scope_name  = betterado_feature_flag.test.scope_name
  scope_value = betterado_feature_flag.test.scope_value
}

data "betterado_feature_flag" "organization" {
  feature_id = betterado_feature_flag.test.feature_id
}
`, SharedFixtureProjectName, featureFlagDataTestFeatureID)
}

func checkFeatureFlagDataSourceReadBack(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not in state", tfNode)
		}
		attrs := res.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %v", err)
		}
		state, err := clients.FeatureManagementClient.GetFeatureStateForScope(context.Background(), featuremanagementapi.GetFeatureStateForScopeArgs{
			FeatureId:  converter.String(attrs["feature_id"]),
			UserScope:  converter.String("host"),
			ScopeName:  converter.String(attrs["scope_name"]),
			ScopeValue: converter.String(attrs["scope_value"]),
		})
		if err != nil {
			return fmt.Errorf("reading feature state back: %v", err)
		}
		if err := featureFlagCompareReadBack(attrs, state, "enabled"); err != nil {
			return err
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/FeatureManagement/FeatureStates/host/%s/%s/%s?api-version=7.1-preview.1",
			orgURL, attrs["scope_name"], attrs["scope_value"], attrs["feature_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-feature-flag", url, state)
		return nil
	}
}
