//go:build all || resource_tagging_permissions || data_tagging_permissions

package acceptancetests

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/datahelper"
)

// taggingPermissionsGroupHCL is the shared fixture project and a group of the test's own.
// The group is the principal: it holds no entry before the test, so nothing that exists
// in the shared project is changed by it.
func taggingPermissionsGroupHCL(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.project.id
  display_name = %q
}
`, groupName)
}

// taggingPermissionsHCL is the group plus a betterado_tagging_permissions resource; extra
// is inserted into the resource block (for example `replace = false`).
func taggingPermissionsHCL(groupName string, permissions map[string]string, extra string) string {
	return taggingPermissionsGroupHCL(groupName) + fmt.Sprintf(`
resource "betterado_tagging_permissions" "test" {
  project_id = data.betterado_project.project.id
  principal  = betterado_group.test.descriptor
  %s

  permissions = {
    %s
  }
}
`, extra, datahelper.JoinMap(permissions, "=", "\n"))
}

// taggingPermissionsNamespace builds the tagging namespace of the project the node is in.
func taggingPermissionsNamespace(clients *client.AggregatedClient, projectID string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(nil, clients, securityhelper.SecurityNamespaceIDValues.Tagging,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return "/" + projectID, nil
		})
}

// taggingPermissionsLive reads what the service holds for the node's principal on its
// token, not what state says: every action is allow, deny or notset.
func taggingPermissionsLive(s *terraform.State, tfNode string) (map[string]string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	projectID := res.Primary.Attributes["project_id"]
	principal := res.Primary.Attributes["principal"]
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building a client: %w", err)
	}
	sn, err := taggingPermissionsNamespace(clients, projectID)
	if err != nil {
		return nil, err
	}
	perms, err := sn.GetPrincipalPermissions(&[]string{principal})
	if err != nil {
		return nil, fmt.Errorf("reading the principal's permissions: %w", err)
	}
	out := map[string]string{}
	if perms != nil && len(*perms) > 0 {
		for action, v := range (*perms)[0].Permissions {
			out[string(action)] = string(v)
		}
	}
	return out, nil
}

// checkTaggingPermissionsLive asserts what the service holds: every key of want has
// that value, and, when exactOthers is true, every other action is notset. The service
// is eventually consistent, so it waits.
func checkTaggingPermissionsLive(tfNode string, want map[string]string, exactOthers bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			live, err := taggingPermissionsLive(s, tfNode)
			if err != nil {
				return err
			}
			for action, value := range want {
				if got := live[action]; got != value {
					return fmt.Errorf("the service holds %s = %q for the principal, want %q", action, got, value)
				}
			}
			if exactOthers {
				for action, got := range live {
					if _, named := want[action]; !named && got != "notset" {
						return fmt.Errorf("the service holds %s = %q for the principal, want notset", action, got)
					}
				}
			}
			return nil
		})
	}
}

// captureTaggingPermissionsEvidence records the access control list the provider read.
func captureTaggingPermissionsEvidence(tfNode, label string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		principal := res.Primary.Attributes["principal"]
		sn, err := taggingPermissionsNamespace(clients, projectID)
		if err != nil {
			return err
		}
		perms, err := sn.GetPrincipalPermissions(&[]string{principal})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence(label,
			fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=/%s&descriptors=%s&includeExtendedInfo=true",
				strings.TrimRight(clients.OrganizationURL, "/"),
				uuid.UUID(securityhelper.SecurityNamespaceIDValues.Tagging).String(), projectID, principal),
			perms)
		return nil
	}
}

// taggingPermissionsIdentity remembers the identity descriptor of the node's principal
// while the group still exists, for the destroy check after the group is gone.
type taggingPermissionsIdentity struct {
	projectID  string
	descriptor string
}

func (i *taggingPermissionsIdentity) remember(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		subject := res.Primary.Attributes["principal"]
		ids, err := clients.IdentityClient.ReadIdentities(clients.Ctx, identity.ReadIdentitiesArgs{SubjectDescriptors: &subject})
		if err != nil {
			return fmt.Errorf("resolving the principal: %w", err)
		}
		if ids == nil || len(*ids) == 0 || (*ids)[0].Descriptor == nil {
			return fmt.Errorf("the service knows no identity for %q", subject)
		}
		i.projectID = res.Primary.Attributes["project_id"]
		i.descriptor = *(*ids)[0].Descriptor
		return nil
	}
}

// checkDestroyed asserts the principal holds no allow or deny bit on the token any more:
// Terraform cleared what it managed before the group was deleted.
func (i *taggingPermissionsIdentity) checkDestroyed(_ *terraform.State) error {
	if i.descriptor == "" {
		return fmt.Errorf("the test never recorded the principal's identity")
	}
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	sn, err := taggingPermissionsNamespace(clients, i.projectID)
	if err != nil {
		return err
	}
	return testutils.EventuallyGone(func() error {
		acl, err := sn.GetAccessControlList(nil)
		if err != nil {
			return err
		}
		if acl == nil || acl.AcesDictionary == nil {
			return nil
		}
		ace, ok := (*acl.AcesDictionary)[i.descriptor]
		if !ok {
			return nil
		}
		if (ace.Allow != nil && *ace.Allow != 0) || (ace.Deny != nil && *ace.Deny != 0) {
			return fmt.Errorf("the principal %q still holds allow=%v deny=%v on the tagging token", i.descriptor, taggingPermissionsInt(ace.Allow), taggingPermissionsInt(ace.Deny))
		}
		return nil
	})
}

func taggingPermissionsInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
