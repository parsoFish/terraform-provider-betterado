//go:build (all || data_environment || resource_environment) && !(exclude_data_environment && exclude_resource_environment)

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccEnvironment_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()

	tfNode := "betterado_environment.test"
	dsNode := "data.betterado_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceEnvironmentBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttrPair(dsNode, "created_by", tfNode, "created_by"),
					resource.TestCheckResourceAttrPair(dsNode, "created_on", tfNode, "created_on"),
					resource.TestCheckResourceAttrPair(dsNode, "last_modified_by", tfNode, "last_modified_by"),
					resource.TestCheckResourceAttrPair(dsNode, "last_modified_on", tfNode, "last_modified_on"),
					resource.TestCheckResourceAttrSet(dsNode, "created_by"),
					resource.TestCheckResourceAttrSet(dsNode, "created_on"),
					resource.TestCheckResourceAttr(dsNode, "resources.#", "0"),
				),
			},
			{
				Config:             hclDataSourceEnvironmentBasic(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccEnvironment_dataSource_by_name(t *testing.T) {
	name := testutils.GenerateResourceName()

	tfNode := "betterado_environment.test"
	dsNode := "data.betterado_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceEnvironmentBasicByName(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttrPair(dsNode, "id", tfNode, "id"),
					resource.TestCheckResourceAttrPair(dsNode, "created_by", tfNode, "created_by"),
					resource.TestCheckResourceAttrPair(dsNode, "created_on", tfNode, "created_on"),
					resource.TestCheckResourceAttrSet(dsNode, "last_modified_on"),
				),
			},
			{
				Config:             hclDataSourceEnvironmentBasicByName(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclDataSourceEnvironmentBasic looks up environment by ID using the standing fixture project.
func hclDataSourceEnvironmentBasic(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_environment" "test" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = "Managed by Terraform"
}

data "betterado_environment" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
}
`, name, SharedFixtureProjectName)
}

// hclDataSourceEnvironmentBasicByName looks up environment by name using the standing fixture project.
func hclDataSourceEnvironmentBasicByName(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_environment" "test" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = "Managed by Terraform"
}

data "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = betterado_environment.test.name
}
`, name, SharedFixtureProjectName)
}

// TestAccEnvironment_resources registers a Kubernetes resource in an environment and reads it
// back through the computed resources attribute of both the resource and the data source.
func TestAccEnvironment_resources(t *testing.T) {
	environmentName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	k8sName := testutils.GenerateResourceName()
	tfNode := "betterado_environment.test"
	dsNode := "data.betterado_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceEnvironmentResources(environmentName, serviceEndpointName, k8sName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsNode, "resources.#", "1"),
					resource.TestCheckResourceAttr(dsNode, "resources.0.name", k8sName),
					resource.TestCheckResourceAttr(dsNode, "resources.0.type", "kubernetes"),
					resource.TestCheckResourceAttrSet(dsNode, "resources.0.id"),
					resource.TestCheckResourceAttr(dsNode, "resources.0.tags.#", "2"),
				),
			},
			// The second apply refreshes the environment resource, which now lists the registration.
			{
				Config: hclDataSourceEnvironmentResources(environmentName, serviceEndpointName, k8sName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "resources.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "resources.0.name", k8sName),
					resource.TestCheckResourceAttr(tfNode, "resources.0.type", "kubernetes"),
					checkEnvironmentComputedFieldsMatchAPI(tfNode),
				),
			},
			{
				Config:             hclDataSourceEnvironmentResources(environmentName, serviceEndpointName, k8sName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccEnvironment_dataSource_invalidArguments checks that the data source rejects lookups
// the API would answer arbitrarily; none of these reach the API.
func TestAccEnvironment_dataSource_invalidArguments(t *testing.T) {
	const projectID = "00000000-0000-0000-0000-000000000001"
	cases := map[string]struct {
		config string
		expect string
	}{
		"neither key": {
			config: fmt.Sprintf(`data "betterado_environment" "test" {
  project_id = %q
}`, projectID),
			expect: `(?s)No attribute specified when one \(and only one\) of`,
		},
		"both keys": {
			config: fmt.Sprintf(`data "betterado_environment" "test" {
  project_id     = %q
  environment_id = 1
  name           = "x"
}`, projectID),
			expect: `(?s)2 attributes specified when one \(and only one\) of`,
		},
		"blank name": {
			config: fmt.Sprintf(`data "betterado_environment" "test" {
  project_id = %q
  name       = "   "
}`, projectID),
			expect: `(?s)must not be empty or only whitespace`,
		},
		"project id not a uuid": {
			config: `data "betterado_environment" "test" {
  project_id     = "not-a-uuid"
  environment_id = 1
}`,
			expect: `"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`,
		},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{
					{Config: tc.config, PlanOnly: true, ExpectError: regexp.MustCompile(tc.expect)},
				},
			})
		})
	}
}

// hclDataSourceEnvironmentResources registers a Kubernetes resource in a new environment and reads
// the environment back through the data source once the registration exists.
func hclDataSourceEnvironmentResources(environmentName, serviceEndpointName, k8sName string) string {
	return hclEnvironmentKubernetes(environmentName, serviceEndpointName, k8sName) + `
data "betterado_environment" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  depends_on     = [betterado_environment_resource_kubernetes.test]
}
`
}
