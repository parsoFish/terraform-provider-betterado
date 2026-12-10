//go:build (all || resource_release_definition_permissions) && !exclude_resource_release_definition_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/datahelper"
)

const releaseDefinitionPermissionsNode = "betterado_release_definition_permissions.permissions"

// hclReleaseDefinitionPermissionsBase is a minimal release definition in the shared
// fixture project and the project's Readers group, the principal of the tests below.
func hclReleaseDefinitionPermissionsBase(projectID, releaseName string) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "release" {
  project_id = %[1]q
  name       = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}

data "betterado_group" "readers" {
  project_id = %[1]q
  name       = "Readers"
}
`, projectID, releaseName)
}

// hclReleaseDefinitionPermissionsAcl is the base plus a permissions resource; extra is
// inserted into the resource block (for example `replace = false`).
func hclReleaseDefinitionPermissionsAcl(projectID, releaseName string, permissions map[string]string, extra string) string {
	return hclReleaseDefinitionPermissionsBase(projectID, releaseName) + fmt.Sprintf(`
resource "betterado_release_definition_permissions" "permissions" {
  project_id            = %[1]q
  principal             = data.betterado_group.readers.id
  release_definition_id = betterado_release_definition.release.id
  %[3]s

  permissions = {
    %[2]s
  }
}
`, projectID, datahelper.JoinMap(permissions, "=", "\n"), extra)
}

// releaseDefinitionPermissionsLive reads the principal's entry on the release definition
// token from the service, not from state.
func releaseDefinitionPermissionsLive(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEInfo, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	token := res.Primary.Attributes["project_id"]
	if id := res.Primary.Attributes["release_definition_id"]; id != "" {
		token += "/" + id
	}
	principal := res.Primary.Attributes["principal"]

	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building a client: %w", err)
	}
	sn, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.ReleaseManagement2,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, err
	}
	info, err := sn.GetPrincipalACLInfo(&[]string{principal})
	if err != nil {
		return nil, err
	}
	if info == nil || len(info.Principals) == 0 {
		return &securityhelper.PrincipalACEInfo{Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{}}, nil
	}
	_ = testutils.CaptureLiveEvidence("acceptance-resource-release_definition_permissions",
		fmt.Sprintf("%s/_apis/accesscontrollists/c788c23e-1b46-4162-8f5e-d7585343b5de?token=%s&descriptors=%s&includeExtendedInfo=true",
			strings.Replace(strings.TrimRight(clients.OrganizationURL, "/"), "https://dev.azure.com", "https://vsrm.dev.azure.com", 1), token, principal),
		info)
	return &info.Principals[0], nil
}

// checkReleaseDefinitionPermissionsLive asserts what the service holds for the
// principal: every key of want has that value, and every other permission is notset
// when exactOthers is true. The service is eventually consistent, so it waits.
func checkReleaseDefinitionPermissionsLive(tfNode string, want map[string]string, exactOthers bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			entry, err := releaseDefinitionPermissionsLive(s, tfNode)
			if err != nil {
				return err
			}
			for action, value := range want {
				if got := string(entry.Explicit[securityhelper.ActionName(action)]); got != value {
					return fmt.Errorf("the service holds %s = %q for the principal, want %q", action, got, value)
				}
			}
			if exactOthers {
				for action, got := range entry.Explicit {
					if _, listed := want[string(action)]; !listed && got != securityhelper.PermissionTypeValues.NotSet {
						return fmt.Errorf("the service holds %s = %q for the principal, want it cleared", action, got)
					}
				}
			}
			return nil
		})
	}
}

// checkReleaseDefinitionPermissionsDestroyed asserts the release definition the test
// created is gone, and waits for the service to say so.
func checkReleaseDefinitionPermissionsDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_definition" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			def, err := getReleaseDefinitionFromResource(res)
			if err == nil && def != nil && def.Id != nil {
				return fmt.Errorf("release definition %s still exists", res.Primary.ID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Covers security-permissions-261 (replace and merge steps), -078 (replace clears what
// the config does not list) and -076 (a value outside allow/deny/notset is rejected).
func TestAccReleaseDefinitionPermissions_ReplaceAndMerge(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	releaseName := testutils.GenerateResourceName()
	node := releaseDefinitionPermissionsNode

	merge := hclReleaseDefinitionPermissionsAcl(fixture.ProjectID, releaseName,
		map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny"}, "replace = false")
	replace := hclReleaseDefinitionPermissionsAcl(fixture.ProjectID, releaseName,
		map[string]string{"CreateReleases": "allow"}, "replace = true")
	mergeAgain := hclReleaseDefinitionPermissionsAcl(fixture.ProjectID, releaseName,
		map[string]string{"EditReleaseEnvironment": "allow"}, "replace = false")
	replaceAgain := hclReleaseDefinitionPermissionsAcl(fixture.ProjectID, releaseName,
		map[string]string{"ViewReleases": "allow"}, "")
	invalid := hclReleaseDefinitionPermissionsAcl(fixture.ProjectID, releaseName,
		map[string]string{"ViewReleases": "maybe"}, "")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      invalid,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid Attribute Value`),
			},
			{
				Config: merge,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "replace", "false"),
					resource.TestCheckResourceAttr(node, "permissions.%", "2"),
					resource.TestCheckResourceAttr(node, "permissions.ViewReleases", "allow"),
					resource.TestCheckResourceAttr(node, "permissions.DeleteReleases", "deny"),
					checkReleaseDefinitionPermissionsLive(node, map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny"}, false),
				),
			},
			{Config: merge, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				// replace = true writes the entry from nothing: the two permissions of the
				// first step, which this config does not list, are cleared.
				Config: replace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "replace", "true"),
					resource.TestCheckResourceAttr(node, "permissions.%", "1"),
					resource.TestCheckResourceAttr(node, "permissions.CreateReleases", "allow"),
					checkReleaseDefinitionPermissionsLive(node, map[string]string{"CreateReleases": "allow"}, true),
				),
			},
			{Config: replace, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				// replace = false merges into the entry: CreateReleases survives.
				Config: mergeAgain,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "replace", "false"),
					resource.TestCheckResourceAttr(node, "permissions.%", "1"),
					checkReleaseDefinitionPermissionsLive(node, map[string]string{"CreateReleases": "allow", "EditReleaseEnvironment": "allow"}, true),
				),
			},
			{Config: mergeAgain, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				// replace back to its default (true): everything but the listed permission goes.
				Config: replaceAgain,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "replace", "true"),
					checkReleaseDefinitionPermissionsLive(node, map[string]string{"ViewReleases": "allow"}, true),
				),
			},
			{Config: replaceAgain, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// Covers release-213, security-permissions-075 and -231 (import) and the computed
// attributes of security-permissions-072, -073 and -074.
func TestAccReleaseDefinitionPermissions_ImportAndComputedAttributes(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	config := hclReleaseDefinitionPermissionsAcl(fixture.ProjectID, testutils.GenerateResourceName(),
		map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny", "CreateReleases": "allow"}, "")
	node := releaseDefinitionPermissionsNode

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "permissions.%", "3"),
					resource.TestCheckResourceAttr(node, "permissions.ViewReleases", "allow"),
					resource.TestCheckResourceAttrSet(node, "inherit_permissions"),
					resource.TestCheckResourceAttr(node, "effective_permissions.%", "14"),
					resource.TestCheckResourceAttr(node, "effective_permissions.ViewReleases", "allow"),
					resource.TestCheckResourceAttr(node, "effective_permissions.DeleteReleases", "deny"),
					resource.TestCheckResourceAttr(node, "inherited_permissions.%", "14"),
					resource.TestCheckResourceAttrSet(node, "inherited_permissions.ViewReleases"),
					checkReleaseDefinitionPermissionsLive(node, map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny", "CreateReleases": "allow"}, true),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
