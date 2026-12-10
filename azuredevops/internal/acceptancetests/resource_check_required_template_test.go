//go:build (all || resource_check_required_template) && !exclude_resource_check_required_template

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const requiredTemplateCheckResourceType = "betterado_check_required_template"

// requiredTemplateCheckDestroyed waits for the service to stop serving the destroyed check:
// it can keep returning a deleted object for a few seconds.
func requiredTemplateCheckDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		return testutils.CheckPipelineCheckDestroyed(requiredTemplateCheckResourceType)(s)
	})
}

// requiredTemplateCheckImportID builds the "<project_id>/<check_id>" import address.
func requiredTemplateCheckImportID(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", node)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// requiredTemplateCheckLive reads the check behind a resource node straight from the API.
func requiredTemplateCheckLive(s *terraform.State, node string) (*pipelineschecksextras.CheckConfiguration, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", node)
	}
	id, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return nil, err
	}
	clients, err := testutils.GetADOClientsFromEnv()
	if err != nil {
		return nil, err
	}
	projectID := res.Primary.Attributes["project_id"]
	return clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
		Project: &projectID, Id: &id,
		Expand: converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
	})
}

// requiredTemplateCheckMatchesAPI asserts the state of the check against what the API serves,
// and captures the response once as live evidence.
func requiredTemplateCheckMatchesAPI(node string, timeout int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		check, err := requiredTemplateCheckLive(s, node)
		if err != nil {
			return err
		}
		res := s.RootModule().Resources[node]
		if check.Timeout == nil || *check.Timeout != timeout {
			return fmt.Errorf("the API serves timeout %v, want %d", check.Timeout, timeout)
		}
		if check.Version == nil || strconv.Itoa(*check.Version) != res.Primary.Attributes["version"] {
			return fmt.Errorf("the API serves version %v, state has %s", check.Version, res.Primary.Attributes["version"])
		}
		if check.Type == nil || check.Type.Name == nil || *check.Type.Name != res.Primary.Attributes["check_type_name"] {
			return fmt.Errorf("the API serves check type %v, state has %s", check.Type, res.Primary.Attributes["check_type_name"])
		}
		if check.Resource == nil || check.Resource.Name == nil || *check.Resource.Name != res.Primary.Attributes["target_resource_name"] {
			return fmt.Errorf("the API serves target resource %v, state has %s", check.Resource, res.Primary.Attributes["target_resource_name"])
		}
		if check.CreatedBy == nil || check.CreatedBy.DisplayName == nil || *check.CreatedBy.DisplayName != res.Primary.Attributes["created_by"] {
			return fmt.Errorf("the API serves creator %v, state has %s", check.CreatedBy, res.Primary.Attributes["created_by"])
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%s?$expand=settings",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), res.Primary.Attributes["project_id"], res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-check-required-template", url, check)
		return nil
	}
}

// requiredTemplateCheckServerFields asserts every server-assigned attribute is populated.
func requiredTemplateCheckServerFields(node string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(node, "id"),
		resource.TestCheckResourceAttrSet(node, "version"),
		resource.TestCheckResourceAttrSet(node, "timeout"),
		resource.TestCheckResourceAttrSet(node, "target_resource_name"),
		resource.TestCheckResourceAttrSet(node, "check_type_name"),
		resource.TestCheckResourceAttrSet(node, "created_by"),
		resource.TestCheckResourceAttrSet(node, "created_on"),
		resource.TestCheckResourceAttrSet(node, "modified_by"),
		resource.TestCheckResourceAttrSet(node, "modified_on"),
	)
}

func TestAccCheckRequiredTemplate_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	repositoryName := "test-repo"
	repositoryRef := "refs/heads/master"
	templatePath := "templ/path1.yaml"

	tfCheckNode := requiredTemplateCheckResourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             requiredTemplateCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRequiredTemplateCheckResourceBasic(projectID, serviceEndpointName, repositoryName, repositoryRef, templatePath),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.#", "1"),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_type", "azuregit"),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_name", repositoryName),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_ref", repositoryRef),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.template_path", templatePath),
					requiredTemplateCheckServerFields(tfCheckNode),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "1"),
					resource.TestCheckNoResourceAttr(tfCheckNode, "issue.type"),
				),
			},
			{
				Config:             hclRequiredTemplateCheckResourceBasic(projectID, serviceEndpointName, repositoryName, repositoryRef, templatePath),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: requiredTemplateCheckImportID(tfCheckNode),
			},
		},
	})
}

func TestAccCheckRequiredTemplate_complete(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	repositoryType := "github"
	repositoryName := "proj/test-repo"
	repositoryRef := "refs/heads/master"
	templatePath := "templ/path1.yaml"
	timeout := 90

	tfCheckNode := requiredTemplateCheckResourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             requiredTemplateCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRequiredTemplateCheckResourceComplete(projectID, serviceEndpointName, repositoryType, repositoryName, repositoryRef, templatePath, timeout),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_type", repositoryType),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_name", repositoryName),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_ref", repositoryRef),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.template_path", templatePath),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", strconv.Itoa(timeout)),
					requiredTemplateCheckServerFields(tfCheckNode),
					requiredTemplateCheckMatchesAPI(tfCheckNode, timeout),
				),
			},
			{
				Config:             hclRequiredTemplateCheckResourceComplete(projectID, serviceEndpointName, repositoryType, repositoryName, repositoryRef, templatePath, timeout),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfCheckNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: requiredTemplateCheckImportID(tfCheckNode),
			},
		},
	})
}

func TestAccCheckRequiredTemplate_update(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	repositoryNameFirst := "test-repo"
	repositoryRefFirst := "refs/heads/master"
	templatePathFirst := "templ/path1.yaml"
	timeoutFirst := 60

	repositoryTypeSecond := "github"
	repositoryNameSecond := "test-project/test-repo"
	repositoryRefSecond := "refs/heads/main"
	templatePathSecond := "templ/path2.yaml"
	timeoutSecond := 120

	tfCheckNode := requiredTemplateCheckResourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             requiredTemplateCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRequiredTemplateCheckResourceComplete(projectID, serviceEndpointName, "azuregit", repositoryNameFirst, repositoryRefFirst, templatePathFirst, timeoutFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_name", repositoryNameFirst),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_ref", repositoryRefFirst),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.template_path", templatePathFirst),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", strconv.Itoa(timeoutFirst)),
					requiredTemplateCheckMatchesAPI(tfCheckNode, timeoutFirst),
				),
			},
			{
				Config: hclRequiredTemplateCheckResourceComplete(projectID, serviceEndpointName, repositoryTypeSecond, repositoryNameSecond, repositoryRefSecond, templatePathSecond, timeoutSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfCheckNode, "project_id"),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_type", repositoryTypeSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_name", repositoryNameSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.repository_ref", repositoryRefSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "required_template.0.template_path", templatePathSecond),
					resource.TestCheckResourceAttr(tfCheckNode, "timeout", strconv.Itoa(timeoutSecond)),
					resource.TestCheckResourceAttr(tfCheckNode, "version", "2"),
					requiredTemplateCheckMatchesAPI(tfCheckNode, timeoutSecond),
				),
			},
			{
				Config:             hclRequiredTemplateCheckResourceComplete(projectID, serviceEndpointName, repositoryTypeSecond, repositoryNameSecond, repositoryRefSecond, templatePathSecond, timeoutSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccCheckRequiredTemplateDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()
	timeout := 75

	tfCheckNode := requiredTemplateCheckResourceType + ".test"
	byID := "data." + requiredTemplateCheckResourceType + ".by_id"
	byTarget := "data." + requiredTemplateCheckResourceType + ".by_target"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             requiredTemplateCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRequiredTemplateCheckDataSource(projectID, serviceEndpointName, timeout),
				Check: resource.ComposeTestCheckFunc(
					requiredTemplateCheckDataMatches(byID, tfCheckNode),
					requiredTemplateCheckDataMatches(byTarget, tfCheckNode),
					resource.TestCheckResourceAttr(byID, "timeout", strconv.Itoa(timeout)),
					resource.TestCheckResourceAttr(byID, "required_template.#", "1"),
					resource.TestCheckResourceAttr(byID, "required_template.0.repository_type", "github"),
					resource.TestCheckResourceAttr(byID, "required_template.0.repository_name", "proj/test-repo"),
					resource.TestCheckResourceAttr(byID, "required_template.0.template_path", "templ/path1.yaml"),
				),
			},
		},
	})
}

// requiredTemplateCheckDataMatches asserts a data source node carries what the managed resource holds.
func requiredTemplateCheckDataMatches(dataNode, resourceNode string) resource.TestCheckFunc {
	attrs := []string{
		"id", "project_id", "target_resource_id", "target_resource_type", "timeout", "version", "target_resource_name",
		"check_type_name", "created_by", "created_on", "modified_by", "modified_on",
		"required_template.#", "required_template.0.repository_type", "required_template.0.repository_name",
		"required_template.0.repository_ref", "required_template.0.template_path",
	}
	checks := make([]resource.TestCheckFunc, 0, len(attrs))
	for _, a := range attrs {
		checks = append(checks, resource.TestCheckResourceAttrPair(dataNode, a, resourceNode, a))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

func hclRequiredTemplateCheckDataSource(projectID, serviceEndpointName string, timeout int) string {
	return hclRequiredTemplateCheckResourceComplete(projectID, serviceEndpointName, "github", "proj/test-repo", "refs/heads/master", "templ/path1.yaml", timeout) + `

data "betterado_check_required_template" "by_id" {
  project_id = betterado_check_required_template.test.project_id
  id         = betterado_check_required_template.test.id
}

data "betterado_check_required_template" "by_target" {
  project_id           = betterado_check_required_template.test.project_id
  target_resource_id   = betterado_check_required_template.test.target_resource_id
  target_resource_type = betterado_check_required_template.test.target_resource_type
}
`
}

func hclRequiredTemplateCheckResourceBasic(projectID, serviceEndpointName, repositoryName, repositoryRef, templatePath string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_required_template" "test" {
  project_id           = %q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  required_template {
    repository_name = "%s"
    repository_ref  = "%s"
    template_path   = "%s"
  }
}`, projectID, serviceEndpointName, projectID, repositoryName, repositoryRef, templatePath)
}

func hclRequiredTemplateCheckResourceComplete(projectID, serviceEndpointName, repositoryType, repositoryName, repositoryRef, templatePath string, timeout int) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %q
  service_endpoint_name = "%s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_required_template" "test" {
  project_id           = %q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  timeout              = %d
  required_template {
    repository_type = "%s"
    repository_name = "%s"
    repository_ref  = "%s"
    template_path   = "%s"
  }
}`, projectID, serviceEndpointName, projectID, timeout, repositoryType, repositoryName, repositoryRef, templatePath)
}
