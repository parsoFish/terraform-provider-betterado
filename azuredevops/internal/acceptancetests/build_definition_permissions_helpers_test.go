//go:build (all || resource_build_definition_permissions || data_build_definition_permissions) && !exclude_resource_build_definition_permissions && !exclude_data_build_definition_permissions

package acceptancetests

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const buildDefinitionPermissionsNode = "betterado_build_definition_permissions.permissions"

// hclBuildDefinitionPermissionsConfig describes a build definition (named by the caller,
// so it stays the same across the steps of a test) in the shared fixture project and the permissions of the project's Readers group on it.
func hclBuildDefinitionPermissionsConfig(definitionName, folder string, replace *bool, permissions map[string]string) string {
	keys := make([]string, 0, len(permissions))
	for k := range permissions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var lines []string
	for _, k := range keys {
		lines = append(lines, fmt.Sprintf("    %s = %q", k, permissions[k]))
	}
	replaceLine := ""
	if replace != nil {
		replaceLine = fmt.Sprintf("  replace   = %t\n", *replace)
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

resource "betterado_build_definition" "build" {
  project_id      = data.betterado_project.project.id
  name            = %q
  agent_pool_name = "Azure Pipelines"
  path            = %q

  repository {
    repo_type             = "GitHub"
    repo_id               = "repoOrg/repoName"
    branch_name           = "refs/heads/master"
    yml_path              = "path/to/yaml"
    service_connection_id = ""
  }
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.project.id
  name       = "Readers"
}

resource "betterado_build_definition_permissions" "permissions" {
  project_id          = data.betterado_project.project.id
  build_definition_id = betterado_build_definition.build.id
  principal           = data.betterado_group.readers.id
%s
  permissions = {
%s
  }
}
`, SharedFixtureProjectName, definitionName, folder, replaceLine, strings.Join(lines, "\n"))
}

// buildDefinitionPermissionsLiveACE reads the explicit ACE of the principal of the
// permissions resource straight from the service.
func buildDefinitionPermissionsLiveACE(s *terraform.State, node string) (*securityhelper.PrincipalACEDetails, string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", node)
	}
	principal := rs.Primary.Attributes["principal"]
	token := strings.TrimSuffix(rs.Primary.ID, "/"+principal)
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, "", err
	}
	sn, err := securityhelper.NewSecurityNamespace(nil, clients, securityhelper.SecurityNamespaceIDValues.Build,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", err
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		return nil, "", err
	}
	return details, token, nil
}

// checkBuildDefinitionPermissionsLive asserts what the service reports for the
// principal on the token: the wanted explicit permissions (lower case), and, with
// computed set, that the computed attributes in state equal what the service says.
// The service is eventually consistent, so it retries for a short while.
func checkBuildDefinitionPermissionsLive(node string, computed bool, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, err := buildDefinitionPermissionsLiveACE(s, node)
			if err != nil {
				return err
			}
			for name, wantValue := range want {
				if got := string(details.Explicit[securityhelper.ActionName(name)]); got != wantValue {
					return fmt.Errorf("%s on token %s: service reports %q, want %q", name, token, got, wantValue)
				}
			}
			if !computed {
				return nil
			}
			attrs := s.RootModule().Resources[node].Primary.Attributes
			if details.InheritPermissions == nil || attrs["inherit_permissions"] != strconv.FormatBool(*details.InheritPermissions) {
				return fmt.Errorf("inherit_permissions in state is %q, the service reports %v", attrs["inherit_permissions"], details.InheritPermissions)
			}
			for name, wantValue := range details.Effective {
				if got := attrs["effective_permissions."+string(name)]; got != string(wantValue) {
					return fmt.Errorf("effective_permissions.%s in state is %q, the service reports %q", name, got, wantValue)
				}
			}
			for name, wantValue := range details.Inherited {
				if got := attrs["inherited_permissions."+string(name)]; got != string(wantValue) {
					return fmt.Errorf("inherited_permissions.%s in state is %q, the service reports %q", name, got, wantValue)
				}
			}
			_ = testutils.CaptureLiveEvidence("acceptance-resource-build_definition_permissions",
				"_apis/accesscontrollists/"+uuid.UUID(securityhelper.SecurityNamespaceIDValues.Build).String()+"?includeExtendedInfo=true&token="+url.QueryEscape(token), details)
			return nil
		})
	}
}

// checkBuildDefinitionPermissionsDestroyed asks the service: the build definition is
// gone, and the principal holds none of the permissions Terraform managed on its token any more.
func checkBuildDefinitionPermissionsDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for name, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_build_definition_permissions" {
			continue
		}
		definitionID, err := strconv.Atoi(rs.Primary.Attributes["build_definition_id"])
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			definition, err := clients.BuildClient.GetDefinition(clients.Ctx, build.GetDefinitionArgs{
				Project:      converter.String(projectID),
				DefinitionId: converter.Int(definitionID),
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if definition != nil {
				return fmt.Errorf("build definition %d still exists", definitionID)
			}
			return nil
		}); err != nil {
			return err
		}
		if err := testutils.EventuallyGone(func() error {
			details, token, err := buildDefinitionPermissionsLiveACE(s, name)
			if err != nil {
				return err
			}
			// Delete clears the permissions the config named; others the principal holds
			// on the token (replace = false) are not Terraform's to remove.
			for action := range rs.Primary.Attributes {
				name, ok := strings.CutPrefix(action, "permissions.")
				if !ok || name == "%" {
					continue
				}
				if value := details.Explicit[securityhelper.ActionName(name)]; value != securityhelper.PermissionTypeValues.NotSet {
					return fmt.Errorf("principal still holds %s = %s on token %s", name, value, token)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// hclBuildDefinitionPermissionsExternalConfig describes the permissions of the
// project's Readers group on a build definition that Terraform does not manage.
func hclBuildDefinitionPermissionsExternalConfig(definitionID int, permissions map[string]string) string {
	keys := make([]string, 0, len(permissions))
	for k := range permissions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var lines []string
	for _, k := range keys {
		lines = append(lines, fmt.Sprintf("    %s = %q", k, permissions[k]))
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.project.id
  name       = "Readers"
}

resource "betterado_build_definition_permissions" "permissions" {
  project_id          = data.betterado_project.project.id
  build_definition_id = "%d"
  principal           = data.betterado_group.readers.id

  permissions = {
%s
  }
}
`, SharedFixtureProjectName, definitionID, strings.Join(lines, "\n"))
}

// createBuildDefinitionPermissionsExternalDefinition makes a build definition in the
// shared fixture project through the API, and removes it when the test ends.
func createBuildDefinitionPermissionsExternalDefinition(t *testing.T) (string, int) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("direct client: %v", err)
	}
	project, err := clients.CoreClient.GetProject(clients.Ctx, core.GetProjectArgs{ProjectId: converter.String(SharedFixtureProjectName)})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("looking up the shared fixture project: %v", err)
	}
	projectID := project.Id.String()
	created, err := clients.BuildClient.CreateDefinition(clients.Ctx, build.CreateDefinitionArgs{
		Project: converter.String(projectID),
		Definition: &build.BuildDefinition{
			Name: converter.String(testutils.GenerateResourceName()),
			Queue: &build.AgentPoolQueue{
				Name: converter.String("Azure Pipelines"),
			},
			Repository: &build.BuildRepository{
				Type:          converter.String("GitHub"),
				Id:            converter.String("repoOrg/repoName"),
				Name:          converter.String("repoOrg/repoName"),
				Url:           converter.String("https://github.com/repoOrg/repoName.git"),
				DefaultBranch: converter.String("refs/heads/master"),
			},
			Process: &build.YamlProcess{YamlFilename: converter.String("path/to/yaml")},
		},
	})
	if err != nil || created == nil || created.Id == nil {
		t.Fatalf("creating the build definition: %v", err)
	}
	definitionID := *created.Id
	t.Cleanup(func() { deleteBuildDefinitionPermissionsExternalDefinition(t, projectID, definitionID) })
	return projectID, definitionID
}

// deleteBuildDefinitionPermissionsExternalDefinition deletes the definition the test
// made; one that is already gone is fine.
func deleteBuildDefinitionPermissionsExternalDefinition(t *testing.T, projectID string, definitionID int) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("direct client: %v", err)
	}
	err = clients.BuildClient.DeleteDefinition(clients.Ctx, build.DeleteDefinitionArgs{
		Project:      converter.String(projectID),
		DefinitionId: converter.Int(definitionID),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		t.Fatalf("deleting build definition %d: %v", definitionID, err)
	}
}
