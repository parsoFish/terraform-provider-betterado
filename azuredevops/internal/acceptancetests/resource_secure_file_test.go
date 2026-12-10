//go:build (all || resource_secure_file) && !exclude_resource_secure_file

package acceptancetests

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securefiles"
)

// secureFileDirectClient builds an AggregatedClient from the AZDO env vars, for the
// read-back and destroy checks.
func secureFileDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// secureFileContent returns base64 content for a throwaway file.
func secureFileContent(text string) string {
	return base64.StdEncoding.EncodeToString([]byte(text))
}

func hclSecureFile(name, content, extra string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_secure_file" "test" {
  project_id     = data.betterado_project.fixture.id
  name           = %[2]q
  content_base64 = %[3]q
%[4]s
}
`, SharedFixtureProjectName, name, content, extra)
}

// secureFileLive reads the file behind a resource node straight from the API.
func secureFileLive(s *terraform.State, node string) (*securefiles.Client, string, string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, "", "", fmt.Errorf("resource %s not found in state", node)
	}
	clients, err := secureFileDirectClient()
	if err != nil {
		return nil, "", "", err
	}
	c := clients.SecureFilesClient
	return &c, res.Primary.Attributes["project_id"], res.Primary.ID, nil
}

// checkSecureFileLive asserts the live file's name, properties and pipeline authorization.
func checkSecureFileLive(node, name string, props map[string]string, allowAccess bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c, projectID, id, err := secureFileLive(s, node)
		if err != nil {
			return err
		}
		fileID := uuid.MustParse(id)
		file, err := (*c).GetSecureFile(context.Background(), &securefiles.GetSecureFileArgs{Project: &projectID, SecureFileID: &fileID})
		if err != nil {
			return fmt.Errorf("reading secure file %s: %w", id, err)
		}
		if file.Name == nil || *file.Name != name {
			return fmt.Errorf("secure file name is %v, want %q", file.Name, name)
		}
		got := map[string]string{}
		if file.Properties != nil {
			got = *file.Properties
		}
		for k, v := range props {
			if got[k] != v {
				return fmt.Errorf("secure file property %q is %q, want %q (all: %v)", k, got[k], v, got)
			}
		}
		clients, err := secureFileDirectClient()
		if err != nil {
			return err
		}
		resType := "securefile"
		perms, err := clients.PipelinePermissionsClient.GetPipelinePermissionsForResource(context.Background(),
			pipelinepermissions.GetPipelinePermissionsForResourceArgs{Project: &projectID, ResourceType: &resType, ResourceId: &id})
		if err != nil {
			return fmt.Errorf("reading authorization of secure file %s: %w", id, err)
		}
		allow := perms != nil && perms.AllPipelines != nil && perms.AllPipelines.Authorized != nil && *perms.AllPipelines.Authorized
		if allow != allowAccess {
			return fmt.Errorf("secure file %s allow_access is %t live, want %t", id, allow, allowAccess)
		}
		return nil
	}
}

func checkSecureFileEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c, projectID, id, err := secureFileLive(s, node)
		if err != nil {
			return nil
		}
		fileID := uuid.MustParse(id)
		file, err := (*c).GetSecureFile(context.Background(), &securefiles.GetSecureFileArgs{Project: &projectID, SecureFileID: &fileID})
		if err != nil || file == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/securefiles/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-secure-file", url, file)
		return nil
	}
}

func checkSecureFileDestroyed(s *terraform.State) error {
	clients, err := secureFileDirectClient()
	if err != nil {
		return fmt.Errorf("checkSecureFileDestroyed: building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_secure_file" {
			continue
		}
		projectID, id := res.Primary.Attributes["project_id"], res.Primary.ID
		fileID := uuid.MustParse(id)
		if err := testutils.EventuallyGone(func() error {
			file, getErr := clients.SecureFilesClient.GetSecureFile(context.Background(), &securefiles.GetSecureFileArgs{Project: &projectID, SecureFileID: &fileID})
			if getErr != nil {
				return nil // 404: gone
			}
			if file != nil && file.Id != nil {
				return fmt.Errorf("secure file %s still exists", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// TestAccSecureFileResource_basic uploads a file with properties and pipeline access, then
// renames it, changes the properties and revokes access in place, and imports it.
func TestAccSecureFileResource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	content := secureFileContent("secure file acceptance content")
	tf := "betterado_secure_file.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecureFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclSecureFile(name, content, `  allow_access   = true
  properties = {
    thumbprint = "ABC123"
    purpose    = "signing"
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "project_id"),
					resource.TestCheckResourceAttr(tf, "name", name),
					resource.TestCheckResourceAttr(tf, "allow_access", "true"),
					resource.TestCheckResourceAttr(tf, "properties.%", "2"),
					resource.TestCheckResourceAttr(tf, "properties.thumbprint", "ABC123"),
					resource.TestCheckResourceAttr(tf, "properties.purpose", "signing"),
					resource.TestCheckResourceAttrSet(tf, "created_by"),
					resource.TestCheckResourceAttrSet(tf, "created_on"),
					checkSecureFileEvidence(tf),
					checkSecureFileLive(tf, name, map[string]string{"thumbprint": "ABC123", "purpose": "signing"}, true),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config: hclSecureFile(name, content, `  allow_access   = true
  properties = {
    thumbprint = "ABC123"
    purpose    = "signing"
  }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// In-place update: rename, change the properties, revoke pipeline access.
			{
				Config: hclSecureFile(renamed, content, `  allow_access   = false
  properties = {
    thumbprint = "DEF456"
  }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", renamed),
					resource.TestCheckResourceAttr(tf, "allow_access", "false"),
					resource.TestCheckResourceAttr(tf, "properties.%", "1"),
					resource.TestCheckResourceAttr(tf, "properties.thumbprint", "DEF456"),
					resource.TestCheckResourceAttrSet(tf, "modified_by"),
					resource.TestCheckResourceAttrSet(tf, "modified_on"),
					checkSecureFileLive(tf, renamed, map[string]string{"thumbprint": "DEF456"}, false),
				),
			},
			{
				Config: hclSecureFile(renamed, content, `  allow_access   = false
  properties = {
    thumbprint = "DEF456"
  }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import: the content is not returned by the service and is left out of the comparison.
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"content_base64"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tf]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tf)
					}
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
				},
			},
		},
	})
}

// TestAccSecureFileResource_contentChangeReplaces uploads again as a new secure file when
// the content changes.
func TestAccSecureFileResource_contentChangeReplaces(t *testing.T) {
	name := testutils.GenerateResourceName()
	tf := "betterado_secure_file.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecureFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclSecureFile(name, secureFileContent("first"), ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", name),
					resource.TestCheckResourceAttr(tf, "allow_access", "false"),
					resource.TestCheckResourceAttr(tf, "properties.%", "0"),
					checkSecureFileLive(tf, name, nil, false),
				),
			},
			{
				Config: hclSecureFile(name, secureFileContent("second"), ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: checkSecureFileLive(tf, name, nil, false),
			},
			{
				Config:             hclSecureFile(name, secureFileContent("second"), ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
