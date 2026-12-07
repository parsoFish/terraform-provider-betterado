//go:build (all || resource_project_permissions || data_project_permissions) && !exclude_resource_project_permissions && !exclude_data_project_permissions

package acceptancetests

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/google/uuid"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// projectPermissionsAccTokenPrefix is the ACL token of a project up to its id.
const projectPermissionsAccTokenPrefix = "$PROJECT:vstfs:///Classification/TeamProject/"

// hclProjectPermissionsAcc is the config the project permissions tests share: a
// group of its own in the shared fixture project (never an existing group, whose
// other permissions a replace would clear) and the permissions on it. replace is
// "true", "false" or "" for the default; permissions is the body of the map.
func hclProjectPermissionsAcc(groupName, replace, permissions string) string {
	if replace == "" {
		replace = "null"
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.project.id
  display_name = %[2]q
}

resource "betterado_project_permissions" "test" {
  project_id = data.betterado_project.project.id
  principal  = betterado_group.test.descriptor
  replace    = %[3]s
  permissions = {
%[4]s
  }
}
`, SharedFixtureProjectName, groupName, replace, permissions)
}

// projectPermissionsAccExplicit reads, straight from the API, what the explicit
// entry of a principal on a project sets: every action of the Project namespace
// as allow, deny or notset. found is false when the project has no entry for it.
func projectPermissionsAccExplicit(c *client.AggregatedClient, projectID, principal string) (perms map[string]string, found bool, err error) {
	sn, err := securityhelper.NewSecurityNamespace(nil, c, securityhelper.SecurityNamespaceIDValues.Project,
		projectPermissionsAccTokenCreator(projectID))
	if err != nil {
		return nil, false, err
	}
	actions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, false, err
	}
	ids, err := c.IdentityClient.ReadIdentities(c.Ctx, identity.ReadIdentitiesArgs{SubjectDescriptors: converter.String(principal)})
	if err != nil {
		return nil, false, err
	}
	var descriptors []string
	if ids != nil {
		for _, id := range *ids {
			if id.Descriptor != nil && (id.IsActive == nil || *id.IsActive) {
				descriptors = append(descriptors, *id.Descriptor)
			}
		}
	}
	if len(descriptors) == 0 {
		return nil, false, nil
	}
	acl, err := sn.GetAccessControlList(&descriptors)
	if err != nil {
		return nil, false, err
	}
	if acl == nil || acl.AcesDictionary == nil || len(*acl.AcesDictionary) == 0 {
		return nil, false, nil
	}
	for _, ace := range *acl.AcesDictionary {
		perms = map[string]string{}
		for name, def := range *actions {
			switch {
			case def.Bit != nil && ace.Allow != nil && *ace.Allow&*def.Bit != 0:
				perms[name] = "allow"
			case def.Bit != nil && ace.Deny != nil && *ace.Deny&*def.Bit != 0:
				perms[name] = "deny"
			default:
				perms[name] = "notset"
			}
		}
		return perms, true, nil
	}
	return nil, false, nil
}

func projectPermissionsAccTokenCreator(projectID string) securityhelper.TokenCreatorFunc {
	return func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
		return projectPermissionsAccTokenPrefix + projectID, nil
	}
}

// projectPermissionsAccCheckLive asserts the live entry of the principal behind
// the resource node sets exactly the given permissions among the named actions.
func projectPermissionsAccCheckLive(tfNode string, want map[string]string) func(*terraform.State) error {
	return projectPermissionsAccRetried(func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		c, err := getDirectClient()
		if err != nil {
			return err
		}
		got, found, err := projectPermissionsAccExplicit(c, res.Primary.Attributes["project_id"], res.Primary.Attributes["principal"])
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("the live project has no entry for %s", res.Primary.Attributes["principal"])
		}
		for action, w := range want {
			if got[action] != w {
				return fmt.Errorf("live permission %s is %q, want %q", action, got[action], w)
			}
		}
		return nil
	})
}

// projectPermissionsAccCheckLiveSetBits asserts the live entry sets exactly the
// wanted number of actions (allow or deny), so a bit the config does not name that
// survived a replace shows up.
func projectPermissionsAccCheckLiveSetBits(tfNode string, wantSet int) func(*terraform.State) error {
	return projectPermissionsAccRetried(func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		c, err := getDirectClient()
		if err != nil {
			return err
		}
		got, _, err := projectPermissionsAccExplicit(c, res.Primary.Attributes["project_id"], res.Primary.Attributes["principal"])
		if err != nil {
			return err
		}
		set := 0
		for _, v := range got {
			if v != "notset" {
				set++
			}
		}
		if set != wantSet {
			return fmt.Errorf("the live entry sets %d permissions, want %d: %v", set, wantSet, got)
		}
		return nil
	})
}

// projectPermissionsAccRetried runs a read-back check until it passes or the
// service has had time to converge: a read straight after a write can still be
// served from before it.
func projectPermissionsAccRetried(check func(*terraform.State) error) func(*terraform.State) error {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error { return check(s) })
	}
}

// projectPermissionsAccCaptureEvidence stores the live ACL read-back once.
func projectPermissionsAccCaptureEvidence(tfNode string) func(*terraform.State) error {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		c, err := getDirectClient()
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		principal := res.Primary.Attributes["principal"]
		perms, found, err := projectPermissionsAccExplicit(c, projectID, principal)
		if err != nil || !found {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		endpoint := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true&api-version=7.1",
			orgURL, uuid.UUID(securityhelper.SecurityNamespaceIDValues.Project).String(), url.QueryEscape(projectPermissionsAccTokenPrefix+projectID))
		_ = testutils.CaptureLiveEvidence("acceptance-resource-project-permissions", endpoint, perms)
		return nil
	}
}

// projectPermissionsAccCheckDestroyed asserts that no project permissions entry of
// the destroyed resources sets any of the permissions they declared. The group
// the entry belonged to is deleted with it, so an identity that no longer
// resolves counts as gone.
func projectPermissionsAccCheckDestroyed(s *terraform.State) error {
	c, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_project_permissions" {
			continue
		}
		projectID := rs.Primary.Attributes["project_id"]
		principal := rs.Primary.Attributes["principal"]
		err := testutils.EventuallyGone(func() error {
			return projectPermissionsAccEntryGone(c, projectID, principal, rs.Primary.Attributes)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func projectPermissionsAccEntryGone(c *client.AggregatedClient, projectID, principal string, attrs map[string]string) error {
	ids, err := c.IdentityClient.ReadIdentities(c.Ctx, identity.ReadIdentitiesArgs{SubjectDescriptors: converter.String(principal)})
	if err != nil {
		return err
	}
	active := false
	if ids != nil {
		for _, id := range *ids {
			if id.Descriptor != nil && (id.IsActive == nil || *id.IsActive) {
				active = true
			}
		}
	}
	if !active {
		return nil
	}
	perms, found, err := projectPermissionsAccExplicit(c, projectID, principal)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	for key := range attrs {
		const prefix = "permissions."
		if !strings.HasPrefix(key, prefix) || key == "permissions.%" {
			continue
		}
		if action := strings.TrimPrefix(key, prefix); perms[action] != "" && perms[action] != "notset" {
			return fmt.Errorf("the entry of %s on project %s still sets %s to %s", principal, projectID, action, perms[action])
		}
	}
	return nil
}
