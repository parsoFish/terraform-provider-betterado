//go:build all || resource_workitemquery_permissions || data_workitemquery_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The work item query permission tests share the standing fixture project: each test
// creates its own group to hold the permissions (a principal with no entry beforehand),
// and, when it needs one, its own query folder under Shared Queries.

const (
	wiqPermsAccPerms  = "betterado_workitemquery_permissions.perms"
	wiqPermsAccFolder = "betterado_workitemquery_folder.folder"
	wiqPermsAccData   = "data.betterado_workitemquery_permissions.perms"

	wiqPermsScopeProject = "project" // the project's query root: no path
	wiqPermsScopeShared  = "shared"  // path "/" : Shared Queries itself
	wiqPermsScopeFolder  = "folder"  // a query folder the test creates
)

// wiqPermsAccOptions describes one configuration of the permission tests.
type wiqPermsAccOptions struct {
	Group  string
	Folder string // the folder's name; used with wiqPermsScopeFolder
	Scope  string
	// Perms nil leaves the permissions resource out (a data source only).
	// Replace is written as is when not empty ("true" or "false").
	Replace string
	Perms   map[string]string
	// FolderDeleted soft-deletes the folder (wiqPermsScopeFolder only).
	FolderDeleted bool
	// DataSource adds the data source reading the same entry.
	DataSource bool
}

func (o wiqPermsAccOptions) pathExpression() string {
	switch o.Scope {
	case wiqPermsScopeShared:
		return `"/"`
	case wiqPermsScopeFolder:
		return "betterado_workitemquery_folder.folder.name"
	}
	return ""
}

func wiqPermsAccConfig(o wiqPermsAccOptions) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

resource "betterado_group" "grp" {
  scope        = data.betterado_project.project.id
  display_name = "%s"
}
`, SharedFixtureProjectName, o.Group))
	if o.Scope == wiqPermsScopeFolder {
		b.WriteString(fmt.Sprintf(`
resource "betterado_workitemquery_folder" "folder" {
  project_id = data.betterado_project.project.id
  name       = "%s"
  area       = "Shared Queries"
  is_deleted = %t
}
`, o.Folder, o.FolderDeleted))
	}
	if o.Perms != nil {
		b.WriteString(fmt.Sprintf(`
resource "betterado_workitemquery_permissions" "perms" {
  project_id = data.betterado_project.project.id
  principal  = betterado_group.grp.descriptor
  %s
  %s
  permissions = {
    %s
  }
}
`, wiqPermsAccAttribute("path", o.pathExpression()), wiqPermsAccAttribute("replace", o.Replace), wiqPermsAccPermissionLines(o.Perms)))
	}
	if o.DataSource {
		b.WriteString(fmt.Sprintf(`
data "betterado_workitemquery_permissions" "perms" {
  project_id = data.betterado_project.project.id
  principal  = betterado_group.grp.descriptor
  %s
  %s
}
`, wiqPermsAccAttribute("path", o.pathExpression()), wiqPermsAccDependsOnPermissions(o.Perms != nil)))
	}
	return b.String()
}

func wiqPermsAccDependsOnPermissions(has bool) string {
	if !has {
		return ""
	}
	return "depends_on = [betterado_workitemquery_permissions.perms]"
}

func wiqPermsAccAttribute(name, expression string) string {
	if expression == "" {
		return ""
	}
	return fmt.Sprintf("%s = %s", name, expression)
}

func wiqPermsAccPermissionLines(perms map[string]string) string {
	names := make([]string, 0, len(perms))
	for name := range perms {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteString(fmt.Sprintf("%s = %q\n    ", name, perms[name]))
	}
	return b.String()
}

func wiqPermsAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// wiqPermsProbe remembers what a test created, so CheckDestroy can ask the service
// whether the entry is gone after the group that held it has been deleted too.
type wiqPermsProbe struct {
	token      string
	descriptor string // the identity descriptor of the principal
	managed    []string
}

// capture records the entry of the permissions resource in state and keeps a live
// GET of its ACL as evidence. Call it in a step that applied the resource.
func (p *wiqPermsProbe) capture(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		principal := res.Primary.Attributes["principal"]
		id := res.Primary.ID
		token := strings.TrimSuffix(id, "/"+principal)
		if token == id {
			return fmt.Errorf("ID %q does not end in the principal %q", id, principal)
		}
		clients, err := wiqPermsAccClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		ids, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SubjectDescriptors: converter.String(principal)})
		if err != nil || ids == nil || len(*ids) == 0 || (*ids)[0].Descriptor == nil {
			return fmt.Errorf("reading the identity of %q: %v", principal, err)
		}
		p.token = token
		p.descriptor = *(*ids)[0].Descriptor
		p.managed = nil
		for key := range res.Primary.Attributes {
			if name, isPerm := strings.CutPrefix(key, "permissions."); isPerm && name != "%" {
				p.managed = append(p.managed, name)
			}
		}
		acl, err := p.queryACL(clients)
		if err == nil && acl != nil {
			orgURL := strings.TrimSuffix(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
			url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&descriptors=%s&includeExtendedInfo=true&api-version=7.1",
				orgURL, wiqPermsAccNamespaceID(), p.token, p.descriptor)
			_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemquery-permissions", url, acl)
		}
		return nil
	}
}

func (p *wiqPermsProbe) queryACL(clients *client.AggregatedClient) (*[]security.AccessControlList, error) {
	namespaceID := wiqPermsAccNamespaceID()
	return clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Token:               &p.token,
		Descriptors:         &p.descriptor,
		IncludeExtendedInfo: converter.Bool(true),
	})
}

// checkDestroyed fails while the principal still holds any of the managed permissions on the token.
func (p *wiqPermsProbe) checkDestroyed(_ *terraform.State) error {
	if p.token == "" {
		return fmt.Errorf("the test never captured the permission entry it created")
	}
	clients, err := wiqPermsAccClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	namespaceID := wiqPermsAccNamespaceID()
	definitions, err := clients.SecurityClient.QuerySecurityNamespaces(context.Background(), security.QuerySecurityNamespacesArgs{SecurityNamespaceId: &namespaceID})
	if err != nil || definitions == nil || len(*definitions) == 0 || (*definitions)[0].Actions == nil {
		return fmt.Errorf("reading the query namespace: %v", err)
	}
	bits := 0
	for _, action := range *(*definitions)[0].Actions {
		for _, name := range p.managed {
			if action.Name != nil && *action.Name == name && action.Bit != nil {
				bits |= *action.Bit
			}
		}
	}
	return testutils.EventuallyGone(func() error {
		acls, err := p.queryACL(clients)
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("reading the ACL after destroy: %w", err)
		}
		if acls == nil || len(*acls) == 0 || (*acls)[0].AcesDictionary == nil {
			return nil
		}
		for _, ace := range *(*acls)[0].AcesDictionary {
			if ace.Descriptor != nil && *ace.Descriptor == p.descriptor && (wiqPermsAccInt(ace.Allow)|wiqPermsAccInt(ace.Deny))&bits != 0 {
				return fmt.Errorf("principal %s still holds managed permissions on %s after destroy (allow %d, deny %d)",
					p.descriptor, p.token, wiqPermsAccInt(ace.Allow), wiqPermsAccInt(ace.Deny))
			}
		}
		return nil
	})
}

func wiqPermsAccInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func wiqPermsAccNamespaceID() uuid.UUID {
	return uuid.UUID(securityhelper.SecurityNamespaceIDValues.WorkItemQueryFolders)
}
